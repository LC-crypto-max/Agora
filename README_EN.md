<div align="center">

# Agora

Agora is a self-hosted forum written in Go. It stores posts and replies in PostgreSQL. Redis is optional.

[简体中文](README.md) · [English](README_EN.md) · [Download](https://github.com/LC-crypto-max/Agora/releases/latest) · [Changelog](CHANGELOG.md)

[![CI](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml/badge.svg)](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/LC-crypto-max/Agora)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/LC-crypto-max/Agora?include_prereleases)](https://github.com/LC-crypto-max/Agora/releases)

<img src="docs/media/agora-preview.gif" alt="Agora forum preview" width="880" />

[Watch the 33-second demo in 1080p](docs/promo/agora-promo.mp4)

</div>

## Run a local demo

Install Git and Docker with Compose v2. Start with a fresh clone so the demo uses its own configuration and database.

```sh
git clone https://github.com/LC-crypto-max/Agora.git
cd Agora
```

**Linux, macOS or WSL2**

```bash
bash scripts/try-agora.sh
```

**Windows PowerShell**

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\try-agora.ps1
```

The script starts Agora, PostgreSQL and Redis. It adds sample discussions to an empty database. Open [the forum](http://127.0.0.1:8080/) and sign in as `linus_gopher` with `Member1234!`. To try pinning and locking posts, sign in as `admin` with `Admin1234!`.

The demo passwords are public. Run the demo on a trusted local network. Use `docker compose down` to stop the services and keep the data.

## Things to try

- Preview a thread from the post list. Open it to quote a passage, annotate a paragraph or filter replies by the original author.
- Write a Markdown article, group articles into a series, start a debate or offer a bounty for an answer.
- Link to an existing post by typing its ID in double brackets, for example `[[#123]]`. Publish the post and open the [graph](http://127.0.0.1:8080/graph) to see the connection.
- Search titles, tags, posts and replies in English or Chinese. Download a post as Markdown or export an Obsidian vault from the graph page. The vault includes up to 20 posts, pinned first and then newest first. Use PostgreSQL backups to preserve the entire forum.

<details>
<summary>Screenshots</summary>

| Home | Thread preview |
| --- | --- |
| ![Home](docs/media/01-home-light.png) | ![Preview drawer](docs/media/02-peek-drawer.png) |
| **Post graph** | **Debate** |
| ![Post links](docs/media/03-knowledge-graph.png) | ![Debate and replies](docs/media/04-debate-arena.png) |
| **Search** | **Dark mode** |
| ![Results](docs/media/05-search-clean.png) | ![Dark mode and menu](docs/media/06-dark-mode-more.png) |

</details>

## Hosting and clients

[Releases](https://github.com/LC-crypto-max/Agora/releases/latest) include server builds for Linux x64 and ARM64, Apple Silicon Macs and Windows x64. Choose the Windows archive that matches your task.

| Task | Archive |
| --- | --- |
| Host a forum using PostgreSQL | `agora-windows-amd64.zip` |
| Connect to an existing forum using WebView2 | `agora-desktop-windows-amd64.zip` |

- Follow the [Linux deployment guide](deploy/DEPLOY.md) to configure HTTPS, an administrator and backups. Never use `-seed` in production.
- Add the site to your phone's home screen, build a [Capacitor app](clients/mobile-capacitor/README.md) or use the [Windows client](clients/windows-desktop/README.md).
- Set the [OAuth environment variables](deploy/docker.env.example) to enable GitHub, QQ or WeChat login. Members can link and unlink accounts at `/account`.

## Development

Use Go 1.26 or later and a dedicated PostgreSQL database. The following command loads sample data.

```bash
export DATABASE_URL="postgres://agora:<password>@127.0.0.1:5432/agora?sslmode=disable"
go run . -seed
```

PostgreSQL finds matching posts and Go ranks them. Set `REDIS_URL` to enable caching, batched view counts and distributed rate limits. See the [technical notes](docs/TECHNICAL_APPENDIX.md) for implementation details.

```sh
go vet ./...
go test -count=1 ./...
```

Set `TEST_DATABASE_URL` to a separate test database to run the PostgreSQL integration tests. See [Contributing](CONTRIBUTING.md) for setup instructions.

[MIT license](LICENSE) · [Security](SECURITY.md) · [Code of conduct](CODE_OF_CONDUCT.md)
