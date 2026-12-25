<div align="center">

# Agora

Agora 是用 Go 写的自托管论坛。帖子和回复保存在 PostgreSQL 里，Redis 可选。

[简体中文](README.md) · [English](README_EN.md) · [下载](https://github.com/LC-crypto-max/Agora/releases/latest) · [更新日志](CHANGELOG.md)

[![CI](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml/badge.svg)](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/LC-crypto-max/Agora)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/LC-crypto-max/Agora?include_prereleases)](https://github.com/LC-crypto-max/Agora/releases)

<img src="docs/media/agora-preview.gif" alt="Agora 论坛演示" width="880" />

[观看 1080p 演示视频（33 秒）](docs/promo/agora-promo.mp4)

</div>

## 在本地试用

先安装 Git 和带 Compose v2 的 Docker。在新目录里克隆仓库，避免复用已有的 `.env` 和数据库。

```sh
git clone https://github.com/LC-crypto-max/Agora.git
cd Agora
```

**Linux、macOS 或 WSL2**

```bash
bash scripts/try-agora.sh
```

**Windows PowerShell**

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\try-agora.ps1
```

脚本会启动 Agora、PostgreSQL 和 Redis，空库会写入示例数据。打开 [本地首页](http://127.0.0.1:8080/)，用 `linus_gopher` / `Member1234!` 登录。要试用置顶、锁帖和账号管理，用 `admin` / `Admin1234!` 登录。

演示账号的密码是公开的，请在可信的本地网络中试用。运行 `docker compose down` 可停止服务并保留数据。

## 试试这几个操作

- **读帖和回复**　从列表打开速览窗，查看正文和热门回复。进入帖子后，可以选中文字引用、给某一段写批注，或只看楼主的回复。
- **写专栏**　用 Markdown 写文章，把同一主题的文章编成连载。论坛也支持悬赏问答和正反辩论。
- **关联两篇帖子**　在正文里写 `[[#123]]`，把 123 换成已有帖子的编号。发布后打开[知识图谱](http://127.0.0.1:8080/graph)，就能看到两篇帖子之间的连线。
- **搜索和导出**　站内搜索会查找标题、标签、正文和回复。单帖可下载为 Markdown。图谱页的 Obsidian 压缩包最多收录 20 篇帖子，置顶帖优先，其余按发布时间倒序排列。全站备份请使用 PostgreSQL 备份工具。

<details>
<summary>查看界面截图</summary>

| 首页 | 速览窗 |
| --- | --- |
| ![首页和版块](docs/media/01-home-light.png) | ![帖子速览](docs/media/02-peek-drawer.png) |
| **知识图谱** | **正反辩论** |
| ![帖子引用关系](docs/media/03-knowledge-graph.png) | ![辩论和回复](docs/media/04-debate-arena.png) |
| **站内搜索** | **深色模式** |
| ![搜索结果](docs/media/05-search-clean.png) | ![深色模式和更多菜单](docs/media/06-dark-mode-more.png) |

</details>

## 部署和客户端

[下载页](https://github.com/LC-crypto-max/Agora/releases/latest)提供 Linux x64 / ARM64、macOS Apple Silicon 和 Windows x64 服务端。Windows 有两个压缩包，按用途选择。

| 用途 | 文件 |
| --- | --- |
| 在本机搭建论坛，连接 PostgreSQL | `agora-windows-amd64.zip` |
| 连接已有论坛，需要 WebView2 | `agora-desktop-windows-amd64.zip` |

- 公网部署请按 [Linux 部署手册](deploy/DEPLOY.md) 配置域名、HTTPS、管理员和备份。生产环境请勿使用 `-seed`。
- 手机浏览器可将站点添加到主屏幕。另有 [Capacitor 打包指南](clients/mobile-capacitor/README.md) 和 [Windows 桌面客户端说明](clients/windows-desktop/README.md)。
- GitHub、QQ 和微信登录按需启用。配置项见 [Docker 环境变量示例](deploy/docker.env.example)，用户可在 `/account` 绑定或解绑账号。

## 从源码运行

准备 Go 1.26 或更高版本，以及一个独立的 PostgreSQL 测试库。以下命令会写入演示数据。

```bash
export DATABASE_URL="postgres://agora:<password>@127.0.0.1:5432/agora?sslmode=disable"
go run . -seed
```

Windows 上已安装 PostgreSQL 的开发者也可以用项目脚本初始化独立实例。初始化会写入仓库根目录的 `.env`，请先备份已有配置。

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\local-pg.ps1 -Action init
powershell -ExecutionPolicy Bypass -File .\scripts\local-pg.ps1 -Action start
go run . -seed
```

搜索由 PostgreSQL 召回候选帖子，Go 负责排序。设置 `REDIS_URL` 后可启用热点缓存、浏览量批量写回和分布式限流。实现细节见[技术附录](docs/TECHNICAL_APPENDIX.md)。

```sh
go vet ./...
go test -count=1 ./...
```

PostgreSQL 集成测试需要单独设置 `TEST_DATABASE_URL`，详见[贡献指南](CONTRIBUTING.md)。

[MIT 许可证](LICENSE) · [安全问题反馈](SECURITY.md) · [行为准则](CODE_OF_CONDUCT.md)
