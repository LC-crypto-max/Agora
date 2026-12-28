# 参与 Agora 贡献指南（Contributing Guide）

欢迎参与 **Agora** 开源论坛的开发。你可以从修复问题、改进发帖和阅读体验、优化站内搜索或编写社区管理插件入手。

## 1. 开发环境准备

- Go 1.26 或更高版本（参见 `go.mod`）
- PostgreSQL 16 或更高版本（推荐启用 `pg_trgm` 扩展）

### Windows 本地快速初始化（无需 Docker）

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\local-pg.ps1 -Action init
powershell -ExecutionPolicy Bypass -File .\scripts\local-pg.ps1 -Action start
go run . -seed
```

### 运行完整测试

PostgreSQL 集成测试会为每个用例创建独立临时 Schema 并在结束后自动销毁，不会污染业务库：

```bash
# 先创建一个独立空库用于测试（如 agora_test）
export TEST_DATABASE_URL="postgres://agora:<password>@127.0.0.1:5432/agora_test?sslmode=disable"
go vet ./...
go test -race -v -count=1 ./...
```

### 哪些测试文件需要提交

- 正式测试和对应代码一起提交，例如 `internal/web/export_test.go`。GitHub Actions 会运行这些测试。
- 只在本机使用的临时测试放在对应包内，命名为 `local_test.go` 或 `*_local_test.go`，例如 `internal/web/export_local_test.go`。本地 `go test` 仍会运行它们，Git 默认忽略。准备提交时改成普通的 `*_test.go` 文件名。
- 覆盖率报告放在 `coverage/`，其他测试输出放在 `test-results/`。这些目录和常见的 `coverage.out`、`coverage.html`、`*.test`、`*.pprof` 都已加入忽略规则。

## 2. 扩展站内搜索与论坛插件

### A. 新增搜索排序算法（`internal/search`）
实现 `search.Ranker` 接口并在 `search.NewEngine` 中注册，即可自动出现在 `/search` 页面下拉框与 `GET /api/v1/search?algo=<id>` 接口中，直接与 `bm25f`、`bm25_pure`、`recent` 做效果与评分拆解对比：

```go
type Ranker interface {
    Info() AlgorithmInfo
    Rank(query string, terms []string, docs []model.SearchDocument, stats model.CorpusStats, now time.Time) []model.SearchResult
}
```

### B. 新增论坛插件（`internal/plugin`）
实现 `plugin.Plugin` 接口并注册到 `plugin.Registry`，可无侵入地订阅事件（注册、登录、发帖、评论、点赞、治理与匿名搜索事件）或挂载 HTTP 中间件：

```go
type Plugin interface {
    Name() string
    Description() string
    HasMiddleware() bool
    OnEvent(ctx context.Context, evt Event)
    Middleware(next http.Handler) http.Handler
}
```

## 3. 代码与安全规范

提交 Pull Request 前请确认以下底线：
1. **格式化与静态检查**：执行 `gofmt -s -w .` 与 `go vet ./...`。
2. **严格 CSP 零内联**：HTML 模板禁止写入内联 `style="..."`、`onclick=`、`onsubmit=` 或 `<script>` 标签（`TestTemplatesHaveNoInlineStylesOrHandlers` 会自动拦截）。
3. **幂等版本化迁移**：任何数据库结构变更必须新增编号文件 `internal/store/sql/00N_xxx.sql`，不可篡改已发布的旧迁移文件。
4. **隐私与安全边界**：不要在响应体或日志中泄露数据库报错、密码、Session Cookie 或用户原始搜索词。
5. **提交信息风格**：推荐使用语义化前缀 + 清晰中文说明，例如：
   - `feat(search): 新增 RRF 融合排序算法`
   - `fix(auth): 修复封禁用户在并发请求下的会话拦截`
   - `docs: 补充 Linux 备份恢复说明`

## 4. 提交流程

1. Fork 本仓库并从 `main` 切出特性分支（如 `feat/my-plugin` 或 `fix/my-bug`）。
2. 完成改动并补充对应的单元测试或 PostgreSQL 集成测试。
3. 确保本地测试与 GitHub Actions CI 全部通过，填写 PR 模板并提交 Pull Request。
