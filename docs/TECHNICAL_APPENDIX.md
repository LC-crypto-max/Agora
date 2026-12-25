# Agora 技术原理附录（开发者参考）

本文档面向参与二次开发、架构评估或算法调优的工程师，说明 Agora 在站内搜索、推荐排序、实时通信、安全基线与多账号 OAuth2 方面的底层实现原理。面向终端用户的界面已采用通俗文案，所有底层算法细节统一沉淀在此。

---

## 1. 站内搜索与多字段精排（`internal/search`）

Agora 的搜索采用 **「PostgreSQL 候选召回 + Go 可插拔精排器」** 两阶段架构，无需额外引入 Elasticsearch 即可支持中英文混合检索。

### 1.1 召回层（PostgreSQL）

- 使用 PostgreSQL 原生 `tsvector` GIN 索引覆盖帖子标题、正文、标签、版块及楼层回复内容。
- 自动检测数据库是否已安装 `pg_trgm` 扩展；可用时结合三元组相似度召回模糊拼写与中文子串，无扩展权限时自动降级为 `ILIKE` 保证可用性。
- 每次查询最多召回 250 条候选文档交由 Go 精排层实时打分。

### 1.2 中英文混合分词（`internal/search/tokenizer.go`）

- 英文 / 数字 / 下划线标识符（如 `postgresql`、`pg_trgm`）按词元归一化为小写；
- 中文连续汉字切分为二元 Bigram（例如「全文搜索」→ `全文`、`文搜`、`搜索`），在无外部词典依赖的前提下兼顾召回率与零部署成本。

### 1.3 可插拔精排器（`search.Ranker`）

所有排序模式对应接口参数 `algo`：

| `algo` 参数 | 前端名称 | 底层打分逻辑 |
| --- | --- | --- |
| `bm25f`（默认） | 综合推荐（默认） | 多字段 BM25F（`k1=1.2`，权重：标题 `3.2x`、标签/版块 `2.4x`、正文 `1.0x`、评论 `0.65x`）+ 精确短语加分（标题 `+2.2` / 正文 `+0.9` / 评论 `+0.45`）+ 互动热度对数加分 `0.45 * ln(1 + likes*2 + comments)` + 14 天半衰期时效衰减 `0.85 * 2^(-ageHours/336)` |
| `bm25_pure` | 精准匹配 | 仅保留多字段 BM25F 与精确短语加分，不叠加互动热度与时效衰减，适合纯文本相关性评估与 A/B 对比 |
| `recent` | 最新发布 / 活跃 | 对命中候选按 `last_activity_at` 倒序排列 |

### 1.4 开发者调试接口

调用 `GET /api/v1/search?q=<关键词>&algo=bm25f&category=<版块slug>&limit=20` 可直接获取 JSON 格式结果，包括分词数组 `tokens`、语料总数 `total_corpus`、`pg_trgm_enabled` 状态以及每条结果的逐项评分拆解 `breakdown`（`bm25_score`、`title_score`、`tags_score`、`body_score`、`comment_score`、`phrase_boost`、`engagement_boost`、`freshness_boost`、`final_score`、`matched_terms`）。

---

## 2. 社区排序与个性化推荐算法（`internal/ranking`）

首页流支持多种排序视角，核心算法均实现在 `internal/ranking`：

- **热门讨论（`hot`）**：采用 Hacker News Gravity 时间衰减模型，结合点赞、评论权重与发帖时长计算实时热度，避免旧高赞帖长期霸榜。
- **高质量置信分（Wilson Score）**：对楼层排序与好评占比使用威尔逊置信区间下界，防止极少数投票造成排序抖动。
- **智能推荐（`recommend`）**：在热度基分上叠加用户兴趣特征（已关注作者加权 + 历史点赞/互动标签偏好匹配 + 精品内容加成），实现无需独立推荐服务的轻量个性化信息流。

---

## 3. 实时推送、在线状态与弹幕机制（`internal/realtime`）

- **跨实例事件广播**：基于 PostgreSQL `LISTEN/NOTIFY`（单机无额外中间件依赖）配合 Go 内存 SSE Hub（`internal/realtime/hub.go`），向订阅 `/events` 的浏览器实时推送新回复提醒、站内通知未读数、实时广场聊天消息与弹幕事件。
- **同屏在线统计**：前端按主题/全局频道建立 SSE 连接并自动维护心跳与在线人数计数。
- **零内联样式弹幕**：为满足严格 CSP 策略，所有弹幕轨道高度与颜色均通过预定义 CSS 类（`.danmaku-lane-1..5`、`.danmaku-tone-*`）驱动，不使用任何内联 `style` 属性。

---

## 4. 安全基线与多账号 OAuth2 架构

### 4.1 严格 CSP 与传输安全（`internal/web/public.go`）

- 全站强制启用零 `'unsafe-inline'` 的 Content-Security-Policy：
  `default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' https: data:; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'`。
- 单元测试 `TestTemplatesHaveNoInlineStylesOrHandlers` 在 CI 中持续守卫，禁止模板出现 `style=`、`onclick=`、`onsubmit=` 或内联 `<script>`。
- 生产环境启用严格单机同域反代校验（仅信任回环地址 Caddy 覆写的单值 `X-Forwarded-For` / `X-Forwarded-Proto=https`、`Host` 与 POST `Origin` 强校验）、`HttpOnly` + `SameSite=Lax` + `Secure` 数据库持久化会话、`bcrypt` 密码哈希与恒定耗时防账号枚举校验。
- 静态资源通过启动期对嵌入文件计算 SHA-256 生成 `?v=<hash>` 版本指纹，并配合 `/sw.js` Network-First 策略避免旧缓存污染。

### 4.2 多账号 OAuth2 登录与绑定（`internal/oauth` + `006_oauth_identities.sql`）

- 支持 **GitHub OAuth App**、**QQ 互联（OpenID + UserInfo）**、**微信开放平台网站扫码登录（`snsapi_login`）**。
- 通过加密随机数生成 10 分钟有效的 `HttpOnly` `state` Cookie 防御 CSRF，并在回调后立即失效。
- 身份表 `user_oauth_identities` 使用 `(provider, provider_user_id)` 唯一约束，支持同一社区账号在 `/account` 绑定/解绑多个第三方身份；若为首次登录且未关闭注册，自动创建标准社区账号（保留用户名唯一性与自动去重）。

---

## 5. 轻量可选 Redis 缓存加速架构（`internal/cache` + `CachedStore`）

Agora 保持**零依赖默认运行**（未配置 `REDIS_URL` 时纯 Go + PostgreSQL 即可启动）；当配置 `REDIS_URL`（如 `docker-compose.yml` 内置的 128MB `redis:7-alpine`）后，自动启用三项高并发加速机制，使单机可稳定支撑上万级并发读取：

1. **热点只读缓存 + `singleflight` 防击穿（`internal/store/cached_store.go`）**：
   - 采用装饰器模式包装 `store.Store`，对版块列表、社区概况、等级榜、热门标签、知识图谱、公开首页列表（按版本号 `agora:e:posts` O(1) 级联失效，无需 `KEYS` 扫描）、匿名帖子详情与评论列表进行 Cache-Aside 缓存；
   - 配合 `golang.org/x/sync/singleflight` 将热点 Key 失效瞬间的并发回源合并为 1 次数据库查询。
2. **浏览量写回缓冲（Write-Behind View Buffering）**：
   - 避免热门帖子高并发浏览时对 PostgreSQL 单行 `UPDATE posts SET view_count = view_count + 1` 造成行锁竞争；
   - 启用 Redis 后先通过 `HINCRBY` 累加到 `agora:v:pending`，后台协程每 10 秒通过原子 Lua 脚本（`HGETALL` + `DEL`）取出增量，用单条 `UNNEST` SQL 批量落库；进程优雅退出时自动触发最后一次落库。
3. **原子分布式限流与 Fail-Open 降级**：
   - `write-rate-limiter` 插件自动切换为 Redis Lua 原子计数限流；
   - Redis 读/写超时设为 `250ms`，一旦网络抖动或 Redis 重启，缓存与限流均自动 Fail-Open 降级回 PostgreSQL 与本地滑动窗口，保障主业务 0 中断。

---

## 6. 可扩展核心接口

| 扩展点 | 源码位置 | 典型扩展方向 |
| --- | --- | --- |
| `store.Store` | `internal/store/store.go` | Redis 缓存层、读写分离、自定义存储适配 |
| `search.Ranker` | `internal/search/engine.go` | 自定义 BM25 参数、同义词扩展、`pgvector` 语义检索 + RRF 融合排序 |
| `plugin.Plugin` | `internal/plugin/plugin.go` | 细粒度限流、内容审核钩子、Webhook 通知、可观测性上报 |
| `oauth.Provider` | `internal/oauth/oauth.go` | 接入企业微信、飞书、OIDC / Keycloak / Authing 等更多身份源 |
