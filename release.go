package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LC-crypto-max/agora/internal/auth"
	"github.com/LC-crypto-max/agora/internal/store"
	"github.com/LC-crypto-max/agora/internal/web"
)

func releaseOptions(mode, origin, addr, registration string, seed bool) (web.Options, error) {
	return releaseOptionsWithBind(mode, origin, addr, registration, seed, false)
}

func releaseOptionsWithBind(mode, origin, addr, registration string, seed, allowNonLoopback bool) (web.Options, error) {
	var opts web.Options
	host, _, err := net.SplitHostPort(addr)
	ip, ipErr := netip.ParseAddr(host)
	if err != nil || ipErr != nil || (!ip.IsLoopback() && !allowNonLoopback) {
		return opts, errors.New("AGORA_ADDR 请使用本机回环地址，例如 127.0.0.1:8080")
	}
	switch mode {
	case "local":
		if origin != "" {
			return opts, errors.New("配置公网地址时请设置 AGORA_ENV=production")
		}
		opts.Demo = seed
	case "production":
		if seed {
			return opts, errors.New("生产模式禁止 -seed")
		}
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || origin != "https://"+u.Host || strings.ContainsAny(u.Host, "* ") || strings.HasSuffix(u.Host, ":") {
			return opts, errors.New("AGORA_PUBLIC_URL 必须是 HTTPS 站点地址，不含路径、末尾斜杠或用户信息")
		}
		opts.PublicOrigin = strings.ToLower(origin)
		opts.RegistrationClosed = true
	default:
		return opts, errors.New("AGORA_ENV 仅支持 local 或 production")
	}
	switch registration {
	case "":
	case "open":
		opts.RegistrationClosed = false
	case "closed":
		opts.RegistrationClosed = true
	default:
		return opts, errors.New("AGORA_REGISTRATION 仅支持 open 或 closed")
	}
	return opts, nil
}

func createAdmin(ctx context.Context, st *store.PostgresStore, username, email string, input io.Reader) error {
	username = strings.TrimSpace(username)
	email = strings.TrimSpace(email)
	if err := auth.ValidateUsername(username); err != nil {
		return err
	}
	if err := auth.ValidateEmail(email); err != nil {
		return err
	}
	sc := bufio.NewScanner(io.LimitReader(input, 80))
	if !sc.Scan() || utf8.RuneCountInString(sc.Text()) < 15 {
		return errors.New("初始管理员密码至少 15 个字符，至多 72 字节")
	}
	hash, err := auth.HashPassword(sc.Text())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return st.BootstrapAdmin(ctx, username, email, hash)
}
