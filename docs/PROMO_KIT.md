# Agora 社区分享与发布参考稿

这份文档整理了发往 V2EX、Hacker News、Reddit、技术周刊和短视频平台的文字底稿。整体写作基调保持克制、诚实：**少讲口号，多讲清楚为什么要这样设计、做了哪些取舍**。

配套素材：
- 1080p 演示视频：`docs/promo/agora-promo.mp4`
- README 预览动图：`docs/media/agora-preview.gif`
- 6 张实机截图：`docs/media/01-home-light.png` ~ `06-dark-mode-more.png`

---

## 一、V2EX 分享帖（推荐节点：`/go/share` 或 `/go/programmer`）

**标题建议（任选其一）：**
1. `做了一个 15MB 单二进制的 Go 开源论坛 Agora：说说我在界面减法、免 ES 搜索和 Redis 削峰上的取舍`
2. `开源自荐 Agora：用 Go + PostgreSQL + 128MB Redis 做的轻量社区，支持楼中楼、双链图谱与一键导出 Obsidian`

**正文：**

> 自己搭社区的时候一直觉得挺难两全：传统 PHP 论坛的交互和实时性偏旧，Discourse 体验好但内存和运维都偏重；而且很多高质量讨论发在瀑布流里，过几天就被冲沉底了。
>
> 于是用 Go 标准库 + PostgreSQL 做了 **Agora**（编译后单二进制 ~15MB），顺便聊聊开发过程中几个自己花了不少心思琢磨的取舍：
>
> 1. **界面反复做减法**：最初把搜索算法拆解和各种次要入口都堆在首页，看着很花哨但不够耐看。后面把顶栏收成单行，搜索页改成通俗的「综合推荐 / 精准匹配 / 最新发布」，把技术细节挪到单独文档里，把视觉留白还给正文阅读。
> 2. **搜索优化但先不上 ES**：十万贴以内的社区，单起一个 ES 动辄吃掉几 GB 内存，还要处理主库同步。所以我做了两阶段方案：PostgreSQL `tsvector` + `pg_trgm` 做召回，Go 内存做中英文混合分词与多字段 BM25F 精排，零额外搜索依赖、发帖即搜，后续真有体量也能通过 `Ranker` 接口平滑切换。
> 3. **为什么只加一层可选 Redis（做缓存 + 异步削峰填谷）**：Go 本身扛连接问题不大，真正先吃紧的是数据库热点读，以及热门帖每次访问都 `UPDATE view_count` 带来的行锁竞争。加了一层可选 128MB Redis：读请求用 `singleflight` 防击穿，浏览量先写 Redis Hash 缓冲、后台定时用单条 `UNNEST` SQL 批量落库；不配 Redis 或 Redis 异常时自动降级回 PG，不强绑、不堆 Kafka/微服务。
> 4. **讨论与沉淀结合**：除了贴吧风格的楼中楼、只看楼主、划词引用和悬浮速览，还加了专栏长文、正反辩论台、段落边注、`[[双链]]` 知识图谱，以及**单帖 Markdown 导出和 Obsidian 仓库导出（每次最多 20 篇）**，内容永远不锁定在平台里。
>
> 本地 30 秒可以试玩（内置 PG + 128MB Redis + 示例数据）：
> ```bash
> git clone https://github.com/LC-crypto-max/Agora.git
> cd Agora && bash scripts/try-agora.sh
> ```
>
> 仓库地址：`https://github.com/LC-crypto-max/Agora`（MIT 协议）
>
> 欢迎各位提建议，尤其是缓存失效策略、搜索排序效果，或者你觉得哪里还可以更简洁。

---

## 二、Hacker News `Show HN`

**Title:**
`Show HN: Agora – A 15MB single-binary Go forum with wikilinks, debates, and Obsidian export`

**First Comment:**

> Hi HN,
>
> I've been working on Agora, a self-hosted community and blogging engine built with Go stdlib, PostgreSQL, and an optional 128 MB Redis layer.
>
> The goal was to build something with the low resource footprint of single-binary Go tools while still supporting thoughtful, structured discussions that don't disappear into a chronological feed.
>
> A few engineering trade-offs I'd love feedback on:
> - **Search without ES**: PostgreSQL `tsvector` + `pg_trgm` candidate recall followed by an in-process Go multi-field BM25F ranker. For communities under ~100k posts, this avoids multi-GB JVM overhead and sync drift while keeping sub-30ms response times.
> - **Optional Redis for peak shaving**: Go handles concurrency fine, but hot-row `UPDATE posts SET view_count = view_count + 1` hurts PostgreSQL under traffic spikes. When `REDIS_URL` is configured, a fail-open `CachedStore` decorator adds `singleflight` read-through caching, O(1) epoch-versioned feed invalidation, atomic Lua rate limiting, and write-behind view buffering flushed via batched `UNNEST` SQL every 10s.
> - **Data sovereignty**: Threads support `[[#ID]]` wikilinks rendered on `/graph`, and you can export a single post as Markdown or up to 20 posts as an Obsidian vault via `/api/v1/export/vault.zip`.
> - **Strict security baseline**: Zero `'unsafe-inline'` CSP enforced in CI, same-origin reverse-proxy guard, and progressive enhancement over server-rendered HTML + SSE.
>
> Quick local try: `bash scripts/try-agora.sh` (or `docker compose up -d --build`).
>
> Repo: https://github.com/LC-crypto-max/Agora (MIT)

---

## 三、Reddit（`r/selfhosted` & `r/golang`）

**Title (`r/selfhosted`):**
`Agora: a ~15MB Go self-hosted forum & blog with built-in [[wikilinks]] graph, debate threads, optional 128MB Redis peak-shaving cache, and 1-click Obsidian export`

发布建议：优先发图集帖（附 `01-home-light.png`、`03-knowledge-graph.png`、`04-debate-arena.png`、`06-dark-mode-more.png`）或直接上传 `docs/promo/agora-promo.mp4`，正文重点强调低内存占用、不锁死数据（Obsidian 导出）与 `docker-compose.yml` 开箱即用。

---

## 四、阮一峰《科技爱好者周刊》投稿模板

```markdown
1. **Agora**：一个基于 Go + PostgreSQL 的轻量开源社区与专栏引擎（MIT 协议）。

   单二进制约 15MB，空载内存几十 MB，内置楼中楼讨论、Markdown 专栏、正反辩论台、段落边注与 `[[双链]]` 知识图谱，支持一键将最多 20 篇帖子导出为 Obsidian 知识库压缩包（`.zip`）。搜索采用 PG 召回 + Go 内存精排省去 ES 开销，并支持按需接入 128MB Redis 实现热点缓存与浏览量异步批量落库。

   仓库地址：https://github.com/LC-crypto-max/Agora
```

---

## 五、36 秒演示视频配音参考（对应 `docs/promo/agora-promo.mp4`）

| 时间段 | 画面 | 口播参考（平实自然、不喊口号） |
| --- | --- | --- |
| **00:00–00:04** | 开场主视觉 | 「如果想在一台轻量 Linux 服务器上搭一个既好聊、又能把好内容沉淀下来的社区，这是我做的开源方案 Agora。」 |
| **00:04–00:09** | 首页与 Redis 性能 | 「后端用 Go 编译成 15 兆单二进制，配一层可选的 128 兆 Redis 做热点缓存和浏览量异步批量落库，本机实测首页响应不到 5 毫秒。」 |
| **00:09–00:13** | 悬浮速览窗 | 「界面上我做了不少减法，列表页点一下速览可以直接在右侧预览正文和热评，不用反复跳页。」 |
| **00:13–00:18** | 知识图谱与导出 | 「帖子里用双括号就能互相引用并生成知识图谱，最实用的是可以一键打包成 Obsidian 仓库带走，不把内容锁在平台里。」 |
| **00:18–00:23** | 正反辩论台与楼中楼 | 「除了常规讨论和长文专栏，还内置了正反辩论台、段落级边注和经典楼中楼、只看楼主。」 |
| **00:23–00:27** | 站内搜索 | 「搜索没有上吃内存的 ES，用 PostgreSQL 召回加 Go 多字段精排，发完帖就能直接搜正文和回复。」 |
| **00:27–00:32** | 深色模式与多端 | 「支持深浅主题切换、GitHub / QQ / 微信登录，也配套了移动端和 7 兆的 Windows 原生桌面端。」 |
| **00:32–00:37** | 结尾一键试玩 | 「项目 MIT 开源，一行试玩脚本 30 秒就能在本地跑起来，代码和设计笔记都在仓库里，欢迎交流拍砖。」 |

---

## 六、发布前检查清单

1. 推送前核对 `git log`，确认没有误提交 `.env` 或临时测试文件；
2. GitHub 仓库右侧配置简洁简介与 Topics：`golang`, `postgresql`, `redis`, `forum`, `blog`, `self-hosted`, `knowledge-graph`, `obsidian`, `docker`；
3. 上传 `docs/media/01-home-light.png` 作为 GitHub 仓库 Social Preview 封面；
4. 打 `v1.0.0` Tag 触发 Release 构建；
5. 建议选周二或周三上午发布中文社区，晚间发布 Show HN / Reddit，并在首 48 小时及时回复技术讨论与修复反馈。
