# Agora

[![CI](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml/badge.svg)](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/LC-crypto-max/Agora)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/LC-crypto-max/Agora?include_prereleases)](https://github.com/LC-crypto-max/Agora/releases)

**Agora 是一款可自托管的开源论坛，适合开源项目、技术团队和兴趣社区。** 成员可以按版块提问、分享经验，也能从过去的帖子和回复里找到答案。管理员可以置顶常见问题、管理讨论和维护成员账号。

Agora 使用 Go 和 PostgreSQL。页面模板和静态资源都打包在一个可执行文件里，一台 Linux 服务器就能运行论坛。

[本地试用](#本地快速启动) · [部署到自己的服务器](deploy/DEPLOY.md) · [参与开发](CONTRIBUTING.md)

## 社区功能

- **多模态内容与专栏博客**。同一平台支持「💬 讨论帖」「📖 专栏文章」「❓ 技术问答」三种形态；内置基于 `goldmark` + `bluemonday` 的安全 GFM Markdown 渲染引擎，支持实时分屏预览、自动目录大纲（TOC）滚动高亮、专栏系列连载、代码块一键复制、草稿自动保存、RSS 订阅（`/feed.xml`）与 OpenGraph 分享卡片。
- **贴吧级楼中楼与深度互动**。支持连续楼层号（`#2楼`、`#3楼`）、两层扁平楼中楼（`回复 @某人`）、一键「只看楼主」、正序/倒序/热门楼层切换、Discourse 风格划词引用回复、Flarum 风格可最小化悬浮编辑器、右侧阅读进度时间轴（Timeline Scrubber）、嵌入式社区投票与问答「采纳最佳答案」。
- **零刷新高频互动与实时推送**。帖子与评论支持无刷新点赞、多维 Emoji 表态（👍 🔥 💡 🎉 👀）、收藏夹与关注作者；基于 PostgreSQL `LISTEN/NOTIFY` + Go SSE 长连接实现新回复实时横幅提醒与顶栏通知铃铛（原生 `Popover API`）。
- **贴吧签到等级与智能推荐**。支持每日签到与连签加成、12 级经验称号体系（`Lv.1`–`Lv.12`）与 Discourse 风格信任等级（`TL0`–`TL3`）、侧栏活跃等级榜；首页支持「✨ 智能推荐」（时间衰减热度 + 关注作者 + 标签兴趣加权）、「🔥 热门讨论」（Hacker News Gravity 衰减）、「💎 精品区」、「最近活跃」与「最新发布」。
- **查找已有答案**。即使只记得某条回复里提过「PostgreSQL 索引」，也可以用这几个词查找原帖。站内搜索支持中英文混合查询、限定版块和关键词高亮，可按相关性或最近活跃时间排序。
- **社区治理与快捷键体验**。管理员可置顶、加精、锁定主题、调整角色、停用/恢复账号、处理用户举报审核队列与查看治理日志；文章支持编辑修订历史留痕；支持深色/浅色主题切换、全站 `Ctrl+K` 命令面板与键盘快捷键（按 `?` 查看）。

## 与传统开源论坛的核心差异化特性

区别于 Discourse / Flarum / 传统贴吧的纯线性时间流，Agora 内置 5 项标志性知识社区能力：

1. **🧠 双向链接 `[[双链]]` 与社区知识图谱（`/graph`）**：在任意帖子或专栏中使用 `[[#帖子ID]]` / `[[标题关键词]]` 建立语义双链，自动生成「反向引用」面板与交互式力导向知识星系图谱。
2. **⚖️ 结构化正反辩论台（`debate` 模态）**：Kialo 风格正反阵营交锋，每条楼层可声明正方/反方/中立立场，顶部实时呈现正反势能天平并支持按阵营筛选论点。
3. **✍️ 段落级批注（Marginalia）**：类似 Medium / Hypothes.is，文章每个段落自动生成锚点与批注气泡，点击即可滑出段落边注抽屉，围绕具体一句话展开讨论而不污染底部楼层。
4. **🏆 经验悬赏问答（XP Bounty）**：提问者可从个人贴吧经验池质押 20–200 XP 悬赏，采纳最佳答案后赏金原子自动发放给答主。
5. **⚡ 实时同屏共读 + 全站 `Ctrl+K` 命令面板**：基于 SSE 实时展示当前同屏共读人数与新回复脉冲提醒，`Ctrl+K` 一键极速搜索与跨模块跳转。
6. **🔮 社区经验预测市场（`/predictions`）**：用贴吧经验值（XP）押注技术趋势与社区事件，实时动态概率条，揭晓后自动按奖池占比结算派发 XP。
7. **🕰️ 社区时光胶囊馆（`/capsules`）**：加密封存给未来的技术预言或公开 Flag，未到期前服务端严格隐藏内容，到达解锁日自动破封供全站见证。
8. **🪟 空间化毛玻璃悬浮交互（Liquid Glass + Bento）**：首页 Bento 焦点看板、列表/双列卡片/紧凑三视图切换、热门标签星云、帖子右侧滑出「👁 悬浮速览窗」、作者头像悬停「玻璃名片与动态成就勋章墙」、底部 macOS 风格灵动 Dock，以及右下角「💬 实时广场悬浮聊天窗 + 🌠 全屏飘屏弹幕」。

## 多端入口与 Linux Docker 部署

- **Linux Docker 一键部署**：根目录提供多阶段 distroless [Dockerfile](Dockerfile) 与 [docker-compose.yml](docker-compose.yml)（内置 PostgreSQL 17 健康检查与持久化卷），复制 [deploy/docker.env.example](deploy/docker.env.example) 为 `.env` 后运行 `docker compose up -d --build` 即可上线。
- **移动端入口（PWA + Capacitor）**：服务端内置 `/manifest.webmanifest`、`/sw.js` 离线缓存、移动端底部原生 Tab 栏与 Bearer Token REST API（`/api/v1/auth/login`），支持手机浏览器零打包安装，也提供 [clients/mobile-capacitor/](clients/mobile-capacitor/README.md) 打包 Android APK / iOS IPA。
- **Windows 桌面客户端**：提供 [clients/windows-desktop/](clients/windows-desktop/README.md) 纯 Go + Microsoft Edge WebView2（`CGO_ENABLED=0`，零 Node/Electron 依赖）原生桌面端，支持图形化服务器地址配置与本地记忆。

---

## 本地快速启动

本地运行需要 Go 1.24+（参见 `go.mod`）和 PostgreSQL（推荐 16+），无需 Docker。

### Windows 本地一键初始化 PostgreSQL

```powershell
# 1. 初始化并启动项目独立本地 PostgreSQL（默认端口 5433，凭据写入 .gitignore 忽略的 db-credentials.txt 与 .env）
powershell -ExecutionPolicy Bypass -File .\scripts\local-pg.ps1 -Action init
powershell -ExecutionPolicy Bypass -File .\scripts\local-pg.ps1 -Action start

# 2. 本地演示模式启动（写入演示账号与中英文示例帖子需显式传入 -seed）
go run . -seed
```

### Linux / macOS 本地运行

```bash
export DATABASE_URL="postgres://agora:<password>@127.0.0.1:5432/agora?sslmode=disable"
go run . -seed
```

启动后访问 `http://127.0.0.1:8080/`。仅当 `AGORA_ENV=local` 且显式传入 `-seed` 时会写入本地演示账号：
- 管理员：`admin` / `Admin1234!`
- 普通成员：`linus_gopher` / `Member1234!`

---

## 公网生产部署（单台 Linux + Caddy + PostgreSQL）

完整的防火墙基线、建库与 `pg_trgm` 启用、`-init-admin` 管道引导、systemd 加固服务、Caddy HTTPS、每日 `pg_dump` 备份、隔离库恢复演练与回滚手册见 [deploy/DEPLOY.md](deploy/DEPLOY.md)。

- [deploy/Caddyfile](deploy/Caddyfile) — 单机 HTTPS 反向代理配置
- [deploy/agora.service](deploy/agora.service) — systemd 安全加固服务单元
- [deploy/agora.env.example](deploy/agora.env.example) — 生产环境变量样例（默认 `AGORA_REGISTRATION=closed`、`AGORA_LOG_FORMAT=json`）
- [deploy/backup-postgres.sh](deploy/backup-postgres.sh) / [deploy/restore-postgres.sh](deploy/restore-postgres.sh) — 带 SHA-256 校验的备份恢复脚本

---

## 技术实现与扩展

### 站内搜索

搜索页 `/search` 和接口 `GET /api/v1/search` 使用同一套检索逻辑。默认排序兼顾相关性、热度和时间，也可以切换到纯相关性或最近活跃优先。

<details>
<summary>查看索引、分词和排序细节</summary>

- **PostgreSQL 召回层**：`tsvector` GIN 索引 + `pg_trgm`（自动检测并启用；无扩展权限时平滑降级为 `ILIKE`）覆盖标题、正文、标签、版块与回复。
- **Go 可插拔精排层（`internal/search`）**：中英文混合分词（英文词元 + 中文二元 bigram），支持在线对比 `bm25f`（多字段 BM25 + 短语加分 + 热度与时间衰减）、`bm25_pure`（纯相关性）与 `recent`（最近活跃优先）。
- **结果可视化**：HTML 安全 `<mark>` 高亮摘要、无内联样式 `<progress>` 评分条与可展开的逐项评分拆解（Score Breakdown）。

</details>

### 账号与部署安全

<details>
<summary>查看会话管理、访问控制和日志细节</summary>

- **账号管理与认证安全**
  - 支持用户名或邮箱登录、`bcrypt` 密码哈希与恒定耗时防账号枚举校验；
  - `HttpOnly` + `SameSite=Lax`（公网/HTTPS 自动启用 `Secure`）数据库持久化 Session，后台每小时自动清理过期会话；
  - 账号管理页（`/account`）：修改昵称与简介、改密同一事务原子撤销旧会话、一键下线全部设备、公开个人主页（`/u/{username}`）；
  - 生产环境关闭网页自举管理员，首位管理员通过 `-init-admin` + `-admin-email` 管道命令初始化；管理员可调整角色、停用/恢复账号（立即撤销会话并阻断登录）及查看持久化治理日志。
- **反向代理、访问控制与日志**
  - 严格单机同域反代校验（仅信任回环地址 Caddy 覆盖的单值 `X-Forwarded-For` / `X-Forwarded-Proto=https`、`Host` 与 POST `Origin` 强校验）；
  - 零 `'unsafe-inline'` 严格 CSP、HSTS、一次性 `HttpOnly` Flash Cookie、请求体与查询长度上限、写接口与搜索滑动窗口限流；
  - `/playground` 与 `/api/v1/plugins` 在生产模式仅限管理员访问，`/healthz` 生产模式仅返回 `{"status":"ok"}`，搜索审计事件不记录原始搜索词与身份；
  - `log/slog` 结构化日志（生产默认 JSON，含 `X-Request-Id` 与 Panic 恢复中间件）、版本化数据库迁移（`schema_migrations` + PostgreSQL 咨询锁）与 `forum_installation` 环境隔离锁。

</details>

### 开发接口

Agora 用 Go 标准库 `net/http` 处理请求，用 `html/template` 渲染页面，通过 `embed.FS` 嵌入资源，并使用 `pgx/v5` 连接 PostgreSQL。开发者可以按需扩展存储、搜索排序和插件，具体示例见[贡献指南](CONTRIBUTING.md)。

| 扩展点 | 位置 | 可自行开发的功能 |
| --- | --- | --- |
| `store.Store` | `internal/store/store.go` | Redis 缓存层、读写分离、分库分表 |
| `search.Ranker` | `internal/search/engine.go` | 自定义 BM25 参数、同义词扩展、`pgvector` + RRF 融合排序 |
| `plugin.Plugin` | `internal/plugin/plugin.go` | 限流策略、敏感词过滤、Webhook 通知、审计与可观测扩展 |

---

## 构建与测试

PostgreSQL 端到端测试要求显式传入独立测试库 `TEST_DATABASE_URL`（每个测试自动在独立临时 Schema 中运行并清理，绝不触碰应用数据库）：

```bash
# 格式化与静态检查
make fmt
make vet

# 单元测试 + PostgreSQL 端到端集成/安全/治理测试
TEST_DATABASE_URL="postgres://user:pass@127.0.0.1:5432/agora_test?sslmode=disable" make test

# 交叉编译 Linux amd64 生产单二进制
make build-linux
```

## 项目结构

```text
Agora/
├── .github/                       # CI、Release 自动发布、Dependabot、Issue/PR 模板
├── deploy/                        # Caddy、systemd、环境变量、备份恢复脚本与 DEPLOY.md
├── scripts/local-pg.ps1           # Windows 无 Docker 本地 PostgreSQL 管理脚本
├── internal/
│   ├── model/                     # 领域模型、治理日志与评分拆解结构
│   ├── auth/                      # bcrypt 哈希、恒定耗时防枚举、Session 与 Flash Cookie
│   ├── store/                     # Store 接口、版本化迁移(sql/001..002)、环境隔离与 PostgreSQL 实现
│   ├── search/                    # 中英文混合分词、BM25F/纯相关性/时间排序器与安全高亮
│   ├── plugin/                    # 插件注册表、限流中间件与事件审计流
│   └── web/                       # 安全中间件、结构化访问日志、业务处理器、嵌入式模板与静态资源
├── main.go / release.go           # 启动入口、slog 日志、后台会话清理与生产校验
├── main_test.go / release_test.go # PostgreSQL 端到端集成、隔离与治理测试
├── CONTRIBUTING.md                # 贡献与扩展开发指南
├── SECURITY.md                    # 安全政策与漏洞报告通道
├── CODE_OF_CONDUCT.md             # 社区行为准则
├── CHANGELOG.md                   # 版本更新日志
├── Makefile                       # 常用开发与构建命令
└── LICENSE                        # MIT 许可证
```

## 参与贡献与安全反馈

- 参与开发与提交 PR 请阅读 [CONTRIBUTING.md](CONTRIBUTING.md) 与 [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)
- 报告安全漏洞请遵循 [SECURITY.md](SECURITY.md)
- 本项目采用 [MIT 许可证](LICENSE)
