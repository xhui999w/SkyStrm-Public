# SkyStrm

![Go](https://img.shields.io/badge/Go-1.24+-00ADD8?logo=go&logoColor=white)
![SQLite](https://img.shields.io/badge/Database-Pure%20Go%20SQLite-003B57?logo=sqlite&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-Ready-2496ED?logo=docker&logoColor=white)
![License](https://img.shields.io/badge/License-MIT-green.svg)

**SkyStrm** is a lightweight, self-hosted media library automation and cloud STRM management suite built with **Go** and a zero-dependency **native Web UI**. It combines 115 Cloud STRM generation, automated TMDB-powered media organization, an Emby/Jellyfin 302 direct-link proxy engine (**SkyProxy**), a visual 13-dimension subscription rules workbench, media discovery, and downloader/PT automation in a single deployable binary.

---

## Key Features

### 1. Cloud STRM Sync & Automated Media Organizer
- **Full & Incremental STRM Sync**: Automatically mirror your 115 Cloud media folders into local `.strm` files for instant indexing by Emby or Jellyfin.
- **Scheduled Inbox Organization**: Continuously watches incoming staging folders, matches titles via **TMDB**, and renames/moves movies and TV episodes into clean, media-server-ready directory structures.
- **Custom YAML Secondary Categorization**: Group titles automatically into custom categories (e.g., Animation, Documentary, Regional Films, Variety Shows) based on genre, origin country, release year, and language rules.
- **Smart Upgrade / Replacement Policies**: Automatically replace lower-quality copies when higher-priority releases arrive while avoiding duplicate clutter.
- **Emby Local Artwork Sync**: Monitors local metadata/artwork updates (posters, fanart, NFOs) and syncs them back to keep cloud and local libraries consistent.
- **Instant Post-Transfer Organization**: Automatically triggers organization immediately after a subscribed or manually saved cloud resource finishes transferring.

### 2. SkyProxy — Emby / Jellyfin 302 Direct-Link Engine
- **Direct 302 Redirection**: Intercepts media playback requests on port `8095` and redirects clients directly to high-speed cloud CDN links, eliminating server bandwidth bottlenecks.
- **SHA1 Resource Pool & Multi-Account Load Balancing**: Distributes playback link generation across pooled accounts with dual-track scheduling and automatic health fallback.
- **LRU Cache Management**: Built-in cache eviction and link-caching controls to minimize redundant API calls and keep playback startup snappy.
- **Emby Library Synchronization**: Syncs Emby library inventory for episode/movie existence checks so subscriptions only fetch missing episodes.

### 3. Invite Codes & Self-Service Viewer Portal
- **Invitation Code System**: Generate single-use or time-limited invite codes with configurable library access scopes and default account validity periods (e.g., 30 days, renewable or permanent).
- **Self-Service Signup Page**: Share a clean onboarding link and template so invited viewers can register their own Emby accounts without manual admin provisioning.
- **Account Lifecycle Controls**: Track expiration dates, renew memberships in one click, and manage viewer bindings from the admin console.

### 4. Visual 13-Dimension Subscription Rules Workbench
- **Separate Movie & TV Default Rules**: Maintain independent quality and release preferences for movies (e.g., maximum quality / Remux) and ongoing TV series (e.g., fast episode tracking / WEB-DL).
- **Draggable 13-Dimension Priority Table (`>` / `=`)**: Rank release attributes visually with drag-and-drop and tie-equal (`=`) grouping across 13 dimensions:
  - Resolution (`4K`, `1080P`, `720P`)
  - Video Quality (`BluRay Disc`, `Remux`, `UHD`, `BluRay`, `WEB-DL`)
  - Subtitles (`Styled/ASS`, `Chinese Sub`)
  - Audio / Dubbing (`Mandarin`, `Cantonese`, `Original`)
  - Visual Effects (`Dolby Vision`, `HDR10+`, `HDR`, `SDR`, `3D`)
  - Spatial / Object Audio (`Dolby Atmos`, `DTS:X`, `TrueHD`, `DTS-HD MA`)
  - Audio Quality (`Hi-Res`, `Lossless`, `320k+`)
  - Channels (`7.1`, `5.1`, `2.0`)
  - Video Codec (`H.265/HEVC`, `H.264/AVC`, `AV1`)
  - Frame Rate (`60FPS`, `120FPS`)
  - Color Depth (`10bit`, `8bit`)
  - Container Format (`MKV`, `MP4`, `ISO`, `BDMV`, `TS`)
  - Release Edition (`Official`, `Proper/Repack`)
- **Tri-State Rule Chips**: Click any tag to cycle between **Include**, **Exclude**, and **Any**, with global keyword filters (such as `H&R` exclusion) and word-boundary protection.
- **Conflict Detection & Live Dry-Run Tester**: Highlights contradictory rules in real time and lets you paste real release titles to inspect exact scoring, matched tier, and winning candidate.
- **Cross-Source Strategy**: Configure `Quality First (Cloud Preferred on Tie)`, `Cloud First`, or `PT First`, with strict PT free-leech remaining-time thresholds and ordered fallback site whitelists.

### 5. Media Discovery, Douban Center & Subscriptions
- **TMDB Discover & Trending**: Browse trending movies, TV shows, anime, and top-rated catalogs with one-click subscription.
- **Douban Center**: Explore curated Douban lists and rankings alongside TMDB metadata matching.
- **Flexible Resource Search**: Integrates with generic **PanSou-compatible** search endpoints and public channels for fast cloud link discovery and one-click saving.
- **Episode-Level Subscription Tracking**: Automatically checks missing episodes against your Emby library and fetches updates on schedule.

### 6. PT Site Management & Downloader Integration
- **Generic PT Site Manager**: Manage trackers, sync cookies automatically via **CookieCloud**, and run scheduled daily check-ins.
- **qBittorrent & Transmission Integration**: Push torrents directly to qBittorrent or Transmission, monitor live download/seeding progress, and sync deleted or completed tasks automatically.
- **Instant-Transfer Protection**: Optionally defer non-instant-transfer uploads for a configurable cooldown window to protect home upload bandwidth while seeding.

### 7. Modular Architecture & Single-Binary Deployment
- **Plugin Manager**: Enable, disable, and organize extensions into custom drag-and-drop categories directly from the Web UI.
- **System Dashboard & Live Logs**: Real-time system resource monitoring, task status overview, and streaming server logs in the browser.
- **Zero-CGO Single Binary**: Frontend assets are embedded via `go:embed` and persistence uses pure-Go SQLite (`modernc.org/sqlite`), making cross-platform builds and container deployment effortless.

---

## Quick Start (Docker Compose)

1. Clone the repository:

```bash
git clone https://github.com/xhui999w/SkyStrm-Public.git
cd SkyStrm-Public
```

2. Review and customize `deploy/docker-compose.yml` (especially credentials and `SKYSTRM_JWT_SECRET`), then start the container:

```bash
docker compose -f deploy/docker-compose.yml up -d
```

3. Open the Web UI in your browser:

- **Admin Web UI & Direct-Link Gateway**: `http://<your-server-ip>:9527`
- **SkyProxy (Emby / Jellyfin 302 Proxy)**: `http://<your-server-ip>:8095`

### Ports, Environment Variables & Volumes

| Type | Key / Path | Default / Example | Description |
| :--- | :--- | :--- | :--- |
| **Port** | `9527` | `9527:9527` | Web management console & `/d/115` direct-link gateway |
| **Port** | `8095` | `8095:8095` | SkyProxy 302 reverse proxy port for Emby / Jellyfin |
| **Env** | `TZ` | `Asia/Shanghai` | Container timezone |
| **Env** | `SKYSTRM_ADMIN_USER` | `admin` | Initial admin username |
| **Env** | `SKYSTRM_ADMIN_PASS` | `admin123` | Initial admin password (**change immediately**) |
| **Env** | `SKYSTRM_JWT_SECRET` | `change-this-secret` | Secret key used to sign session JWTs |
| **Env** | `SKYSTRM_BASE_URL` | `http://192.168.1.100:9527` | External/LAN base URL written into generated `.strm` files |
| **Volume** | `/app/data` | `./data:/app/data` | Persistent SQLite database, configs, and runtime cache |
| **Volume** | `/app/strm` | `./strm:/app/strm` | Generated `.strm` files and local media metadata |

---

## Building from Source

Requires **Go 1.24+**:

```bash
# Run the full unit test suite
go test ./...

# Build the standalone binary (frontend embedded)
go build -o skystrm ./cmd/skystrm
```

---

## Security Recommendations

- Change the default `SKYSTRM_ADMIN_PASS` and `SKYSTRM_JWT_SECRET` before exposing the service on a network.
- Never commit your `./data` directory, SQLite database, cloud storage cookies, TMDB API keys, or Emby API keys to any public repository.
- Place the Web UI behind a reverse proxy with HTTPS (e.g., Nginx, Caddy, or Traefik) if accessing it over the public internet.

---

## Disclaimer

1. This project is intended strictly for personal learning, technical research, and automated management of legally owned personal media libraries.
2. This repository **does not provide, host, store, or distribute** any copyrighted media content, third-party accounts, or modules designed to bypass anti-bot protections or paywalls.
3. Users are solely responsible for complying with applicable local laws and the terms of service of any cloud storage provider, media server, or third-party service they connect.

---

## Acknowledgements & License

SkyStrm draws inspiration from the open-source self-hosted media automation community, with all source code independently authored.

Released under the [MIT License](LICENSE).
