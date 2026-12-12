# Photo library folder

Point `LIBRARY_HOST_DIR` (in `.env`) at a folder of photos and the API indexes it
**in place**: it creates database references to these files (no copies) and runs
face-detection auto-tagging on them. The folder is mounted read-only into the
container (`/library`), so the originals are never modified, moved, or copied by
the app.

Just drop new photos into this folder (or wherever you point it) and they get
picked up on the next scan. Keep this folder anywhere you already keep photos.