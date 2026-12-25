<div align="center">

# Agora

**一个轻量、克制、注重内容沉淀的 Go 开源社区与专栏引擎**  
单二进制约 15 MB · PostgreSQL + 可选 128 MB Redis · 楼中楼讨论 · 双链知识图谱 · 一键导出 Obsidian

[简体中文](README.md) · [English](README_EN.md)

[![CI](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml/badge.svg)](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/LC-crypto-max/Agora)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/LC-crypto-max/Agora?include_prereleases)](https://github.com/LC-crypto-max/Agora/releases)

[下载发行版](https://github.com/LC-crypto-max/Agora/releases/latest) · [更新日志](CHANGELOG.md) · [设计思考与取舍](#设计思考与工程权衡) · [与主流论坛对比](#与主流开源论坛的取舍对比) · [实机界面](#实机界面预览) · [快速试玩](#30-秒本地试玩) · [技术附录](docs/TECHNICAL_APPENDIX.md)

<br/>

<img src="docs/media/agora-preview.gif" alt="Agora 实机预览" width="880" />

<sub>完整 1080p 演示视频见 <a href="docs/promo/agora-promo.mp4"><code>docs/promo/agora-promo.mp4</code></a></sub>

</div>

---

## 设计思考与工程权衡

开源论坛并不缺，但自己真正想搭一个中小规模社区时，往往会碰到几个具体问题：传统 PHP 论坛交互和实时性偏旧；Discourse 功能很全，但内存门槛高、依赖偏重；而大多数社区的讨论过几天就沉进时间流，好内容很难留下来。

Agora 在设计与迭代中，重点做了四件事：

### 1. 界面做减法，把注意力还给阅读和讨论
- 早期版本曾把所有入口和搜索打分细节都摆在前端页面上，结果界面显得拥挤、像工程后台。后来反复做了减法：顶栏锁定单行、只留最常用的 4 个入口；把预测市场、时光胶囊这类次要玩法收进顶栏「更多」菜单与侧栏；搜索页去掉 `BM25F` / `tsvector` 这类对普通读者没有意义的术语，只保留「综合推荐 / 精准匹配 / 最新发布」三种直观排序，底层原理统一收进 [技术附录](docs/TECHNICAL_APPENDIX.md)。
- 阅读端补了「悬浮速览窗」（列表里直接右侧滑出预览正文和热评，减少反复跳转）和段落级边注（针对某一段落直接讨论，不污染底部楼层）。

### 2. 数据搜索优化：为什么先不上 Elasticsearch
- 对于十万篇帖子以内的技术社区或团队知识库，单独养一套 ES 往往要先吃掉 2–4 GB 内存，还要处理主库与搜索引擎之间的数据同步延迟。
- Agora 采用 **PostgreSQL 候选召回（`tsvector` GIN + `pg_trgm`）+ Go 内存多字段精排** 的两阶段方案：标题、标签、正文、评论赋予不同权重，兼顾精确短语匹配、互动热度与时间衰减。发帖后立刻可搜，且不增加任何额外搜索组件运维成本；若未来数据规模真正跨过几十万贴拐点，`internal/search` 里的 `Ranker` 接口也支持平滑替换为专业搜索引擎。

### 3. 为什么要加一层轻量 Redis，以及如何做异步削峰填谷
- Go 本身借助 Goroutine 可以轻松维持上万并发连接，单机真正的短板通常先出在 **PostgreSQL 热点读** 与 **热门帖高频更新的行锁竞争**（尤其是每次访问都同步执行 `UPDATE posts SET view_count = view_count + 1`）。
- Agora 保持**不依赖中间件也能启动**，同时在配置 `REDIS_URL`（如 `docker-compose.yml` 内置的 128 MB `redis:7-alpine`）后自动开启三层保护：
  1. **热点缓存 + `singleflight` 防击穿**：版块、榜单、知识图谱与公开首页列表走 Cache-Aside 缓存，版本号 `O(1)` 失效；热点过期瞬间的并发回源合并为 1 次数据库查询（本机 Docker 实测首页响应从 `39 ms` 降至 `4.8 ms`）。
  2. **浏览量异步削峰填谷**：高并发读帖时的浏览量先写入 Redis Hash 缓冲区，再由后台协程定时通过单条 `UNNEST` SQL 批量写回 PostgreSQL，进程优雅关闭时补刷剩余增量，彻底避开单行写锁竞争。
  3. **分布式原子限流 + Fail-Open 降级**：写接口与搜索防刷走 Redis Lua 原子计数；一旦 Redis 重启或超时，缓存与限流均自动降级回 PostgreSQL 与本地滑动窗口，不拖垮主站。
- 在业务量真正需要多机异步任务之前，暂不引入 Kafka 等重型消息队列，保持架构轻巧可控。

### 4. 让有价值的讨论沉淀下来，且不锁定数据
- 同一站点内融合了 **贴吧式楼中楼讨论**（连续楼层、两层楼中楼、只看楼主、划词引用）、**Markdown 专栏博客**（TOC 目录、连载系列、RSS）、**悬赏问答** 与 **正反辩论台**（阵营立场与势能比例条）。
- 在任意帖子里用 `[[#帖子ID]]` 或 `[[标题关键词]]` 即可建立双向链接，在 `/graph` 查看引用脉络。单帖可导出为 Markdown，**导出 Obsidian Vault (.zip)** 可打包最多 20 篇帖子（置顶优先，其余按发布时间倒序），附带 `.obsidian/graph.json`。

---

## 与主流开源论坛的取舍对比

| 维度 | **Agora (Go)** | Discourse (Ruby) | Flarum (PHP) | 传统论坛 (Discuz! 等) |
| --- | --- | --- | --- | --- |
| **部署体积与内存** | **~15 MB 单二进制 / 30–50 MB 空载内存** | 容器较重 / 官方建议 2–4 GB 起 | PHP-FPM + Nginx + Composer | 依赖偏重、插件升级易冲突 |
| **缓存与高并发** | 可选 **128 MB Redis**（热点缓存 + 浏览量异步批量落库） | 强绑定 Redis + Sidekiq | 依赖外部扩展 | 依赖外挂缓存与静态化 |
| **贴吧楼中楼 & 只看楼主** | **原生内置** | 扁平时间流 | 扁平时间流 | 有，但前端交互偏旧 |
| **专栏博客 & 段落边注** | **原生内置** | 需插件拼装 | 需插件拼装 | 无 |
| **双链图谱 & Obsidian 导出** | **原生内置 `/graph` 与 `.zip` 仓库导出** | 无 | 无 | 无 |
| **正反辩论台** | **原生内置**（正反立场与筛选） | 无 | 无 | 需插件 |
| **实时推送（SSE）** | **原生内置**（新回复提醒、在线共读、实时广场） | MessageBus | 第三方 Pusher | 轮询为主 |
| **多端与登录** | Web + PWA/Capacitor + **7 MB Windows 原生桌面端** + GitHub/QQ/微信登录 | Web / App | Web | Web |

---

## 实机界面预览

| 首页列表与焦点看板 | 右侧免跳转「悬浮速览窗」 |
| :---: | :---: |
| <img src="docs/media/01-home-light.png" alt="首页浅色模式" width="440" /> | <img src="docs/media/02-peek-drawer.png" alt="悬浮速览窗" width="440" /> |
| **双向链接知识图谱与 Obsidian 导出** | **正反辩论台、楼中楼与段落边注** |
| <img src="docs/media/03-knowledge-graph.png" alt="社区知识图谱" width="440" /> | <img src="docs/media/04-debate-arena.png" alt="正反辩论台" width="440" /> |
| **站内搜索（零 ES 依赖）** | **深色模式与顶栏「更多」菜单** |
| <img src="docs/media/05-search-clean.png" alt="站内搜索" width="440" /> | <img src="docs/media/06-dark-mode-more.png" alt="深色模式" width="440" /> |

---

## 30 秒本地试玩

脚本会自动拉起 **PostgreSQL + Redis (128 MB) + Agora**，并在空库时自动写入示例帖子、双链图谱与辩论台：

```bash
# Linux / macOS / WSL2
git clone https://github.com/LC-crypto-max/Agora.git
cd Agora
bash scripts/try-agora.sh
```

```powershell
# Windows (PowerShell)
git clone https://github.com/LC-crypto-max/Agora.git
cd Agora
powershell -ExecutionPolicy Bypass -File .\scripts\try-agora.ps1
```

也可以直接使用 Docker Compose：

```bash
cp deploy/docker.env.example .env
docker compose up -d --build
```

启动后访问 `http://127.0.0.1:8080/`（本地试玩默认账号：`admin` / `Admin1234!` 或 `linus_gopher` / `Member1234!`）。

### 本地源码运行（无需 Docker）

需要 Go 1.26+ 与 PostgreSQL 16+：

```powershell
# Windows：初始化并启动本地独立 PostgreSQL 后启动
powershell -ExecutionPolicy Bypass -File .\scripts\local-pg.ps1 -Action init
powershell -ExecutionPolicy Bypass -File .\scripts\local-pg.ps1 -Action start
go run . -seed
```

```bash
# Linux / macOS
export DATABASE_URL="postgres://agora:<password>@127.0.0.1:5432/agora?sslmode=disable"
go run . -seed
```

---

## 多端入口与多账号登录

- **多账号 OAuth2 登录与绑定**：支持 **GitHub**、**QQ 互联**、**微信扫码（网站应用）** 登录，并可在 `/account` 自由绑定或解绑多个第三方账号（环境变量留空则自动隐藏对应入口，参见 [deploy/docker.env.example](deploy/docker.env.example)）。
- **移动端**：内置 PWA（`/manifest.webmanifest`、`/sw.js`、移动端底部导航）与 [clients/mobile-capacitor/](clients/mobile-capacitor/README.md) 打包工程。
- **Windows 原生桌面端**：[clients/windows-desktop/](clients/windows-desktop/README.md) 基于纯 Go + WebView2（`CGO_ENABLED=0`，约 7 MB，零 Electron 依赖）。

---

## 延伸文档

- **[技术原理附录（docs/TECHNICAL_APPENDIX.md）](docs/TECHNICAL_APPENDIX.md)**：搜索召回与 BM25F 多字段精排权重、HN Gravity / Wilson 排序、Redis `singleflight` 与浏览量写回缓冲、SSE 实时广播、零内联 CSP 安全基线及扩展接口。
- **[公网生产部署手册（deploy/DEPLOY.md）](deploy/DEPLOY.md)**：单台 Linux + Caddy 自动 HTTPS、systemd 安全加固、每日备份与恢复演练。
- **[社区分享参考稿（docs/PROMO_KIT.md）](docs/PROMO_KIT.md)**：面向 V2EX、Show HN、Reddit、技术周刊与短视频的说明模板。

---

## 构建与测试

```bash
make fmt
make vet
go test -count=1 ./...
make build-linux
```

## 开源协议

本项目基于 [MIT 许可证](LICENSE) 开源，欢迎提交 Issue 与 Pull Request（参阅 [CONTRIBUTING.md](CONTRIBUTING.md) 与 [SECURITY.md](SECURITY.md)）。
