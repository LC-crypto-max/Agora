<div align="center">

# Agora

**A Lightweight, Opinionated Go Community & Knowledge Forum Engine**  
~15 MB Single Binary · PostgreSQL + Optional 128 MB Redis · Threaded Floors · `[[Wikilinks]]` Graph · 1-Click Obsidian Export

[简体中文](README.md) · [English](README_EN.md) · [Download](https://github.com/LC-crypto-max/Agora/releases/latest) · [Changelog](CHANGELOG.md)

[![CI](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml/badge.svg)](https://github.com/LC-crypto-max/Agora/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/LC-crypto-max/Agora)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/LC-crypto-max/Agora?include_prereleases)](https://github.com/LC-crypto-max/Agora/releases)

<br/>

<img src="docs/media/agora-preview.gif" alt="Agora Preview" width="880" />

<sub>Full 1080p demo video: <a href="docs/promo/agora-promo.mp4"><code>docs/promo/agora-promo.mp4</code></a></sub>

</div>

---

## Engineering Decisions & Trade-offs

Self-hosted forum software often falls into two extremes: legacy PHP stacks with dated interaction models, or heavy containers like Discourse that demand 2–4 GB RAM before the first post is written. Agora was shaped around four deliberate engineering choices:

1. **Subtractive, Reader-First UI**: Instead of exposing search internals or cramming every feature onto the homepage, navigation stays strictly single-row, secondary labs live quietly in the "More" menu and sidebar, and search uses plain human labels while moving ranking internals to [docs/TECHNICAL_APPENDIX.md](docs/TECHNICAL_APPENDIX.md).
2. **Search Without Elasticsearch Overhead**: For communities under ~100k posts, running a dedicated ES cluster consumes gigabytes of RAM and introduces sync lag. Agora combines PostgreSQL recall (`tsvector` GIN + `pg_trgm`) with an in-process Go multi-field BM25F ranker—instant indexing, zero extra search infrastructure, and a clean `search.Ranker` interface if you ever outgrow it.
3. **Optional 128 MB Redis for Hot Reads & Async Peak Shaving**: Go handles high connection concurrency easily; the real bottleneck is PostgreSQL hot reads and row-lock contention from per-view `UPDATE posts SET view_count = view_count + 1`. Setting `REDIS_URL` wraps `store.Store` in a fail-open cache decorator with:
   - `singleflight` stampede protection + O(1) epoch-versioned feed invalidation (~4.8 ms cached homepage reads);
   - write-behind view buffering in Redis Hash, flushed every 10s via a single batched `UNNEST` SQL statement;
   - atomic Lua rate limiting that fails open to local memory if Redis is unreachable.
4. **Long-Term Knowledge Retention Without Lock-In**: Supports discussions (floor numbers, two-level nested replies, OP-only filter, quote-to-reply), Markdown blog articles (TOC, series, RSS), XP-bounty Q&A, structured pro/con debates, paragraph marginalia, bidirectional `[[wikilinks]]` rendered at `/graph`, and 1-click export to individual `.md` files or an Obsidian Vault (`.zip` with up to 20 posts, pinned first, then newest first, and `.obsidian/graph.json`).

---

## Comparison

| Dimension | **Agora (Go)** | Discourse (Ruby) | Flarum (PHP) |
| --- | --- | --- | --- |
| **Footprint** | **~15 MB binary / ~40 MB idle RAM** | 2–4 GB RAM recommended | PHP-FPM + Nginx + Composer |
| **Caching & Peak Shaving** | Optional **128 MB Redis** (`singleflight` + batched view flush) | Mandatory Redis + Sidekiq | Via extensions |
| **Multi-Modal Content** | Discussions, Markdown Blogs, Bounty Q&A, **Pro/Con Debates** | Plugins required | Plugins required |
| **Wikilinks Graph & Obsidian Export** | **Built-in `/graph` + `.zip` vault export** | No | No |
| **Paragraph Marginalia & Peek Drawer** | **Built-in** | No | No |
| **Security Posture** | Strict zero-`'unsafe-inline'` CSP (CI-tested), same-origin proxy guard | Strong | Good |
| **Clients & Auth** | Web + PWA/Capacitor + **7 MB Windows WebView2 Desktop** + GitHub/QQ/WeChat OAuth2 | Web / App | Web |

---

## 30-Second Local Try

```bash
git clone https://github.com/LC-crypto-max/Agora.git
cd Agora
bash scripts/try-agora.sh
```

Windows PowerShell:

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\try-agora.ps1
```

Or Docker Compose directly:

```bash
cp deploy/docker.env.example .env
docker compose up -d --build
```

Open `http://127.0.0.1:8080/` (local demo accounts when seeded: `admin` / `Admin1234!` or `linus_gopher` / `Member1234!`).

## Docs & License

- Search, Ranking, Redis & Security Architecture: [docs/TECHNICAL_APPENDIX.md](docs/TECHNICAL_APPENDIX.md)
- Production Linux Deployment (Caddy HTTPS + systemd + Backups): [deploy/DEPLOY.md](deploy/DEPLOY.md)
- License: [MIT](LICENSE)
