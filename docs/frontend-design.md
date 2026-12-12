# Frontend Technical Design: OpenPhoto Gallery

## 1. Overview
The frontend provides a multi-modal viewing experience for user photos, supporting a Masonry Gallery, a Chronological Timeline, and a Geographic Map View.

## 2. Tech Stack
- **Framework:** React (Vite-based)
- **Styling:** Tailwind CSS
- **State Management:** Zustand (lightweight, global state for view mode/filters)
- **Data Fetching:** TanStack Query (React Query)
- **Map Component:** Leaflet (via `react-leaflet`)
- **Masonry Layout:** `react-masonry-css`

## 3. View Specifications

### 3.1 Masonry Gallery
- **Purpose:** General browsing of photos.
- **Behavior:** Responsive grid where items maintain their aspect ratio.
- **Features:** Hover states, quick-view modal, basic filtering (date, location, tag).

### 3.2 Timeline View
- **Purpose:** Viewing history of media.
- **Behavior:** Vertical scrollable feed with date headers.
- **Features:** Milestone markers, "Jump to Date" navigation.

### 3.3 Map View
- **Purpose:** Geographic discovery.
- **Behavior:** Interactive map with clusters for high-density areas.
- **Features:** Custom markers (photo thumbnails on hover), location filtering.

## 4. Lazy Loading & Image Strategy
- **Strategy:** Intersection Observer based lazy-loading.
- **Optimization:**
    - **LQIP (Low-Quality Image Placeholders):** Serve a 20px blur-up image initially.
    - **Dynamic Resizing:** Request specific dimensions from the backend/MinIO via query params.
    - **Prefetching:** Prefetch the next 5 images in the current viewport.
- **Component:** Custom `<LazyImage />` component.

## 5. Component Architecture
- `Layout`: Wrapper for Navigation and Sidebar.
- `ViewSwitcher`: Toggle between Gallery, Timeline, and Map.
- `Feed`: Generic container for the three view types.
- `MediaCard`: Common UI for photo metadata.
