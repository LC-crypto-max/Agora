<div align="center">

# Agora

**15 MB 单二进制 Go 开源知识社区引擎**  
把**贴吧楼中楼的烟火气**、**专栏博客的精致排版**与 **Obsidian 风格双链知识图谱**装进一台轻量服务器。

[简体中文](README.md) · [English](README_EN.md)

[![CI](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml/badge.svg)](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/LC-crypto-max/Agora)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/LC-crypto-max/Agora?include_prereleases)](https://github.com/LC-crypto-max/Agora/releases)

[30 秒一键试玩](#30-秒一键试玩) · [为什么选 Agora](#为什么选择-agora与主流开源论坛对比) · [实机预览](#界面与实机预览) · [多端与 OAuth2](#多端入口与多账号登录) · [技术原理附录](docs/TECHNICAL_APPENDIX.md) · [宣发物料包](docs/PROMO_KIT.md)

<br/>

<img src="docs/media/agora-preview.gif" alt="Agora 动态预览" width="880" />

<sub>📺 完整 1080p 宣传视频见 <a href="docs/promo/agora-promo.mp4"><code>docs/promo/agora-promo.mp4</code></a></sub>

</div>

---

## 为什么选择 Agora？（与主流开源论坛对比）

传统开源论坛往往走向两个极端：要么架构老旧（同步阻塞、难做实时交互），要么体量庞大（动辄 2–4 GB 内存起步、强绑定复杂组件、二开成本高）。**Agora 用单二进制 Go + PostgreSQL + 可选 128 MB Redis，提供「小服务器就能扛住高并发」的现代知识社区体验：**

| 对比维度 | **Agora (Go)** | Discourse (Ruby) | Flarum (PHP) | 传统论坛 (Discuz! 等) |
| --- | --- | --- | --- | --- |
| **部署体积与空载内存** | **~15 MB 单二进制 / 30–50 MB 内存** | 重型容器 / 官方建议 2–4 GB 起 | PHP-FPM + Nginx + Composer | PHP + 多扩展，运维偏重 |
| **高并发加速** | 原生 Goroutine + 可选 **128 MB Redis**（热点 **~4.8 ms** / 浏览量批量落库） | 强制绑定 Redis + Sidekiq | 依赖外部缓存插件 | 依赖外挂缓存与静态化 |
| **贴吧楼中楼 & 只看楼主** | **原生内置**（连续楼层、两层楼中楼、只看楼主、划词引用） | 扁平流（无经典楼中楼） | 扁平流 | 有，但交互体验偏旧 |
| **专栏博客 & 段落批注** | **原生内置**（TOC 目录、连载系列、Medium 风格段落边注） | 需插件拼装 | 需插件拼装 | 无 |
| **双向链接 `[[双链]]` & 图谱** | **原生内置 `/graph` 交互式知识星系** | 无 | 无 | 无 |
| **Obsidian 知识库一键导出** | **原生内置**（单帖 `.md` + 全站 `.zip` Vault 含 `.obsidian/graph.json`） | 无 | 无 | 无 |
| **Kialo 风格正反辩论台** | **原生内置**（正反阵营势能天平 + 阵营筛选） | 无 | 无 | 需插件 |
| **实时互动（SSE + 弹幕）** | **原生内置**（同屏共读、实时通知、广场聊天与轻弹幕） | 依赖 MessageBus | 依赖 Pusher/第三方 | 轮询为主 |
| **多端与本土账号生态** | Web + **PWA/Capacitor 移动端** + **7 MB Windows 原生桌面端** + **GitHub/QQ/微信登录** | Web / App | Web | Web |

---

## 界面与实机预览

| 温暖编辑风首页 & Bento 看板 | 右侧免跳转「悬浮速览窗」 |
| :---: | :---: |
| <img src="docs/media/01-home-light.png" alt="首页浅色模式" width="440" /> | <img src="docs/media/02-peek-drawer.png" alt="悬浮速览窗" width="440" /> |
| **双向链接 `[[双链]]` 知识图谱 & Obsidian 导出** | **Kialo 风格正反辩论台 & 段落边注** |
| <img src="docs/media/03-knowledge-graph.png" alt="社区知识图谱" width="440" /> | <img src="docs/media/04-debate-arena.png" alt="正反辩论台" width="440" /> |
| **直觉化站内搜索（零 ES 依赖）** | **丝滑深色模式 & 顶栏「更多」实验室菜单** |
| <img src="docs/media/05-search-clean.png" alt="站内搜索" width="440" /> | <img src="docs/media/06-dark-mode-more.png" alt="深色模式" width="440" /> |

---

## 30 秒一键试玩

无需手动配置数据库或环境变量，一键拉起 **PostgreSQL + Redis (128 MB) + Agora** 并自动填充演示帖子、双链图谱与辩论台：

### Linux / macOS / WSL2

```bash
git clone https://github.com/LC-crypto-max/Agora.git
cd Agora
bash scripts/try-agora.sh
```

### Windows（PowerShell）

```powershell
git clone https://github.com/LC-crypto-max/Agora.git
cd Agora
powershell -ExecutionPolicy Bypass -File .\scripts\try-agora.ps1
```

### 或直接使用 Docker Compose

```bash
cp deploy/docker.env.example .env
docker compose up -d --build
```

启动后访问 `http://127.0.0.1:8080/`（本地试玩演示账号：`admin` / `Admin1234!` 或 `linus_gopher` / `Member1234!`）。

---

## 五大核心亮点

### 1. 多形态社区内容：讨论帖 × 专栏博客 × 悬赏问答 × 正反辩论台
- 同一平台无缝切换 4 种内容形态：**讨论帖**、带 TOC 目录与连载系列的 **Markdown 专栏博客**、带经验质押的 **悬赏问答**（采纳最佳答案自动结算 XP）以及 Kialo 风格 **正反辩论台**（阵营立场 + 实时势能天平）。
- 内置安全 GFM Markdown 渲染器、分屏预览、草稿自动保存、代码块一键复制与正文修订历史。

### 2. 贴吧级高频互动 × 零打断沉浸阅读
- **经典贴吧体验**：连续楼层号（`#2楼`、`#3楼`）、两层楼中楼（`回复 @某人`）、一键「只看楼主」、划词引用回复、可最小化悬浮编辑器。
- **高效信息消费**：点击「悬浮速览」在右侧滑出抽屉直接快读正文与热评；Medium 风格段落边注（Marginalia）让读者针对任意一句话展开讨论而不污染底部楼层。

### 3. 双向链接 `[[双链]]`、知识图谱与 Obsidian 一键带走
- 在任意帖子中使用 `[[#帖子ID]]` 或 `[[标题关键词]]` 建立语义双链，自动生成「反向引用」面板与 `/graph` 交互式知识星系图谱。
- **数据主权零锁定**：任意帖子支持一键 `导出 .md`（含 YAML Frontmatter 与回复精选）；图谱页支持一键 **`导出 Obsidian Vault (.zip)`**（自动把 `[[#ID]]` 转为 Obsidian 双链并附带 `.obsidian/graph.json`，解压即用）。

### 4. 轻量高并发架构 + 实时社区体验
- **可选 128 MB Redis 缓存加速**：配置 `REDIS_URL` 后自动开启热点缓存、`singleflight` 防击穿、浏览量批量异步落库（彻底消除热点帖数据库行锁）与分布式 Lua 限流；未配置或 Redis 断连时自动无感降级为纯 PostgreSQL 运行。
- **零 ES 依赖站内搜索**：中英文混合检索标题、正文、标签与回复，提供「综合推荐 / 精准匹配 / 最新发布」三种直观排序。
- **实时与成长体系**：SSE 实时新回复推送、同屏共读计数、右下角实时广场轻聊天与可选飘屏弹幕；每日签到、12 级经验称号、信任等级（`TL0`–`TL3`）与管理员治理审计队列；社区实验室另附「经验预测市场」与「时光胶囊馆」。

### 5. 多端入口与多账号 OAuth2 登录
- **多账号登录与绑定**：原生支持 **GitHub**、**QQ 互联**、**微信扫码（网站应用）** 一键登录，并在 `/account` 支持多第三方账号自由绑定与解绑（按需填写环境变量即可开启，见 [deploy/docker.env.example](deploy/docker.env.example)）。
- **多端直达**：
  - **Linux Docker 服务端**：多阶段极简镜像 + Caddy 自动 HTTPS 运维手册（[deploy/DEPLOY.md](deploy/DEPLOY.md)）；
  - **移动端入口**：内置 PWA（`/manifest.webmanifest`、`/sw.js`、底部原生 Tab 栏）与 [clients/mobile-capacitor/](clients/mobile-capacitor/README.md) Android/iOS 打包工程；
  - **Windows 原生桌面端**：[clients/windows-desktop/](clients/windows-desktop/README.md) 纯 Go + WebView2 轻量客户端（~7 MB，零 Electron / Node 依赖）。

---

## 本地源码运行（无需 Docker）

需要 Go 1.24+ 与 PostgreSQL 16+：

```powershell
# Windows：初始化并启动项目独立本地 PostgreSQL，然后以本地演示模式运行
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

## 文档、技术附录与推广物料

- **[技术原理附录（docs/TECHNICAL_APPENDIX.md）](docs/TECHNICAL_APPENDIX.md)**：PostgreSQL + Go BM25F 多字段搜索、HN Gravity / Wilson 推荐算法、Redis `singleflight` 与浏览量写回缓冲、SSE + `LISTEN/NOTIFY` 实时广播、零内联严格 CSP 安全基线及扩展接口。
- **[全渠道宣发与推广物料包（docs/PROMO_KIT.md）](docs/PROMO_KIT.md)**：面向 V2EX、Show HN、Reddit、阮一峰科技爱好者周刊、掘金/少数派与 B 站短视频的发布文案与分镜稿。
- **[1080p 宣传视频（docs/promo/agora-promo.mp4）](docs/promo/agora-promo.mp4)**：基于实机高清画面生成的 37 秒产品宣传片（复现脚本：[scripts/build_promo_video.py](scripts/build_promo_video.py)）。
- **[公网生产部署手册（deploy/DEPLOY.md）](deploy/DEPLOY.md)**：Caddy HTTPS、systemd 安全加固、每日备份与恢复演练。

---

## 构建与测试

```bash
make fmt
make vet
go test -count=1 ./...
make build-linux
```

## 参与贡献与开源协议

- 欢迎提交 Issue 与 Pull Request，请先阅读 [CONTRIBUTING.md](CONTRIBUTING.md) 与 [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)。
- 报告安全漏洞请遵循 [SECURITY.md](SECURITY.md)。
- 本项目基于 [MIT 许可证](LICENSE) 开源。
