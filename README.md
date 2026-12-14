# Photobooth (v1.2)

**Your private, self-hosted photo and video home — without cloud subscriptions, storage limits, or compression.**

Photobooth turns any home PC, NAS, server, or Raspberry Pi into an intelligent family media hub. Keep every photo and video in full original quality on your own drives while enjoying effortless organization, trip albums, face & family grouping, smart clutter cleanup, highlight videos, and Photoshop-grade editing right in your browser.

> Looking for container architecture, API endpoints, deployment options, or developer test commands? See the **[Architecture & Technical Guide](ARCHITECTURE.md)**.

---

## Why Photobooth?

- **100% Ownership & Privacy**: Your photos and videos stay on your hardware. Point Photobooth at your existing photo folders — no third-party cloud uploads required.
- **Original Quality Always**: Store raw camera shots, mobile uploads, and multi-gigabyte home videos at full resolution with zero compression tiers or monthly storage bills.
- **Organized Automatically, Not Manually**: Find photos by **People**, **Families**, **Places**, **Timeline**, **Trips**, and **AI Tags**, while clutter like screenshots and duplicates stays out of your way.
- **Ready for Households & Creators**: Share albums via link, combine multiple families into **Family Groups**, produce smooth highlight reels, and retouch shots in the built-in **Photo Studio**.

---

## Release Notes

### v1.2 (2026-12-14)
- **Large Video Sync & Playback**: Upload and sync full-length home videos reliably even over mobile networks (with automatic pause/resume for large files), complete with instant video thumbnails, duration badges, and smooth in-browser playback.
- **Smart Spam Album**: Automatically detects clutter — memes, screenshots, receipts, documents, and photos with no faces — and gathers them into a dedicated **Spam** view without altering your original folders, letting you mark keepers as **Not spam** or move clutter to **Trash**.
- **Duplicate Check**: Scans your library for exact duplicate files and cleans up redundant copies in one click while always protecting an original favorite copy.
- **Auto-Organize Albums**: Automatically group scattered photos into clean albums organized by **Place**, **Month**, or **Place & Month** right from **Settings**.
- **Trips (Date-Range Album Builder)**: Pick start and end dates for any vacation or event to preview matching photos and videos, create a dedicated Trip album automatically, and sync new uploads from those dates anytime.

### v1.1 (2026-12-14)
- **Single Unified Photo Folder**: Web and mobile uploads save into clean, readable album folders on your own drive so your desktop file explorer and Photobooth stay completely aligned.
- **Mobile Places & Metadata Sync**: Improved location accuracy from phone uploads so neighborhoods, cities, and landmarks appear reliably in **Places**.

### v1.0
- Initial public release: automatic folder & subfolder album discovery, face detection & person grouping, **Families** & **Family Groups**, private local AI scene tags, smooth highlight memory videos, built-in **Photo Studio** editor, Trash recovery, and share links.

---

## Key Capabilities

### Smart Library, Mobile Sync & Unified Folders
- **Folder-Native Albums**: Connect your existing photo folders and Photobooth automatically turns subfolders into albums and picks up new files as you add them.
- **Per-User Scope & Places**: Household members can browse shared libraries or select their own photo folder, explore photos on a world map (**Places**), and browse chronologically (**Timeline**).
- **Large Video Support**: Upload, index, and stream high-resolution phone and camera videos alongside your photos with automatic thumbnails and seeking.

### Effortless Cleanup & Organization
- **Smart Spam Filter**: Keeps your main gallery focused on real memories by surfacing screenshots, memes, receipts, and documents in a separate **Spam** review queue.
- **Duplicate Finder**: Finds identical photos taking up disk space and safely removes extras in seconds.
- **Auto-Organize & Trips**: Clean up years of unorganized photos by **Place** or **Month**, or turn any past holiday into a curated **Trip** album by date range.

### People, Families & Family Groups
- **Face Recognition & Auto-Tagging**: Detects faces automatically, groups similar faces together, and learns as you name people.
- **Families & Family Groups**: Group individuals into **Families** (or combine multiple households into **Family Groups**) so clicking a single family shows every photo featuring any member.

### Private AI Tagging & Highlight Memory Videos
- **Custom AI Scene Tags**: Uses your own local AI model (no cloud data sharing) to describe moments and filter by adjustable tag density and photo limits.
- **Memory Videos**: Turn any album, person, tag, or custom text prompt into a smooth highlight reel ready to download and share.

### Built-In Photo Studio
Open **Edit photo** on any picture to retouch it directly in your browser:
- Multi-layer editing (Paint, editable Text, Shapes) with opacity and blend modes.
- Essential tools including Crop & Straighten, Rotate/Flip, Brush, Privacy Blur/Mosaic, Eraser, and Eyedropper.
- **Auto Enhance**, tonal/color/detail adjustments, filter presets, 30-step Undo/Redo, and Before/After comparison.
- Download in JPEG/PNG/WebP or save straight back into your library as a copy or replacement.

---

## How Photobooth Differs from Google Photos

| Capability | Photobooth | Google Photos |
|-----------|------------|---------------|
| **Where photos live** | **100% local on your own disk** — indexes existing folders in place without uploading memories to third-party servers | Cloud-hosted on Google servers; requires uploading library |
| **Folder & album sync** | **Subfolder-native albums** that stay synced automatically with your real folders on disk | Flat cloud timeline; local OS folders are not preserved as synced albums |
| **Quality & storage limits** | **Original full resolution always**, zero compression tiers, no 15 GB quota or monthly storage subscription | Shared 15 GB account quota across Drive/Gmail/Photos; paid plans or Storage Saver compression |
| **AI privacy & control** | **Local-first AI** running on your own computer or home network | Proprietary cloud AI pipelines on Google infrastructure |
| **Photo editing** | **Built-in Photoshop-style Photo Studio** with layers, privacy blur/mosaic, presets, and Before/After wipe | Basic mobile/web crop, exposure sliders, and limited cloud presets |
| **Organization beyond albums** | **People + Families + Family Groups**, **Trips**, **Auto-Organize**, and **Smart Spam** review | Individual People/Pets grouping and cloud categories |
| **Memory videos** | **Prompt-to-video & auto-curated highlight reels** generated locally for any album, person, or tag | Automated cloud slideshows without custom local prompts |
| **Hosting footprint** | Runs on your laptop, home NAS, server, or 64-bit Raspberry Pi | Managed cloud service only (cannot be self-hosted) |

---

## Hardware Fit & Quick Start

Photobooth runs comfortably on everyday hardware — from a **Raspberry Pi 4/5 (4 GB RAM+)** or home NAS for core photo/video management and face detection, up to a desktop/workstation (**16 GB RAM+**) if you want fast local AI scene descriptions.

To launch Photobooth on **Linux / macOS / Raspberry Pi** (`./deploy.sh`) or **Windows PowerShell** (`.\deploy.ps1`), follow the step-by-step setup and configuration guide in **[ARCHITECTURE.md](ARCHITECTURE.md)**.
