<div align="center">

# Agora

**A 15 MB Single-Binary Go Community & Knowledge Forum Engine**  
Combining fast threaded discussions, clean long-form blogging, structured debates, and an Obsidian-ready `[[wikilink]]` knowledge graph.

[简体中文](README.md) · [English](README_EN.md)

[![CI](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml/badge.svg)](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/LC-crypto-max/Agora)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/LC-crypto-max/Agora?include_prereleases)](https://github.com/LC-crypto-max/Agora/releases)

<br/>

<img src="docs/media/agora-preview.gif" alt="Agora Preview" width="880" />

<sub>📺 Full 1080p promo video: <a href="docs/promo/agora-promo.mp4"><code>docs/promo/agora-promo.mp4</code></a></sub>

</div>

---

## Why Agora?

Self-hosted forum software usually forces a painful trade-off: legacy PHP stacks that struggle with modern real-time UX, or heavyweight containers like Discourse that require 2–4 GB RAM out of the box.

**Agora ships as a single ~15 MB Go binary** backed by PostgreSQL and an optional 128 MB Redis cache—giving small teams, open-source projects, and homelabs sub-5 ms cached reads, real-time SSE interactivity, and zero vendor lock-in.

| Capability | **Agora (Go)** | Discourse (Ruby) | Flarum (PHP) |
| --- | --- | --- | --- |
| **Runtime Footprint** | **~15 MB binary / ~40 MB idle RAM** | 2–4 GB RAM recommended | PHP-FPM + Nginx + Composer |
| **Optional Redis Acceleration** | Singleflight cache + write-behind view buffering (~4.8 ms cached reads) | Mandatory Redis + Sidekiq | Via extensions |
| **Multi-Modal Posts** | Discussions, Markdown Blogs (TOC/Series), XP Bounty Q&A, **Pro/Con Debates** | Plugins required | Plugins required |
| **Bidirectional `[[Wikilinks]]` & `/graph`** | **Built-in interactive knowledge graph** | No | No |
| **1-Click Obsidian Vault Export** | **Built-in** (`.md` per post & full `.zip` vault with `.obsidian/graph.json`) | No | No |
| **Paragraph Marginalia & Peek Drawer** | **Built-in** (Medium-style side notes + slide-over preview) | No | No |
| **Security Posture** | Strict zero-`'unsafe-inline'` CSP (CI-tested), same-origin proxy guard | Strong | Good |
| **Multi-Platform & OAuth2** | Web + PWA/Capacitor + **7 MB Windows WebView2 Desktop** + GitHub/QQ/WeChat OAuth2 | Web / App | Web |

---

## 30-Second Quick Try

```bash
git clone https://github.com/LC-crypto-max/Agora.git
cd Agora
bash scripts/try-agora.sh
```

Windows PowerShell:

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\try-agora.ps1
```

Or standard Docker Compose (PostgreSQL + 128 MB `redis:7-alpine` + Agora):

```bash
cp deploy/docker.env.example .env
docker compose up -d --build
```

Open `http://127.0.0.1:8080/` (local demo accounts when seeded: `admin` / `Admin1234!` or `linus_gopher` / `Member1234!`).

---

## Key Highlights

1. **Four Native Content Modes**: Fast two-level threaded discussions (floor numbers, OP-only filter, quote-to-reply), long-form GFM Markdown blog articles (auto-TOC, series, RSS), XP-staked Q&A bounties, and Kialo-style pro/con debate arenas with a live stance balance meter.
2. **Knowledge Graph + Zero-Lock-In Obsidian Export**: Link posts with `[[#ID]]` or `[[Keyword]]`, browse backlinks and the interactive `/graph`, and export any post (`GET /posts/{id}/export.md`) or the entire community (`GET /api/v1/export/vault.zip`) directly into Obsidian.
3. **High-Concurrency Lightweight Architecture**: Pure Go `net/http` + `html/template` + `embed.FS` + PostgreSQL (`tsvector` + `pg_trgm` recall + pluggable Go BM25F ranker). Set `REDIS_URL` to enable fail-open caching with `singleflight` stampede protection, batched view-count flushing, and atomic Lua rate limiting.
4. **Real-Time UX Without Heavy JS Frameworks**: Server-rendered HTML with progressive enhancement, SSE live replies/notifications/co-reading presence, slide-over Peek Drawer, optional live lounge & danmaku, `Ctrl+K` command palette, and light/dark themes.
5. **Multi-Platform & Multi-Account Auth**: Linux Docker deployment, installable PWA + Capacitor mobile wrapper (`clients/mobile-capacitor`), pure-Go Windows WebView2 native desktop app (`clients/windows-desktop`), and GitHub / QQ / WeChat OAuth2 login & account binding.

## Deep Dive & Docs

- Architecture, Search/Ranking Algorithms & Redis Internals: [docs/TECHNICAL_APPENDIX.md](docs/TECHNICAL_APPENDIX.md)
- Production Linux Deployment (Caddy HTTPS + systemd + Backups): [deploy/DEPLOY.md](deploy/DEPLOY.md)
- Launch & Promo Kit: [docs/PROMO_KIT.md](docs/PROMO_KIT.md)

## License

[MIT](LICENSE)
