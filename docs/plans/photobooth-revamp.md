# Photobooth Revamp — Plan

## Goal
Replace the legacy React gallery with the approved editorial prototype experience, wired to the real Go API. Add the missing product surfaces (home, album detail, search, person detail, places) without fake data.

## Stack correction (authoritative)
- Frontend: **React 18 + Vite + JSX**, not Vue. `frontend/src/App.jsx` is the real monolith; `components/`, `mockApi.ts`, `MockData.js`, `store/`, `types/` are legacy/dead.
- Backend: Go module at `api/` (`go.mod` there), Postgres, filesystem storage, Redis/ai-worker optional.
- Build: `cd frontend && npm run build` (`tsc -b && vite build`).
- Prototype: `docs/design/photobooth-prototype.html` (approved UI).

## Design system
- Tokens: paper `#f7f4ef`, paper-2 `#efe9de`, surface `#fff`, ink `#1c1a17`, ink-2 `#4b473f`, ink-3 `#817a6d`, line `#e6dfd4`, red `#ff385c`, red-deep `#e02b50`, red-soft `#ffe9ed`.
- Type: Fraunces (display, weight 400–420), DM Sans (UI). System fallbacks.
- Layout: fixed 240px sidebar → 78px ≤980px; sticky 74px topbar; max 1500px view; 34px page padding desktop.
- Components: album cards (3-up, featured spans 2), masonry moments (4→3→2 columns), dark review band, people grid (4→3→2), person hero, timeline rows, full-screen `.viewer` (stage + 372px side panel), modals, toast.
- A11y: WCAG AA contrast, visible focus, 44px targets, Esc/focus trap in modal/viewer, labels, reduced motion, no color-only meaning.

## Data / API
- Frontend real client: `src/lib/api.ts` (Bearer token, `/api/v1`, `photobooth_token`).
- New endpoint: `GET /api/v1/photos` → all user photos across albums with `url`; backend uses existing `ListPhotosByUser`.
- Existing: `/albums`, `/albums/:id/photos`, `/people`, `/people/:id/photos`, `/photos/:id/tags`, `/photos/:id/detected-faces`, `/photos/:id/autotag`, `/photos/:id/detected-faces/:faceId/assign`, `/photos/backfill`, `/people/:id/enroll`, upload multipart.
- No mock data in the app. Loading/empty/error states required. 401 → clear token → auth.

## File ownership (parallel work)
- Foundations agent: `design.css`, `index.html`, `lib/api.ts`, `state/library.jsx`, `components/ui/*`.
- Views agent: `views/*`, `components/{AlbumCard,MomentCard,PersonCard,Lightbox,UploadModal,NewAlbumModal,NewPersonModal,FacePicker}.jsx`.
- Backend agent: `api/internal/handler/photos.go`, `api/internal/service/photo_service.go`, `api/cmd/main.go` route.
- Integration (lead): `App.jsx`, `main.jsx`, final build/QA.

## Acceptance
- `npm run build` passes.
- App boots logged-in, renders Home with real data, navigates all views, opens Lightbox, tags/removes faces, uploads (real API), search filters.
- Desktop 1440 and mobile 390: no horizontal overflow, images load, controls reachable.
- Backend `go build`, `go vet`, `go test` pass; `/api/v1/photos` returns 200/401 correctly.