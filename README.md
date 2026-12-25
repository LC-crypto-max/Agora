# Agora

[![CI](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml/badge.svg)](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/LC-crypto-max/Agora)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/LC-crypto-max/Agora?include_prereleases)](https://github.com/LC-crypto-max/Agora/releases)

**Agora 是一款可自托管的开源知识社区与专栏博客引擎**，融合国内贴吧的高频互动、Discourse / Flarum 的流畅阅读体验以及双链知识图谱的长期沉淀能力。

后端基于 Go 标准库与 PostgreSQL，所有页面模板与静态资源打包进单个二进制文件；既可一台 Linux 服务器通过 Docker 一键上线，也提供移动端与 Windows 原生桌面客户端入口。

[核心亮点](#核心功能) · [快速启动](#本地快速启动) · [Linux Docker 部署](#docker-一键部署推荐) · [多端与 OAuth2 登录](#多端入口与多账号登录) · [技术原理附录](docs/TECHNICAL_APPENDIX.md)

---

## 核心功能

### 1. 多形态社区内容：讨论帖 × 专栏博客 × 悬赏问答 × 正反辩论台
- **同一平台覆盖 4 种内容形态**：轻量「💬 讨论帖」、长文「📖 专栏博客」（自动目录 TOC、连载系列、预计阅读时长、RSS `/feed.xml`）、带经验质押的「❓ 悬赏问答」（采纳最佳答案自动结算 XP）以及结构化「⚖️ 正反辩论台」（正方/反方/中立立场交锋与势能天平）。
- 内置安全 GFM Markdown 渲染引擎，支持分屏实时预览、代码块一键复制、草稿本地保存与正文编辑修订历史。

### 2. 贴吧级高频互动与沉浸阅读
- **楼中楼讨论体验**：连续楼层号（`#2楼`、`#3楼`）、两层楼中楼（`回复 @某人`）、一键「只看楼主」、划词引用回复与可最小化悬浮编辑器。
- **高效信息消费**：右侧「悬浮速览窗」免跳转快读帖子正文与热评、Medium 风格段落级边注（Marginalia）、右侧阅读进度时间轴、无刷新点赞与多维 Emoji 表态（👍 🔥 💡 🎉 👀）。

### 3. 双向链接 `[[双链]]` 与社区知识图谱（`/graph`）
- 在任意帖子或专栏中使用 `[[#帖子ID]]` 或 `[[标题关键词]]` 建立语义双向链接，详情页自动汇总「反向引用」列表。
- 访问 `/graph` 即可在交互式知识星系图谱中按双链、专栏与标签探索社区沉淀的知识脉络，避免优质内容沉底。

### 4. 活跃激励、实时互动与社区治理
- **签到成长体系**：每日签到与连签加成、12 级经验称号（`Lv.1`–`Lv.12`）、信任等级（`TL0`–`TL3`）、侧栏活跃榜、作者悬停名片与动态成就勋章。
- **实时社区体验**：新回复与站内通知实时推送、右下角「实时广场」轻聊天与可选飘屏弹幕、全站 `Ctrl+K` 命令面板与快捷键导航（按 `?` 查看）。
- **直觉化站内搜索与推荐**：支持中英文混合检索标题、正文、标签与回复，提供「综合推荐」「精准匹配」「最新发布/活跃」三种直观排序；首页提供智能推荐、热门讨论与最近活跃视图。
- **完善治理工具**：管理员可置顶、加精、锁定主题、管理用户角色与停用账号、处理举报队列并审阅持久化治理日志。

> 除上述核心能力外，Agora 也在社区实验室（通过 `Ctrl+K` 命令面板或页脚进入）提供了「经验预测市场（`/predictions`）」与「时光胶囊馆（`/capsules`）」等可选趣味玩法。

---

## 多端入口与多账号登录

- **多账号 OAuth2 登录与绑定**：支持 **GitHub**、**QQ 互联**、**微信扫码（网站应用）** 一键登录，并可在个人中心（`/account`）自由绑定或解绑多个第三方账号（环境变量按需开启，参见 [deploy/docker.env.example](deploy/docker.env.example)）。
- **移动端体验（PWA + Capacitor）**：内置 `/manifest.webmanifest`、`/sw.js`、移动端原生感底部导航与 Bearer Token REST API，支持手机浏览器直接添加到桌面，也提供 [clients/mobile-capacitor/](clients/mobile-capacitor/README.md) 打包 Android / iOS 应用。
- **Windows 原生桌面客户端**：提供 [clients/windows-desktop/](clients/windows-desktop/README.md) 纯 Go + WebView2 轻量桌面客户端（零 Electron / Node 依赖），开箱连接自建 Agora 站点。

---

## Docker 一键部署（推荐）

项目根目录已提供多阶段精简 [Dockerfile](Dockerfile) 与 [docker-compose.yml](docker-compose.yml)（内置 PostgreSQL + 轻量 128MB `redis:7-alpine` 缓存加速与健康检查）：

```bash
# 1. 复制并按需编辑环境变量（数据库密码、公网域名及可选的 GitHub/QQ/微信 OAuth2 凭据）
cp deploy/docker.env.example .env

# 2. 构建并后台启动 Agora + PostgreSQL
docker compose up -d --build
```

启动后默认监听 `http://127.0.0.1:8080`。如需配置 Caddy 自动 HTTPS、systemd 加固服务与自动定时备份，请查看完整运维手册：[deploy/DEPLOY.md](deploy/DEPLOY.md)。

---

## 本地快速启动

本地源码运行需要 Go 1.24+（见 `go.mod`）和 PostgreSQL 16+：

### Windows 本地运行

```powershell
# 1. 初始化并启动项目独立本地 PostgreSQL（凭据写入被 .gitignore 忽略的 .env）
powershell -ExecutionPolicy Bypass -File .\scripts\local-pg.ps1 -Action init
powershell -ExecutionPolicy Bypass -File .\scripts\local-pg.ps1 -Action start

# 2. 本地演示模式启动（仅在本地显式传入 -seed 时写入演示数据）
go run . -seed
```

### Linux / macOS 本地运行

```bash
export DATABASE_URL="postgres://agora:<password>@127.0.0.1:5432/agora?sslmode=disable"
go run . -seed
```

访问 `http://127.0.0.1:8080/`。本地演示账号（仅 `AGORA_ENV=local` 且 `-seed` 下写入）：
- 管理员：`admin` / `Admin1234!`
- 普通成员：`linus_gopher` / `Member1234!`

---

## 技术原理与开发者附录

如果你希望深入了解 Agora 的底层工程细节，请直接阅读 **[技术原理附录（docs/TECHNICAL_APPENDIX.md）](docs/TECHNICAL_APPENDIX.md)**，其中涵盖：

- **站内搜索架构**：PostgreSQL `tsvector` GIN + `pg_trgm` 召回、中英文 Bigram 分词、多字段 BM25F 权重与 `/api/v1/search` 评分拆解接口；
- **轻量 Redis 高并发加速**：可选 `REDIS_URL` 开启热点缓存 + `singleflight` 防击穿、浏览量批量异步落库与分布式原子限流（Redis 不可用时自动无感降级）；
- **推荐与热度算法**：Hacker News Gravity 时间衰减、Wilson Score 置信分与个性化推荐加权；
- **实时架构**：PostgreSQL `LISTEN/NOTIFY` + Go SSE 广播 Hub 与零内联样式弹幕；
- **安全基线与扩展点**：零 `'unsafe-inline'` 严格 CSP、单机同域反代校验、OAuth2 防 CSRF 状态机制，以及 `Store` / `Ranker` / `Plugin` / `OAuth Provider` 扩展开发接口。

---

## 构建与测试

```bash
# 代码格式化与静态检查
make fmt
make vet

# 运行全部单元测试（传入独立测试库 TEST_DATABASE_URL 时同时运行完整 PostgreSQL 端到端测试）
go test -count=1 ./...

# 交叉编译 Linux amd64 静态单二进制
make build-linux
```

## 项目结构

```text
Agora/
├── docs/TECHNICAL_APPENDIX.md     # 技术原理附录（搜索/推荐算法、实时架构、安全与扩展）
├── clients/
│   ├── mobile-capacitor/          # 移动端 Capacitor 打包工程（Android / iOS）
│   └── windows-desktop/           # Windows 纯 Go + WebView2 原生桌面客户端
├── deploy/                        # Caddy、systemd、docker.env.example、备份脚本与 DEPLOY.md
├── internal/
│   ├── auth/                      # bcrypt、防枚举校验、Session 与 Flash Cookie
│   ├── cache/                     # 轻量可选 Redis 客户端、Lua 原子限流与浏览量缓冲原语
│   ├── level/                     # 12 级经验成长、签到连签与信任等级体系
│   ├── markdown/                  # 安全 GFM Markdown、双链 [[wikilinks]] 与 TOC 生成
│   ├── model/                     # 领域模型、治理日志与评分拆解结构
│   ├── oauth/                     # GitHub / QQ / 微信 OAuth2 登录与多账号绑定
│   ├── plugin/                    # 插件注册表、限流中间件与事件审计流
│   ├── ranking/                   # 热门衰减、Wilson 置信分与个性化推荐
│   ├── realtime/                  # PostgreSQL LISTEN/NOTIFY + Go SSE 实时推送 Hub
│   ├── search/                    # 中英文分词、BM25F/精准/时间精排与安全高亮
│   ├── store/                     # Store 接口、版本化 SQL 迁移(001..006) 与 PostgreSQL 实现
│   └── web/                       # 安全中间件、HTTP/REST 处理器、嵌入式模板与静态资源
├── Dockerfile / docker-compose.yml
├── main.go / release.go
├── CONTRIBUTING.md / SECURITY.md / LICENSE
```

## 参与贡献与安全反馈

- 参与开发与提交 PR 请阅读 [CONTRIBUTING.md](CONTRIBUTING.md) 与 [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)
- 报告安全漏洞请遵循 [SECURITY.md](SECURITY.md)
- 本项目采用 [MIT 许可证](LICENSE)
