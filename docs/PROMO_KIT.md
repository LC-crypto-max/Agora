# Agora 全渠道宣发与推广物料包（Launch Kit）

本文档为 Agora 的开源首发准备了**直接可复制发布**的社区文案、短视频配音分镜稿与上线检查清单。所有文案均已针对对应平台的社区氛围调校（去营销味、重工程实测与极简体验）。

配套视觉素材位置：
- **1080p 宣传视频**：`docs/promo/agora-promo.mp4`
- **README 动图预览**：`docs/media/agora-preview.gif`
- **6 张 1440×900 高清实机截图**：`docs/media/01-home-light.png` ~ `06-dark-mode-more.png`

---

## 一、V2EX 首发帖（推荐节点：`/go/share` 或 `/go/programmer`）

**标题建议（三选一）：**
1. `开源了一个 15MB 单二进制 Go 论坛引擎 Agora：把贴吧楼中楼、专栏博客和 Obsidian 双链知识图谱装进小服务器`
2. `[开源自荐] Agora：一台 2C2G 小鸡就能跑的轻量知识社区（Go + PG + 可选 Redis，支持一键导出 Obsidian 知识库）`
3. `嫌 Discourse 太吃内存？用 Go 写了个极轻的开源社区 Agora，实测 Redis 热点 4.8ms，带双链图谱和正反辩论台`

**正文：**

> 折腾自建社区的时候一直觉得有点割裂：
> - 老牌 PHP 论坛互动停留在十年前，实时推送和 Markdown 体验一般；
> - Discourse 功能很全，但官方建议 2–4GB 内存起步，容器重、二次开发门槛也高；
> - 好不容易在社区里攒下的干货，过两周就被时间流冲到底部，很难沉淀成体系。
>
> 所以用 Go 标准库 + PostgreSQL 做了 **Agora**，打包出来是一个 **~15MB 的单二进制文件**，空载内存三四十 MB，最近也刚补上了可选的轻量 128MB Redis 缓存，想分享给各位折腾 Homelab / 技术团队社区的朋友拍砖。
>
> ### 和传统开源论坛的几个主要区别
> 1. **四种内容形态合一**：除了常规讨论帖，还原生支持「Markdown 专栏博客（带 TOC 和连载）」「经验悬赏问答」以及 Kialo 风格的「正反辩论台（正反势能天平 + 阵营筛选）」。
> 2. **贴吧级楼中楼 + 零打断阅读**：连续楼层号、两层楼中楼、只看楼主、划词引用、右侧免跳转「悬浮速览窗」，以及类似 Medium 的「段落级边注（Marginalia）」。
> 3. **双链 `[[wikilinks]]` 知识图谱 + 一键导出 Obsidian Vault**：写帖时用 `[[#帖子ID]]` 就能在 `/graph` 生成交互式知识星系；更关键的是**不锁定数据**——任意帖子可以一键导出 `.md`，图谱页还能一键打包全站成 Obsidian Vault (`.zip`，自带 `.obsidian/graph.json`)，解压就能用 Obsidian 打开。
> 4. **轻量高并发 + 零 ES 依赖搜索**：不配 Redis 时纯 PG 就能跑；配了 `REDIS_URL` 自动开启 `singleflight` 热点缓存 + 浏览量批量异步落库（避免热点帖 PG 行锁）+ 分布式限流，本机 Docker 实测首页从 `39ms` 降到 `4.8ms`。站内搜索直接用 PG + Go 多字段精排，省掉几 GB 内存的 ES。
> 5. **多端 + 本土账号**：内置 PWA 移动端、7MB 纯 Go WebView2 的 Windows 原生桌面端，以及 GitHub / QQ / 微信扫码登录与绑定。
>
> ### 30 秒本机试玩
> ```bash
> git clone https://github.com/LC-crypto-max/Agora.git
> cd Agora && bash scripts/try-agora.sh
> # Windows: powershell -ExecutionPolicy Bypass -File .\scripts\try-agora.ps1
> ```
>
> GitHub 地址：`https://github.com/LC-crypto-max/Agora`（MIT 协议）
>
> 欢迎大家在评论区提建议或吐槽——特别想听听大家对 **双链图谱交互** 和 **极简部署体验** 的真实反馈！

---

## 二、Hacker News `Show HN`（英文原味工程师口吻）

**Title:**
`Show HN: Agora – A 15MB single-binary Go forum with wikilinks, debates, and 1-click Obsidian export`

**First Comment (Author's Note):**

> Hi HN,
>
> I built Agora because I wanted a self-hosted community engine that sits in the sweet spot between lightweight single-binary Go tools (like Memos/PocketBase) and full-featured modern forums (like Discourse).
>
> Most self-hosted forums either need 2–4 GB RAM out of the box or turn discussions into a linear feed where great technical threads get buried within a week.
>
> A few architectural choices we made in Agora:
> - **15 MB static Go binary + PostgreSQL (zero external middleware required)**: Server-rendered `html/template` with progressive enhancement, strict zero-`'unsafe-inline'` CSP (enforced in CI), and native SSE for live replies, co-reading presence, and notifications.
> - **Optional 128 MB Redis acceleration (`REDIS_URL`)**: Wraps `store.Store` with a fail-open decorator providing `singleflight` stampede protection, O(1) epoch-versioned feed invalidation, atomic Lua rate limiting, and write-behind view-count batching (`UNNEST` SQL every 10s) to eliminate hot-row lock contention on viral posts.
> - **Knowledge graph + zero vendor lock-in**: Posts support `[[#ID]]` / `[[Title]]` wikilinks rendered in an interactive `/graph`. Any post exports cleanly to Markdown with YAML frontmatter, and `/api/v1/export/vault.zip` packages the whole community into an Obsidian-ready vault (complete with `.obsidian/graph.json`).
> - **Structured debates & paragraph marginalia**: Beyond discussions and blog articles, threads can run as Kialo-style pro/con debates with a stance meter, and readers can leave Medium-style side annotations on individual paragraphs.
> - **Multi-platform clients**: Ships with PWA support, a Capacitor mobile wrapper, and a 7 MB pure-Go (`CGO_ENABLED=0`) Windows WebView2 native desktop client.
>
> You can try it locally in ~30 seconds with `bash scripts/try-agora.sh` (or `docker compose up -d --build`).
>
> Repo: https://github.com/LC-crypto-max/Agora (MIT)
>
> I'd love feedback on the cache invalidation strategy, search ranking trade-offs (PG `tsvector`/`pg_trgm` + Go BM25F vs external search), and anything that feels rough when self-hosting.

---

## 三、Reddit 首发帖（`r/selfhosted` & `r/golang`）

**Title (`r/selfhosted`):**
`I built Agora: a 15MB Go self-hosted forum & blog with built-in [[wikilinks]] knowledge graph, debate mode, optional 128MB Redis cache, and 1-click Obsidian vault export`

**Body Highlights:**
- Emphasize homelab friendliness: **~40 MB idle RAM**, single `docker-compose.yml` with `postgres:18` + `redis:7-alpine (128MB cap)` + `agora`.
- Attach `docs/promo/agora-promo.mp4` or the 6 crisp screenshots directly as a Reddit gallery post (gallery posts get 3–4x higher engagement on `r/selfhosted`!).
- Highlight **Obsidian Vault Export (`/api/v1/export/vault.zip`)** — `r/selfhosted` LOVES data sovereignty and Obsidian integration.

---

## 四、阮一峰《科技爱好者周刊》投稿模板

> 投稿方式：在 `ruanyf/weekly` 仓库提交 Issue，保持简洁、客观、配 1–2 张最亮眼截图（推荐 `01-home-light.png` 和 `03-knowledge-graph.png`）。

```markdown
1. **Agora**：一个使用 Go + PostgreSQL 开发的轻量自托管开源社区与专栏博客引擎（MIT 协议）。

   打包后仅为约 15MB 的单二进制文件，内置贴吧风格的楼中楼互动、专栏博客、正反辩论台、段落级边注与 `[[双链]]` 交互式知识图谱，支持一键将全站帖子导出为 Obsidian 知识库压缩包（`.zip`），并可通过可选 128MB Redis 缓存支撑高并发访问，同时提供 Docker 一键部署、移动端 PWA 与 Windows 原生桌面端。

   仓库地址：https://github.com/LC-crypto-max/Agora
```

---

## 五、B 站 / 抖音 / YouTube Shorts 宣传视频配音稿（配套 `docs/promo/agora-promo.mp4`）

`docs/promo/agora-promo.mp4` 全长约 **36 秒（1920×1080 / 30fps）**，你可以直接导入剪映 / Premiere，加上轻快科技感 BGM 与以下口播配音即可成片：

| 时间段 | 画面内容 | 推荐口播文案（语速自然） |
| --- | --- | --- |
| **00:00–00:04** | 开场主视觉卡片 | 「如果把贴吧的楼中楼、技术博客和 Obsidian 双链图谱，塞进一个 15 兆的 Go 程序里，会是什么体验？」 |
| **00:04–00:09** | 首页编辑风 Bento + Redis 性能 | 「这就是开源社区引擎 **Agora**。单二进制极轻部署，配上 128 兆 Redis 缓存，首页响应只要 4.8 毫秒，一台小服务器也能稳扛上万并发。」 |
| **00:09–00:13** | 右侧悬浮速览窗 | 「看帖不用反复跳转，点一下悬浮速览，右侧直接滑出正文和热评，底部还自带实时广场和轻弹幕。」 |
| **00:13–00:18** | 知识图谱 + Obsidian 导出 | 「用双括号就能把帖子连成交互式知识图谱，最爽的是——点一下就能把全站打包成 Obsidian 知识库带走，彻底告别数据锁定。」 |
| **00:18–00:23** | 正反辩论台 + 段落边注 | 「除了讨论和专栏，它还内置了正反辩论台和段落级边注，能像贴吧一样盖楼、只看楼主，也能针对任意一句话精细讨论。」 |
| **00:23–00:27** | 直觉化站内搜索 | 「不用折腾吃内存的 ES，自带中英文混合检索，输入关键词就能秒找正文和回复。」 |
| **00:27–00:32** | 深色模式 + 更多菜单 + 多端 | 「深浅主题一键切换，支持 GitHub、QQ、微信扫码登录，还附带移动端和 7 兆的 Windows 原生桌面端。」 |
| **00:32–00:37** | 结尾一键试玩命令 & GitHub CTA | 「项目 MIT 开源，一行命令 30 秒就能在本机跑起来，链接在简介里，欢迎点个 Star 试试看！」 |

---

## 六、首发节奏检查清单（Launch Day Checklist）

1. **推送前最后检查**：
   - 确认本地 `git log` 干净，不含真实密码或 `.env` 秘钥；
   - 在 GitHub 仓库右侧设置 **About 简介** 与 **Topics**：`golang`, `postgresql`, `redis`, `forum`, `blog`, `self-hosted`, `knowledge-graph`, `obsidian`, `markdown`, `docker`；
   - 将 `docs/media/01-home-light.png` 设为 GitHub 仓库 **Social Preview** 分享封面图（在 Repo Settings → General → Social preview 上传）。
2. **打首个正式版本 Tag**：
   - `git tag -a v1.0.0 -m "Agora v1.0.0: 轻量单二进制 Go 开源知识社区"`，推送 Tag 触发 Release 自动构建 Linux/Windows 附件。
3. **最佳发布窗口（集中火力冲 GitHub Trending）**：
   - **周二或周三** 上午 10:00（北京时间）：先发 **V2EX `/go/share`** + **掘金 / 少数派** + 提交 **阮一峰周刊 Issue** + 发 **B 站 36 秒宣传片**；
   - 同日晚上 21:00（美东早 8:00–9:00）：发 **Hacker News `Show HN`** + **Reddit `r/selfhosted`**，形成 24 小时持续 Star 曲线。
4. **首 48 小时运营要点**：
   - 保持在线回复评论区里的每一个架构提问和部署报错；
   - 遇到小 Bug 当天发 `v1.0.1` 热修，这是赢得开发者信任和持续传播的最强信号。
