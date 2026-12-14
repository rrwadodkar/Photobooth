# Photobooth Architecture & Technical Guide (v1.2)

[← Back to Overview (README)](README.md)

This document covers Photobooth's container architecture, storage & media pipelines, REST endpoints, system requirements, deployment configuration, Raspberry Pi setup, and test suites.

---

## System Architecture

```
┌──────────────────┐        ┌───────────────┐        ┌───────────────────┐
│  Frontend (SPA)  │  /api  │    Go API     │  SQL   │  PostgreSQL 15    │
│  React + Nginx   │───────▶│  (:8080, 127) │───────▶│  (:5432, 127)     │
│  (:3000 -> :80)  │        └───┬───────┬───┘        └───────────────────┘
└──────────────────┘            │       │
                          Redis │       │ Vault
                                ▼       ▼
                       ┌──────────┐   ┌──────────┐
                       │ Redis 7  │   │  Vault   │
                       │ (:6379)  │   │ (:8200)  │
                       └────┬─────┘   └──────────┘
                            │
                            ▼
                  ┌───────────────────┐        ┌──────────────────────┐
                  │  AI Worker        │  HTTP  │ Ollama / LM Studio / │
                  │  Python + OpenCV  │───────▶│ llama.cpp / vLLM /   │
                  │  + ffmpeg (non-rt)│        │ OpenAI-compatible    │
                  └───────────────────┘        └──────────────────────┘
```

### Containers & Services

- **`openphoto_frontend`**: React + Vite production SPA served by Nginx (`FRONTEND_PORT`, default `3000`), proxying `/api/v1/` requests to `api` with request buffering disabled (`client_max_body_size 0`, `3600s` read/send timeouts) for multi-gigabyte video uploads and Range streaming.
- **`openphoto_api`**: Static Go binary (`CGO_ENABLED=0`) with `ffmpeg` / `ffprobe` bundled. Handles user sessions, albums, photos/videos, resumable chunked uploads, smart Spam & duplicate detection, Auto-Organize, Trips, families & family groups, face/tag pipelines, memory reels, live file watching, and library folder scanning.
- **`openphoto_ai_worker`**: Non-root Python worker running **OpenCV YuNet + SFace** face detection/recognition, `ffmpeg` H.264 memory video rendering, and pluggable local vision LLM scene tagging.
- **`openphoto_db`**: PostgreSQL 15 with sequential SQL migrations (`001`–`014`).
- **`openphoto_redis`**: Redis 7 for background job queuing and worker coordination.
- **`openphoto_vault`**: HashiCorp Vault (`1.15`).

---

## Media, Storage & AI Pipelines

- **Unified Storage & Library Scanner**:
  - `LIBRARY_HOST_DIR` mounts your existing photo folders read-only at `/library`; `STORAGE_HOST_DIR` mounts writable upload/organization storage at `/data/storage`.
  - Both can point to the same host directory for a single unified folder: uploads write clean `<Album>/<filename><ext>` files while generated thumbnails and rendered videos are isolated in `/data/cache`.
  - `SCAN_INTERVAL` (`60s` default) and `WATCH_INTERVAL` (`4s` default) keep subfolders synced automatically with in-flight deduplication so uploaded files are never double-indexed.
- **Large Video Processing & Chunked Uploads**:
  - Supports `MP4`, `MOV`, `M4V`, `WebM`, `MKV`, `3GP`, and `AVI`.
  - Files larger than 16 MB automatically switch to resumable 8 MB chunked sessions (`/api/v1/uploads/sessions`) with SHA-256 deduplication; smaller uploads stream via multipart without buffering in Nginx.
  - `ffprobe` extracts rotation-corrected dimensions, duration, `creation_time`, ISO 6709 GPS coordinates, and camera make/model; `ffmpeg` generates JPEG frame thumbnails; the API serves HTTP `206 Partial Content` Range requests for instant HTML5 `<video>` seeking.
- **Smart Spam, Duplicates, Auto-Organize & Trips**:
  - **Spam Scanner**: Background `30s` enricher + on-demand scan (`GET /api/v1/albums/spam`, `POST /api/v1/albums/spam/scan`, `/not-spam`, `/trash`) surfaces `meme`, `screenshot`, `receipt`, `document`, and `no_faces` photos without altering original folders and protecting favorites, videos, and whitelisted items.
  - **Duplicate Check**: SHA-256 grouping (`POST /api/v1/photos/duplicates/scan`, `/trash`) retains one favorite-first keeper per hash group.
  - **Auto-Organize & Trips**: Groups media by `place`, `month`, or `place_month` (`POST /api/v1/albums/organize/preview`, `/albums/organize`) and manages date-range Trips (`/api/v1/trips`, `/preview`, `/{id}/sync`), migrating matching photos and writable `/data/storage` files cleanly.
- **Places & Metadata Sync**:
  - Ignores redacted `(0, 0)` GPS EXIF pairs, performs throttled reverse geocoding with suburb/district fallback, and merges mobile EXIF/location fields via `PATCH /api/v1/photos/{id}`.
- **Photo Studio Persistence**:
  - Client-side `HTML5 Canvas` multi-layer editor exports `JPEG`, lossless `PNG`, or `WebP`, and saves back to the library via `POST /api/v1/photos/{id}/edited`.

---

## System Requirements

| Component | Minimum (Core App + Face Detection) | Recommended (With Local Vision LLM) |
|-----------|---------------------------------------|-------------------------------------|
| **OS / Arch** | 64-bit (`x86_64` / `amd64` or `arm64`) Linux, macOS, Windows 10/11 (WSL2), or Raspberry Pi OS (64-bit) | 64-bit Linux, macOS (Apple Silicon), or Windows 11 (WSL2) |
| **CPU** | 2+ cores (e.g., dual-core x86_64 or Raspberry Pi 4) | 4–8+ cores |
| **RAM** | **4 GB** *(runs PostgreSQL, Redis, Vault, Go API, Nginx, OpenCV YuNet/SFace & `ffmpeg`; add 2 GB swap on 4 GB boards)* | **16 GB** *(8 GB if using lightweight models like `moondream` or offloading vision LLM to a LAN host)* |
| **GPU / VRAM** | None required *(face detection & memory rendering run on CPU)* | **6–8 GB+ VRAM** (NVIDIA/AMD/Apple Silicon unified memory) for fast `llava:7b` / 7B vision inference |
| **Storage** | **10 GB** free (containers + DB + thumbnails) + photo library space | **25+ GB NVMe/SSD** free (containers + LLM weights + thumbnails/videos) + photo library space |
| **Runtime** | Docker Engine 24+ & Docker Compose v2 (`docker compose`) | Docker Engine 24+, Docker Compose v2, plus Ollama / LM Studio / llama.cpp / vLLM |
| **Browser** | Modern Chrome, Edge, Firefox, or Safari | Modern browser on a device with **4 GB+ RAM** for multi-layer **Photo Studio** editing of 24MP+ photos |

---

## Deploying in Any Environment

Photobooth provides portable `KEY=VALUE` configuration templates and cross-platform deployment scripts:

- **[deploy.sh](deploy.sh)** — Linux, macOS, and Raspberry Pi
- **[deploy.ps1](deploy.ps1)** — Windows PowerShell
- **[.env.example](.env.example)** / **[deploy.properties.example](deploy.properties.example)** — Configuration templates

### Quick Deploy (Any OS)

1. **Create an environment property file** (for example `prod.properties` or `.env`):
   ```bash
   cp deploy.properties.example prod.properties
   ```
   Set at minimum:
   - `LIBRARY_HOST_DIR` — path to your photo folder on the host (mounted `:ro` into `/library`)
   - `STORAGE_HOST_DIR` — writable host directory for uploads & organized albums (can match `LIBRARY_HOST_DIR`)
   - `FRONTEND_PORT` — UI port (default `3000`)
   - `ALLOWED_ORIGINS` — browser origin URL if accessed behind a custom domain
   - `OLLAMA_HOST` / `INFERENCE_PROVIDER` — where your vision model runs (host or LAN IP)

   *(Any `CHANGE_ME_*` placeholders in the template are automatically populated on first launch by the deploy scripts.)*

2. **Deploy on Linux / macOS / Raspberry Pi:**
   ```bash
   chmod +x deploy.sh
   ./deploy.sh prod.properties
   ```
   Optional flags: `--no-build`, `--status`, `--logs`, `--down`.

3. **Deploy on Windows PowerShell:**
   ```powershell
   .\deploy.ps1 -EnvFile prod.properties
   ```
   Optional switches: `-NoBuild`, `-Status`, `-Logs`, `-Down`.

Both scripts start `db`, `redis`, and `vault`, run pending migrations (`001`–`014`), build and launch `api`, `ai-worker`, and `frontend`, and wait until `GET http://127.0.0.1:${API_PORT}/readyz` reports healthy.

---

## Configuration Reference

| Property | Default | Description |
|----------|---------|-------------|
| `FRONTEND_PORT` | `3000` | Host port mapped to Nginx UI (`80`) |
| `API_PORT` | `8080` | Localhost-bound API port (`127.0.0.1`) |
| `ALLOWED_ORIGINS` | `""` | Comma-separated CORS origins (plus same-host & localhost) |
| `DB_USER` | `admin` | PostgreSQL username |
| `DB_PASSWORD` | *(required)* | PostgreSQL password |
| `DB_NAME` | `openphoto` | PostgreSQL database name |
| `JWT_SECRET` | *(required)* | Session signing key |
| `SETTINGS_ENCRYPTION_KEY` | `""` | Optional dedicated key for stored AI provider settings |
| `VAULT_TOKEN` | `root` (dev) | Vault HTTP token |
| `REDIS_PASSWORD` | `""` | Optional Redis password |
| `ALLOW_REGISTRATION` | `true` | Set to `false` to disable self-registration on private servers |
| `LIBRARY_HOST_DIR` | `./library` | Host directory mounted read-only at `/library` |
| `STORAGE_HOST_DIR` | `./data/storage` | Host directory mounted read-write at `/data/storage` for uploaded & edited photos |
| `MAX_UPLOAD_MB` | `4096` | Maximum single/chunked media upload size in MB |
| `SCAN_INTERVAL` | `60s` | Background full folder scan interval |
| `WATCH_INTERVAL` | `4s` | Incremental file-watcher polling interval |
| `INGEST_USER` / `INGEST_PASSWORD` | `ingest` | Account created/used for background folder ingest |
| `INGEST_ALBUM` | `Scans` | Fallback album name when images sit directly in root |
| `INFERENCE_PROVIDER` | `ollama` | `ollama`, `lmstudio`, `llamacpp`, `vllm`, `localai`, `openai_compatible`, `auto` |
| `OLLAMA_HOST` / `OLLAMA_MODEL` | `http://host.docker.internal:11434` / `llava:7b` | Default local vision server |

---

## Running on Raspberry Pi

- **OS**: 64-bit Raspberry Pi OS (`arm64` / `aarch64`) with Docker Engine + Compose plugin. All base images (`alpine`, `postgres:15-alpine`, `redis:7-alpine`, `hashicorp/vault:1.15`, `python:3.11-slim`, `node:20-alpine`, `nginx:alpine`) and `opencv-python-headless` wheels support `linux/arm64`.
- **Hardware**: Raspberry Pi 4 (4/8 GB) or Raspberry Pi 5 (4/8 GB) with a USB 3 SSD recommended for Docker volumes and photos.
- **Vision Inference Tip**: Browser **Photo Studio** runs 100% client-side, and **OpenCV YuNet/SFace** face detection runs smoothly on Pi CPU. For heavy vision LLM models like `llava:7b`, either run a smaller model (`moondream` / `llava-phi3`) or point `OLLAMA_HOST` / **Settings → Inference Provider** to a desktop or Mac on your LAN.

---

## Testing

```bash
# Go API tests
cd api && go test -count=1 ./...

# AI worker Python tests (face detection, providers, memory video rendering)
cd ai_worker && python -m pytest tests -v

# Frontend TypeScript check & production build
cd frontend && npm run build

# Full Playwright E2E suite (6 modules) against running Docker stack
E2E_MOCK_AI_HOST=host.docker.internal E2E_FRONTEND_URL=http://localhost:3000 python -m pytest tests/e2e -v
```
