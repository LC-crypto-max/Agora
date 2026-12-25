## 变更摘要

<!-- 简述本 PR 解决的问题、新增的特性或实验模块 -->

## 关联 Issue

- Closes #

## 测试与验证

<!-- 说明你跑过的命令和实测结果 -->
- [ ] `gofmt -s -w .` 与 `go vet ./...` 通过
- [ ] `go test -race -count=1 ./...`（含 `TEST_DATABASE_URL` PostgreSQL 测试）全部通过
- [ ] 若修改了 HTML 模板：无内联 `style=` / `onclick=` / `onsubmit=`，符合零 `'unsafe-inline'` CSP
- [ ] 若修改了数据库结构：已新增幂等迁移文件 `internal/store/sql/00N_*.sql` 且未篡改历史迁移
- [ ] 未提交 `.env`、凭据、本地数据目录或临时产物
