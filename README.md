# Photobooth (v1.0)

A self-hosted photo library, AI face/scene organizer, memory video studio, and Photoshop-grade browser image editor designed to run cleanly in Docker on Windows, Linux, macOS, and 64-bit Raspberry Pi (`arm64`).

---

## Architecture

```
┌──────────────────┐        ┌───────────────┐        ┌───────────────────┐
│  Frontend (SPA)  │  /api  │    Go API     │  SQL   │  PostgreSQL 15    │
│  React + Nginx   │───────▶│  (:8080, 127) │───────▶│  (:5432, 127)     │
│  (:3000 -> :80)  │        └───┬───────┬───┘        └───────────────────┘
└──────────────────┘            │       │
                          Redis │       │ Vault KV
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

- **`openphoto_frontend`**: React + Vite production bundle served by Nginx (`FRONTEND_PORT`, default `3000`), proxying `/api/v1/` to `api` with strict CSP & security headers.
- **`openphoto_api`**: Static Go binary (`CGO_ENABLED=0`) handling auth, albums, photos, families, family groups, face/tag pipelines, memory reels, live file watcher, and library folder scanning.
- **`openphoto_ai_worker`**: Unprivileged Python worker (`USER worker`) running **OpenCV YuNet + SFace** face detection/recognition, `ffmpeg` H.264 memory video rendering, and pluggable local vision LLM scene tagging.
- **`openphoto_db` / `openphoto_redis` / `openphoto_vault`**: PostgreSQL 15, Redis 7, and HashiCorp Vault (`127.0.0.1`-bound in `docker-compose.yml`).

---

## Key Capabilities

### Photo Library & Ingest
- **Albums & Subfolder Auto-Discovery**: Upload photos via UI or mount any host folder read-only at `/library` (`LIBRARY_HOST_DIR`); the scanner creates subfolder albums and keeps them synced via a live file watcher (`SCAN_INTERVAL`, `WATCH_INTERVAL`).
- **Per-User Folder Scope**: Each user can select their own subfolder under `/library` in **Settings → My Photo Folder**.
- **Timeline, Places & Trash**: Automatic EXIF date timeline (`Photos` / `Albums` modes), reverse-geocoded GPS map (`Places`), soft-delete **Trash** with restore/empty, and **Public Share Links**.

### Photo Studio (Photoshop-Style Editor)
Launch **Edit photo** directly from the Lightbox to edit images non-destructively in the browser (`HTML5 Canvas`):
- **Multi-Layer Stack**: Background, **Paint** layers, editable **Text** layers (`Sans`/`Serif`/`Mono`, size, bold, italic, color), and **Shape** layers (`Rect`, `Circle`, `Line`, `Arrow`) with visibility, reorder, duplicate, opacity (`0–100%`), and 8 blend modes (`Normal`, `Multiply`, `Screen`, `Overlay`, `Soft Light`, `Darken`, `Lighten`, `Color Dodge`).
- **Tools Rail**: Move/Select (`V`), Crop & Transform (`C` — aspect presets `Free`, `1:1`, `4:3`, `16:9`, `3:2`, Rotate ±90°, Flip H/V, Straighten `-45°..+45°`), Brush (`B`), Blur/Mosaic Privacy Brush (`J`), Eraser (`E`), Text (`T`), Shapes (`U`), Eyedropper (`I`).
- **Adjustments, Presets & Compare**: Live RGB histogram, **Auto Enhance**, 16 tonal/color/detail sliders (`Exposure`, `Brightness`, `Contrast`, `Highlights`, `Shadows`, `Saturation`, `Vibrance`, `Temperature`, `Tint`, `Hue Shift`, `Clarity`, `Sharpen`, `Gaussian Blur`, `Vignette`, `Film Grain`, `Sepia`), 12 filter presets, 30-step History (`Ctrl+Z` / `Ctrl+Y`), and Before/After split wipe.
- **Save & Export**: Export locally (`JPEG`, lossless `PNG`, `WebP`) or save directly back to your library as **Save edited copy** or **Replace original** (`POST /api/v1/photos/{id}/edited`).

### People, Face Clustering, Families & Family Groups
- **Face Detection & Auto-Tagging**: Automatically detects faces, generates face-crop thumbnails, groups unknown faces into clusters on **People**, supports enrolling reference photos, renaming/merging people, and background auto-matching.
- **Families**: Group existing people into **Families** and click any family to browse every photo where any member is tagged.
- **Family Groups**: Combine multiple **Families** into extended **Family Groups** to browse photos across households together.

### AI Vision Tags & Memory Highlight Videos
- **AI Scene Tagging & Tag Limits**: Pluggable support for **Ollama**, **LM Studio**, **llama.cpp**, **vLLM**, **LocalAI**, or any OpenAI-compatible endpoint (`auto` probing supported). Configure **Tags shown in Tags view** (`0–100` slider) and **`# of photos in each tag`** (`default: 50`) in **Settings** or directly inside **Tags**.
- **Memory Videos**: Auto-curated or prompt-driven 720p smooth crossfade H.264 MP4 highlight reels built with Ken Burns motion + `ffmpeg`.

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

Photobooth supports portable `KEY=VALUE` environment/property files alongside cross-platform deployment scripts:

- **[deploy.sh](file:///C:/Code/Photobooth/deploy.sh)** — Linux, macOS, and Raspberry Pi
- **[deploy.ps1](file:///C:/Code/Photobooth/deploy.ps1)** — Windows PowerShell
- **[.env.example](file:///C:/Code/Photobooth/.env.example)** / **[deploy.properties.example](file:///C:/Code/Photobooth/deploy.properties.example)** — Configuration templates

### Quick Deploy (Any OS)

1. **Create an environment property file** (e.g. `prod.properties` or `.env`):
   ```bash
   cp deploy.properties.example prod.properties
   ```
   Set at minimum:
   - `LIBRARY_HOST_DIR` — path to your photo folder on the host (mounted `:ro` into `/library`)
   - `FRONTEND_PORT` — UI port (default `3000`)
   - `ALLOWED_ORIGINS` — browser origin URL if accessed behind a custom domain
   - `OLLAMA_HOST` / `INFERENCE_PROVIDER` — where your vision model runs (host or LAN IP)

   *(Secret placeholders `DB_PASSWORD`, `JWT_SECRET`, `SETTINGS_ENCRYPTION_KEY`, `VAULT_TOKEN`, `INGEST_PASSWORD` are automatically replaced with cryptographically random 64-character hex values if left as `CHANGE_ME_*`.)*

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

Both scripts start `db`, `redis`, and `vault`, run pending migrations (`001`–`012`), build and launch `api`, `ai-worker`, and `frontend`, and wait until `GET http://127.0.0.1:${API_PORT}/readyz` reports healthy.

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
| `JWT_SECRET` | *(required)* | HMAC signing secret for session & media JWTs |
| `SETTINGS_ENCRYPTION_KEY` | `""` | Optional dedicated key for AES-256-GCM encrypted API keys |
| `VAULT_TOKEN` | `root` (dev) | Vault HTTP token |
| `REDIS_PASSWORD` | `""` | Optional Redis password |
| `ALLOW_REGISTRATION` | `true` | Set to `false` to disable self-registration on private servers |
| `LIBRARY_HOST_DIR` | `./library` | Host directory mounted read-only at `/library` |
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
- **Vision Inference Tip**: Browser **Photo Studio** runs 100% client-side, and **OpenCV YuNet/SFace** face detection runs smoothly on Pi CPU. For heavy vision LLM models like `llava:7b`, either run a smaller model (`moondream` / `llava-phi3`) or point `OLLAMA_HOST` / **Settings → Inference Provider** to a desktop/Mac on your LAN.

---

## Security Controls

- **Authentication & Tokens**: User passwords hashed with `bcrypt`; AI provider API keys encrypted at rest in PostgreSQL using AES-256-GCM; server-side logout revocation (`POST /api/v1/auth/logout`) backed by Redis; media URL query tokens restricted strictly to `Scope == "media"`.
- **Upload & Serving Safety**: Uploaded/edited images are verified via binary magic-byte inspection (`image/jpeg`, `image/png`, `image/webp`, `image/gif` only); media responses include `Content-Security-Policy: sandbox` and `X-Content-Type-Options: nosniff`.
- **SSRF, Path & CORS Guards**: AI endpoints reject non-HTTP schemes, embedded credentials, internal control-plane hostnames (`vault`, `redis`, `db`, `postgres`, `migrate`, `api`, `frontend`), link-local/metadata IPs (`169.254.0.0/16`), and HTTP redirects; filesystem paths evaluate symlinks (`filepath.EvalSymlinks`) inside `/library` and storage roots; `clientIP` trusts forwarded headers only from private/loopback reverse proxies.
- **Container Isolation**: Internal DB/Redis/Vault/API ports bind to `127.0.0.1`; Nginx enforces CSP (`default-src 'self'`), `X-Frame-Options: DENY`, and `Referrer-Policy: no-referrer`; `ai-worker` drops root privileges (`USER worker`) and runs with `cap_drop: ALL` and `no-new-privileges:true`.
- **Public / WAN Deployment**: Terminate HTTPS (TLS 1.2/1.3) in front of Nginx and replace the dev Vault container with an initialized/unsealed Vault before exposing Photobooth to the public internet.

---

## Testing

```bash
# Go API unit & security tests
cd api && go test -count=1 ./...

# AI worker Python tests (face detection, providers, memory video rendering)
cd ai_worker && python -m pytest tests -v

# Frontend TypeScript check & production build
cd frontend && npm run build

# Full Playwright E2E suite (5 modules) against running Docker stack
E2E_MOCK_AI_HOST=host.docker.internal E2E_FRONTEND_URL=http://127.0.0.1:3000 python -m pytest tests/e2e -v
```
