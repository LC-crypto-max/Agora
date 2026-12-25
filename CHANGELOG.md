# 更新日志（Changelog）

本项目遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/) 与 [语义化版本](https://semver.org/lang/zh-CN/)。

## [Unreleased]

### 新增
- 补齐成熟开源仓库规范：GitHub Actions CI（PostgreSQL 服务容器 + `-race` 测试）、标签自动发布 Workflow、Dependabot、Issue/PR 模板、`CONTRIBUTING.md`、`SECURITY.md`、`CODE_OF_CONDUCT.md`、`.editorconfig`、`.gitattributes` 与 `Makefile`。

## [0.1.0] - 2026-12-25

### 新增
- **核心论坛与讨论发现**：版块、标签与「暂无回复」组合筛选、排序与分页、最新回复楼层直达、基于 `FOR NO KEY UPDATE` 行锁的并发评论计数刷新、事务级点赞防重与移动端适配。
- **账号管理与社区治理**：用户名/邮箱登录、恒定耗时防枚举 `bcrypt` 校验、持久化 HttpOnly/Secure Session 与后台定时过期清理、改密原子撤销旧会话、管理员置顶/锁帖/停用账号与持久化治理日志（`moderation_logs`）。
- **中英文混合搜索试验场**：PostgreSQL `tsvector` + `pg_trgm`（可自动降级 `ILIKE`）召回 + Go 可插拔排序器（`bm25f` / `bm25_pure` / `recent`），提供 HTML 安全 `<mark>` 高亮与评分拆解。
- **公网生产加固与部署套件**：版本化迁移（`schema_migrations` + 咨询锁）、`forum_installation` 环境锁、`-init-admin` 管道引导、零 `'unsafe-inline'` 严格 CSP、一次性 `HttpOnly` Flash Cookie、滑动窗口限流、`log/slog` 结构化日志、Panic 恢复，以及 Caddy / systemd / PostgreSQL 备份恢复脚本与手册。
