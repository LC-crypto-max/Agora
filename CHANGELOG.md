# 更新日志（Changelog）

本项目遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/) 与 [语义化版本](https://semver.org/lang/zh-CN/)。

## [Unreleased]

## [1.1.0] - 2026-12-26

### 新增
- **邮箱验证与密码找回**。用户可以在「账号」页验证或更换邮箱，也可以在登录页通过邮件重设密码。验证码有效期为 10 分钟，60 秒后可重发。
- **弹幕和公开内容过滤**。管理员可在「账号」页增删屏蔽词，保存后立即生效。命中屏蔽词的弹幕会被拦截，帖子和评论可按规则拦截或打码。
- **在线人数**。「实时广场」按当前服务实例中保持实时连接的登录账号计数。同一账号打开多个标签页只算一人，游客和演示账号不计入。

### 修复
- 深色模式下切换页面时，页面不再先闪出浅色背景。
- 修正了中英文 README 演示动图和视频中的文字越界。

### 从 v1.0.0 升级
1. 备份 PostgreSQL、环境配置和旧版程序。替换服务端并启动后，Agora 会自动执行迁移 `007`，增加邮箱验证字段、验证码表和屏蔽词表。
2. 公网站点请设置 `AGORA_ENV=production`，并将 `AGORA_PUBLIC_URL` 设为站点的 HTTPS 地址。本地调试模式只适合隔离的开发环境。
3. 如需发送验证码，请按[环境配置示例](https://github.com/LC-crypto-max/Agora/blob/v1.1.0/deploy/agora.env.example)设置 SMTP。使用 Docker Compose 时，还需把相应变量传入应用容器。**配好 SMTP 后，新用户注册会自动要求邮箱验证码**，请先测试收信。未配置 SMTP 的公网站点请勿开启 `AGORA_REQUIRE_EMAIL_VERIFY`。
4. 检查 `/healthz`、登录和发帖。需要回滚时，请一并恢复升级前的程序、数据库和配置。

### 下载
搭建论坛可选 Linux x64 / ARM64、macOS Apple Silicon 或 Windows x64 服务端。Windows 用户连接已有论坛请下载 `agora-desktop-windows-amd64.zip`，解压后运行 `AgoraDesktop.exe`，需安装 WebView2。各下载包的校验值见 `SHA256SUMS.txt`。

## [1.0.0] - 2026-12-25

Agora 现在支持在帖子里引用其他讨论，在知识图谱中沿着引用继续阅读，也可以将内容导出到 Obsidian。

### 新增
- **讨论与写作**：楼中楼、只看楼主、划词引用、段落批注、专栏连载、悬赏问答、正反辩论和实时通知。
- **知识图谱与导出**：使用 `[[#帖子ID]]` 建立双链，在 `/graph` 查看关联。支持单帖 Markdown 和 Obsidian Vault 导出。当前批量导出最多包含 20 篇帖子，置顶帖优先，其余按发布时间倒序排列。
- **账号与访问**：可配置 GitHub、QQ、微信登录和账号绑定。提供 Windows 桌面客户端、移动端 PWA 和 Capacitor 打包工程。
- **部署与缓存**：提供 Docker Compose、本地试玩脚本和可选的 Redis 热点缓存、浏览量批量写回及分布式限流。

### 下载与升级
- 搭建论坛请选择对应的服务端包，支持 Linux x64 / ARM64、macOS Apple Silicon 和 Windows x64。Windows 服务端为 `agora-windows-amd64.zip`。
- 连接已有论坛请下载 `agora-desktop-windows-amd64.zip`，解压后运行 `AgoraDesktop.exe`，需要 WebView2。手机端可用浏览器访问站点并添加到主屏幕。
- 下载后可用 `SHA256SUMS.txt` 核对文件。首次部署请参阅[部署手册](https://github.com/LC-crypto-max/Agora/blob/v1.0.0/deploy/DEPLOY.md)。
- 从 v0.1.0 升级前，请备份 PostgreSQL 和环境配置，保留旧版程序。新版首次启动会自动执行数据库迁移 003–006。启动后检查 `/healthz`、登录和发帖。回滚时请一并恢复升级前的数据库备份。

## [0.1.0] - 2026-12-25

### 新增
- 补齐成熟开源仓库规范：GitHub Actions CI（PostgreSQL 服务容器 + `-race` 测试）、标签自动发布 Workflow、Dependabot、Issue/PR 模板、`CONTRIBUTING.md`、`SECURITY.md`、`CODE_OF_CONDUCT.md`、`.editorconfig`、`.gitattributes` 与 `Makefile`。
- **核心论坛与讨论发现**：版块、标签与「暂无回复」组合筛选、排序与分页、最新回复楼层直达、基于 `FOR NO KEY UPDATE` 行锁的并发评论计数刷新、事务级点赞防重与移动端适配。
- **账号管理与社区治理**：用户名/邮箱登录、恒定耗时防枚举 `bcrypt` 校验、持久化 HttpOnly/Secure Session 与后台定时过期清理、改密原子撤销旧会话、管理员置顶/锁帖/停用账号与持久化治理日志（`moderation_logs`）。
- **中英文混合搜索试验场**：PostgreSQL `tsvector` + `pg_trgm`（可自动降级 `ILIKE`）召回 + Go 可插拔排序器（`bm25f` / `bm25_pure` / `recent`），提供 HTML 安全 `<mark>` 高亮与评分拆解。
- **公网生产加固与部署套件**：版本化迁移（`schema_migrations` + 咨询锁）、`forum_installation` 环境锁、`-init-admin` 管道引导、零 `'unsafe-inline'` 严格 CSP、一次性 `HttpOnly` Flash Cookie、滑动窗口限流、`log/slog` 结构化日志、Panic 恢复，以及 Caddy / systemd / PostgreSQL 备份恢复脚本与手册。
