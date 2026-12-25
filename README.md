# Agora

[![CI](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml/badge.svg)](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/LC-crypto-max/Agora)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/LC-crypto-max/Agora?include_prereleases)](https://github.com/LC-crypto-max/Agora/releases)

**Agora** 是一个基于 Go 标准库 `net/http`、`html/template`（`embed.FS` 单二进制）与 PostgreSQL（`pgx/v5`）构建的开源论坛与算法试验场。它既可以直接以单机 Linux（Caddy HTTPS + systemd）形态公网部署，也提供清晰的存储、搜索引擎与插件接口边界，方便开发者协作实验。

---

## 核心特性

- **账号管理与认证安全**
  - 支持用户名或邮箱登录、`bcrypt` 密码哈希与恒定耗时防账号枚举校验；
  - `HttpOnly` + `SameSite=Lax`（公网/HTTPS 自动启用 `Secure`）数据库持久化 Session，后台每小时自动清理过期会话；
  - 账号管理页（`/account`）：修改昵称与简介、改密同一事务原子撤销旧会话、一键下线全部设备、公开个人主页（`/u/{username}`）；
  - 生产环境关闭网页自举管理员，首位管理员通过 `-init-admin` + `-admin-email` 管道命令初始化；管理员可调整角色、停用/恢复账号（立即撤销会话并阻断登录）及查看持久化治理日志。
- **讨论发现与社区治理**
  - 版块、标签与「暂无回复」（`unanswered=1`）可组合筛选，切换排序与翻页保留条件；缺失版块返回 `404`；版块内发帖自动选中当前版块；
  - 回复数直达最新一楼；删除回复基于 `FOR NO KEY UPDATE` 行锁原子校准回复数与活跃时间；
  - 主题发帖、编辑/删除、管理员置顶/取消置顶、锁定/解锁回复、事务级点赞防重与楼层回复，完整适配桌面端与移动端。
- **混合搜索算法试验场（`/search` 与 `GET /api/v1/search`）**
  - **PostgreSQL 召回层**：`tsvector` GIN 索引 + `pg_trgm`（自动检测并启用；无扩展权限时平滑降级为 `ILIKE`）覆盖标题、正文、标签、版块与评论；
  - **Go 可插拔精排层（`internal/search`）**：中英文混合分词（英文词元 + 中文二元 bigram），支持在线对比 `bm25f`（多字段 BM25 + 短语加分 + 热度与时间衰减）、`bm25_pure`（纯相关性）与 `recent`（最新活跃优先）；
  - **结果可视化**：HTML 安全 `<mark>` 高亮摘要、无内联样式 `<progress>` 评分条与可展开的逐项评分拆解（Score Breakdown）。
- **公网生产安全边界与可观测性**
  - 严格单机同域反代校验（仅信任回环地址 Caddy 覆盖的单值 `X-Forwarded-For` / `X-Forwarded-Proto=https`、`Host` 与 POST `Origin` 强校验）；
  - 零 `'unsafe-inline'` 严格 CSP、HSTS、一次性 `HttpOnly` Flash Cookie、请求体与查询长度上限、写接口与搜索滑动窗口限流；
  - `/playground` 与 `/api/v1/plugins` 在生产模式仅限管理员访问，`/healthz` 生产模式仅返回 `{"status":"ok"}`，搜索审计事件不记录原始搜索词与身份；
  - `log/slog` 结构化日志（生产默认 JSON，含 `X-Request-Id` 与 Panic 恢复中间件）、版本化数据库迁移（`schema_migrations` + PostgreSQL 咨询锁）与 `forum_installation` 环境隔离锁。

---

## 本地快速启动（无需 Docker）

前置要求：Go 1.24+（参见 `go.mod`）与本地 PostgreSQL（推荐 PostgreSQL 16+）。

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

## 试验场扩展点

Agora 将核心能力抽象为稳定接口，方便多人协作做算法与工程实验（详见 [CONTRIBUTING.md](CONTRIBUTING.md)）：

| 扩展点 | 位置 | 典型实验方向 |
| --- | --- | --- |
| `store.Store` | `internal/store/store.go` | Redis 缓存层、读写分离、分库分表 |
| `search.Ranker` | `internal/search/engine.go` | 自定义 BM25 参数、同义词扩展、`pgvector` + RRF 融合排序 |
| `plugin.Plugin` | `internal/plugin/plugin.go` | 限流策略、敏感词过滤、Webhook 通知、审计与可观测扩展 |

---

## 公网生产部署（单台 Linux + Caddy + PostgreSQL）

完整的防火墙基线、建库与 `pg_trgm` 启用、`-init-admin` 管道引导、systemd 加固服务、Caddy HTTPS、每日 `pg_dump` 备份、隔离库恢复演练与回滚手册见 [deploy/DEPLOY.md](deploy/DEPLOY.md)。

- [deploy/Caddyfile](deploy/Caddyfile) — 单机 HTTPS 反向代理配置
- [deploy/agora.service](deploy/agora.service) — systemd 安全加固服务单元
- [deploy/agora.env.example](deploy/agora.env.example) — 生产环境变量样例（默认 `AGORA_REGISTRATION=closed`、`AGORA_LOG_FORMAT=json`）
- [deploy/backup-postgres.sh](deploy/backup-postgres.sh) / [deploy/restore-postgres.sh](deploy/restore-postgres.sh) — 带 SHA-256 校验的备份恢复脚本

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
