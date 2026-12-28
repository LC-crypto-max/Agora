package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/LC-crypto-max/agora/internal/cache"
	"github.com/LC-crypto-max/agora/internal/crypto"
	"github.com/LC-crypto-max/agora/internal/mailer"
	"github.com/LC-crypto-max/agora/internal/moderation"
	"github.com/LC-crypto-max/agora/internal/oauth"
	"github.com/LC-crypto-max/agora/internal/plugin"
	"github.com/LC-crypto-max/agora/internal/realtime"
	"github.com/LC-crypto-max/agora/internal/search"
	"github.com/LC-crypto-max/agora/internal/store"
	"github.com/LC-crypto-max/agora/internal/web"
)

func main() {
	loadDotEnv(".env")

	addr := flag.String("addr", envOrDefault("AGORA_ADDR", "127.0.0.1:8080"), "HTTP 监听地址")
	dsn := flag.String("dsn", os.Getenv("DATABASE_URL"), "PostgreSQL 连接字符串（也可通过 DATABASE_URL 环境变量提供）")
	seed := flag.Bool("seed", false, "首次启动时自动写入演示版块、示例账号与中英文帖子")
	migrateOnly := flag.Bool("migrate-only", false, "仅执行数据库迁移与可选种子数据后退出")
	encryptExisting := flag.Bool("encrypt-existing", false, "使用 AGORA_DATA_KEY 幂等加密数据库中的存量明文数据后退出")
	initAdmin := flag.String("init-admin", "", "初始化首位管理员的用户名，密码从标准输入读取")
	adminEmail := flag.String("admin-email", "", "初始化管理员邮箱")
	flag.Parse()

	envMode := envOrDefault("AGORA_ENV", "local")
	logger := newLogger(envMode, os.Getenv("AGORA_LOG_FORMAT"), os.Getenv("AGORA_LOG_LEVEL"))
	slog.SetDefault(logger)

	if flag.NArg() != 0 || (*initAdmin != "" && (*seed || *migrateOnly || *encryptExisting)) || (*initAdmin == "") != (*adminEmail == "") {
		logger.Error("参数错误：初始化管理员须同时指定 -init-admin 和 -admin-email，且不能与 -seed / -migrate-only / -encrypt-existing 同用")
		os.Exit(1)
	}
	dataBox, err := crypto.ParseKey(os.Getenv("AGORA_DATA_KEY"))
	if err != nil {
		logger.Error("数据加密密钥校验失败", "error", err)
		os.Exit(1)
	}
	allowNonLoopback := strings.EqualFold(strings.TrimSpace(os.Getenv("AGORA_ALLOW_NON_LOOPBACK")), "1") ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("AGORA_ALLOW_NON_LOOPBACK")), "true")
	opts, err := releaseOptionsWithBind(envMode, os.Getenv("AGORA_PUBLIC_URL"), *addr, os.Getenv("AGORA_REGISTRATION"), *seed, allowNonLoopback)
	if err != nil {
		logger.Error("配置校验失败", "error", err)
		os.Exit(1)
	}
	opts.Logger = logger
	production := opts.PublicOrigin != ""

	if strings.TrimSpace(*dsn) == "" {
		logger.Error("缺少 PostgreSQL 连接字符串：请设置 DATABASE_URL 环境变量、创建 .env 文件或传入 -dsn 参数")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	st, err := store.NewPostgresStore(ctx, *dsn)
	cancel()
	if err != nil {
		logger.Error("连接 PostgreSQL 失败，请检查 DATABASE_URL 和数据库状态")
		os.Exit(1)
	}
	defer st.Close()
	st.SetCipher(dataBox)

	migCtx, migCancel := context.WithTimeout(context.Background(), 20*time.Second)
	if err := st.Migrate(migCtx); err != nil {
		migCancel()
		logger.Error("数据库迁移失败", "error", err)
		os.Exit(1)
	}
	if err := st.Prepare(migCtx, production); err != nil {
		migCancel()
		logger.Error("数据库环境校验失败", "error", err)
		os.Exit(1)
	}
	if *seed {
		if err := st.Seed(migCtx); err != nil {
			migCancel()
			logger.Error("初始化种子数据失败", "error", err)
			os.Exit(1)
		}
	}
	migCancel()

	if *encryptExisting {
		encCtx, encCancel := context.WithTimeout(context.Background(), 5*time.Minute)
		n, err := st.EncryptExistingData(encCtx)
		encCancel()
		if err != nil {
			logger.Error("存量数据加密失败", "error", err)
			os.Exit(1)
		}
		logger.Info("存量数据加密已完成", "rows_encrypted", n)
		return
	}

	if *migrateOnly {
		logger.Info("数据库迁移与初始化已完成")
		return
	}

	if *initAdmin != "" {
		if info, err := os.Stdin.Stat(); err != nil || info.Mode()&os.ModeCharDevice != 0 {
			logger.Error("请通过管道输入管理员密码，请勿在命令行中写明文密码")
			os.Exit(1)
		}
		if err := createAdmin(context.Background(), st, *initAdmin, *adminEmail, os.Stdin); err != nil {
			logger.Error("初始化管理员失败", "error", err)
			os.Exit(1)
		}
		logger.Info("首位管理员已创建", "username", strings.TrimSpace(*initAdmin))
		return
	}
	if production {
		checkCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := st.CheckAdmin(checkCtx)
		cancel()
		if err != nil {
			logger.Error("生产启动前置检查失败", "error", err)
			os.Exit(1)
		}
	}

	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()

	var appStore store.Store = st
	var redisBackend cache.Backend
	var cachedStore *store.CachedStore
	if redisURL := strings.TrimSpace(os.Getenv("REDIS_URL")); redisURL != "" {
		rb, rErr := cache.NewRedisFromURL(bgCtx, redisURL)
		if rErr != nil {
			logger.Warn("Redis 不可用，自动降级为纯 PostgreSQL 模式运行", "error", rErr)
		} else {
			redisBackend = rb
			defer func() { _ = rb.Close() }()
			cachedStore = store.NewCachedStore(st, rb, logger)
			appStore = cachedStore
			go cachedStore.StartViewFlusher(bgCtx, 10*time.Second)
			logger.Info("Redis 轻量缓存加速已启用（热点缓存 + Singleflight 防击穿 + 浏览量异步批量落库 + 分布式限流）")
		}
	}

	broker := realtime.NewBroker(logger)
	broker.AttachPostgres(st.Pool())
	broker.StartPostgresListener(bgCtx, *dsn)
	opts.Broker = broker
	opts.OAuth = oauth.FromEnv(os.Getenv)
	opts.Mailer = mailer.NewService(mailer.ConfigFromEnv(os.Getenv), logger)
	opts.Filter = moderation.NewFilter()

	// Ensure default seeded demo accounts (@agora.local) never remain auto-logged-in on startup.
	if n, rErr := st.RevokeDemoSessions(bgCtx); rErr == nil && n > 0 {
		logger.Info("revoked default demo account sessions on startup", "count", n)
	}

	auditPlugin := plugin.NewActivityAuditPlugin(60)
	rateLimitPlugin := plugin.NewRedisRateLimiterPlugin(120, time.Minute, redisBackend)
	registry := plugin.NewRegistry(rateLimitPlugin, auditPlugin)
	searchEngine := search.NewEngine(appStore)

	srvHandler, err := web.NewServerWithOptions(appStore, searchEngine, registry, auditPlugin, opts)
	if err != nil {
		logger.Error("初始化 Web 服务失败", "error", err)
		os.Exit(1)
	}

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           srvHandler,
		MaxHeaderBytes:    32 << 10,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go startSessionJanitor(bgCtx, st, logger, time.Hour)

	stopCh := make(chan os.Signal, 1)
	signal.Notify(stopCh, os.Interrupt, syscall.SIGTERM)

	go func() {
		logger.Info("Agora started",
			"addr", httpServer.Addr,
			"env", envMode,
			"public_origin", opts.PublicOrigin,
			"registration_closed", opts.RegistrationClosed,
			"data_encryption", dataBox.Enabled(),
		)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP 服务异常退出", "error", err)
			os.Exit(1)
		}
	}()

	<-stopCh
	logger.Info("shutting down Agora")
	bgCancel()
	if cachedStore != nil {
		flushCtx, flushCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = cachedStore.FlushViews(flushCtx)
		flushCancel()
	}
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutCancel()
	if err := httpServer.Shutdown(shutCtx); err != nil {
		logger.Error("HTTP 服务优雅关闭失败", "error", err)
	}
}

func startSessionJanitor(ctx context.Context, st store.Store, logger *slog.Logger, interval time.Duration) {
	purge := func() {
		pCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		n, err := st.PurgeExpiredSessions(pCtx)
		if err != nil {
			logger.Warn("purge expired sessions failed", "error", err)
			return
		}
		if n > 0 {
			logger.Info("purged expired sessions", "count", n)
		}
		_, _ = st.PurgeExpiredEmailCodes(pCtx)
	}
	purge()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			purge()
		}
	}
}

func newLogger(envMode, format, levelStr string) *slog.Logger {
	level := slog.LevelInfo
	switch strings.ToLower(strings.TrimSpace(levelStr)) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	opts := &slog.HandlerOptions{Level: level}
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		if envMode == "production" {
			format = "json"
		} else {
			format = "text"
		}
	}
	if format == "json" {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}
