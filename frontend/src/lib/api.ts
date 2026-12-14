const API_BASE = '/api/v1';

function getToken(): string | null {
  try {
    return localStorage.getItem('photobooth_token');
  } catch {
    return null;
  }
}

function getMediaToken(): string | null {
  try {
    return localStorage.getItem('photobooth_media_token');
  } catch {
    return null;
  }
}

export class ApiError extends Error {
  status: number;
  body?: string;

  constructor(status: number, message: string, body?: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.body = body;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const url = `${API_BASE}${path}`;
  const token = getToken();
  const headers: Record<string, string> = {};
  if (!(init?.body instanceof FormData)) {
    headers['Content-Type'] = 'application/json';
  }
  if (token) headers['Authorization'] = `Bearer ${token}`;

  const response = await fetch(url, {
    ...init,
    headers: { ...headers, ...(init?.headers as Record<string, string> || {}) },
  });

  if (!response.ok) {
    const body = await response.text();
    let message = `API error ${response.status}`;
    try {
      const parsed = JSON.parse(body);
      message = parsed.error || parsed.message || message;
    } catch {
      // ignore
    }
    if (response.status === 401 && !path.startsWith('/auth/')) {
      try {
        localStorage.removeItem('photobooth_token');
        localStorage.removeItem('photobooth_media_token');
        localStorage.removeItem('photobooth_user');
      } catch {
        // storage can be unavailable (private mode); the typed error still propagates
      }
    }
    throw new ApiError(response.status, message, body);
  }

  if (response.status === 204 || response.status === 205) {
    return undefined as T;
  }
  const text = await response.text();
  if (!text) {
    return undefined as T;
  }
  return JSON.parse(text) as T;
}

export interface Album {
  id: string;
  title: string;
  description?: string;
  created_at: string;
}

export interface RegisterPayload {
  username: string;
  email: string;
  password: string;
}

export interface LoginPayload {
  username: string;
  password: string;
}

export interface AlbumCreatePayload {
  title: string;
  description?: string;
}

/** A photo as returned by the backend. */
export interface Photo {
  id: string;
  user_id: string;
  album_id: string | null;
  file_path: string;
  metadata: Record<string, any>;
  status?: string;
  is_favorite?: boolean;
  spam_status?: string;
  spam_reason?: string;
  deleted_at?: string | null;
  created_at: string;
  updated_at: string;
}

export interface SpamScanSummary {
  scanned: number;
  spam_count: number;
  newly_flagged: number;
  cleared: number;
  unscanned_faces: number;
}

/** Fetch all albums from the API. */
export async function fetchAlbums(): Promise<Album[]> {
  return request<Album[]>('/albums');
}

/** Create a new album. */
export async function createAlbum(title: string, description?: string): Promise<Album> {
  return request<Album>('/albums', {
    method: 'POST',
    body: JSON.stringify({ title, description }),
  });
}

/** Register a new user. */
export async function registerUser(username: string, email: string, password: string): Promise<RegisterPayload> {
  return request<any>('/auth/register', {
    method: 'POST',
    body: JSON.stringify({ username, email, password }),
  });
}

/** Update an album's title and description. */
export async function updateAlbum(albumId: string, title: string, description: string): Promise<Album> {
  return request<Album>(`/albums/${albumId}`, {
    method: 'PUT',
    body: JSON.stringify({ title, description }),
  });
}

/** Login with username and password, storing both session and scoped media tokens. */
export async function loginUser(username: string, password: string): Promise<void> {
  const res = await request<{ token: string; media_token?: string }>(`/auth/login`, {
    method: 'POST',
    body: JSON.stringify({ username, password }),
  });
  localStorage.setItem('photobooth_token', res.token);
  localStorage.setItem('photobooth_user', username);
  if (res.media_token) {
    localStorage.setItem('photobooth_media_token', res.media_token);
  }
}

/** Fetch a fresh 1h media-only token for <img> URLs. */
export async function refreshMediaToken(): Promise<string> {
  const res = await request<{ media_token: string }>('/auth/media-token');
  if (res.media_token) {
    try {
      localStorage.setItem('photobooth_media_token', res.media_token);
    } catch {
      // ignore storage failure
    }
  }
  return res.media_token;
}


/** Delete an album. */
export async function deleteAlbum(albumId: string): Promise<void> {
  const token = getToken();
  const response = await fetch(`${API_BASE}/albums/${albumId}`, {
    method: 'DELETE',
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (!response.ok) {
    const body = await response.text();
    throw new Error(`API error ${response.status}: ${body}`);
  }
}

/** Fetch all photos in an album. */
export async function fetchPhotos(albumId: string): Promise<Photo[]> {
  return request<Photo[]>(`/albums/${albumId}/photos`);
}

/** Fetch every photo in the user's library across all albums. */
export async function fetchAllPhotos(): Promise<Photo[]> {
  const data = await request<Photo[] | { photos: Photo[] }>('/photos');
  if (Array.isArray(data)) return data;
  return data.photos ?? [];
}

const CHUNKED_UPLOAD_THRESHOLD = 16 * 1024 * 1024; // 16 MB
const DEFAULT_CHUNK_SIZE = 8 * 1024 * 1024; // 8 MB

async function parseErrorResponse(response: Response): Promise<never> {
  const body = await response.text();
  let message = `API error ${response.status}`;
  try {
    const parsed = JSON.parse(body);
    message = parsed.error || parsed.message || message;
  } catch { /* ignore */ }
  if (response.status === 401) {
    try {
      localStorage.removeItem('photobooth_token');
    } catch {
      // ignore
    }
  }
  throw new ApiError(response.status, message, body);
}

/** Upload a photo or video file into an album. Files larger than 16 MB use resumable chunked uploads automatically. */
export async function uploadPhoto(
  albumId: string,
  file: File,
  options?: { onProgress?: (pct: number) => void },
): Promise<{ id: string; url: string }> {
  const token = getToken();
  if (file.size <= CHUNKED_UPLOAD_THRESHOLD) {
    const form = new FormData();
    form.append('file', file);
    const response = await fetch(`${API_BASE}/albums/${albumId}/photos`, {
      method: 'POST',
      headers: token ? { Authorization: `Bearer ${token}` } : {},
      body: form,
    });
    if (!response.ok) return parseErrorResponse(response);
    options?.onProgress?.(100);
    return response.json();
  }

  // Resumable chunked session for large videos / files
  const initResp = await fetch(`${API_BASE}/uploads/sessions`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify({
      album_id: albumId,
      filename: file.name,
      content_type: file.type || 'application/octet-stream',
      total_size: file.size,
    }),
  });
  if (!initResp.ok) return parseErrorResponse(initResp);
  const session = await initResp.json();
  const uploadId: string = session.upload_id;
  const chunkSize: number = session.chunk_size || DEFAULT_CHUNK_SIZE;
  let offset: number = session.uploaded_bytes || 0;

  while (offset < file.size) {
    const end = Math.min(offset + chunkSize, file.size);
    const slice = file.slice(offset, end);
    let attempts = 0;
    while (true) {
      attempts += 1;
      const chunkResp = await fetch(`${API_BASE}/uploads/sessions/${uploadId}?offset=${offset}`, {
        method: 'PATCH',
        headers: token ? { Authorization: `Bearer ${token}` } : {},
        body: slice,
      });
      if (chunkResp.status === 409) {
        const conflict = await chunkResp.json().catch(() => ({}));
        if (typeof conflict.uploaded_bytes === 'number') {
          offset = conflict.uploaded_bytes;
          break;
        }
      }
      if (chunkResp.ok) {
        const updated = await chunkResp.json().catch(() => ({ uploaded_bytes: end }));
        offset = typeof updated.uploaded_bytes === 'number' ? updated.uploaded_bytes : end;
        options?.onProgress?.(Math.min(99, Math.round((offset / file.size) * 100)));
        break;
      }
      if (attempts >= 3) {
        return parseErrorResponse(chunkResp);
      }
      await new Promise((r) => setTimeout(r, 500 * attempts));
    }
  }

  const completeResp = await fetch(`${API_BASE}/uploads/sessions/${uploadId}/complete`, {
    method: 'POST',
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (!completeResp.ok) return parseErrorResponse(completeResp);
  options?.onProgress?.(100);
  return completeResp.json();
}

/** Smart Spam album endpoints */
export async function getSpamAlbum(): Promise<{ album: Album & { virtual?: boolean; count?: number }; photos: Photo[] }> {
  return request('/albums/spam');
}

export async function scanSpamAlbum(): Promise<{ summary: SpamScanSummary; photos: Photo[] }> {
  return request('/albums/spam/scan', { method: 'POST' });
}

export async function markNotSpam(photoIds: string[]): Promise<{ updated: number }> {
  return request('/albums/spam/not-spam', {
    method: 'POST',
    body: JSON.stringify({ photo_ids: photoIds }),
  });
}

export async function moveSpamToTrash(photoIds: string[] = []): Promise<{ trashed: number }> {
  return request('/albums/spam/trash', {
    method: 'POST',
    body: JSON.stringify({ photo_ids: photoIds }),
  });
}

/** Upload files one at a time into an album, then return the album's photos.
 *  Uploading sequentially keeps the request order and lets the server finish
 *  scanning each image before the next one starts. The final Photo objects
 *  come from the album listing (which carries the serving URL in metadata). */
export async function uploadPhotos(albumId: string, files: File[]): Promise<Photo[]> {
  if (files.length === 0) return [];
  for (const file of files) {
    await uploadPhoto(albumId, file);
  }
  return fetchPhotos(albumId);
}

/** Delete a photo (soft-deletes to trash unless permanent=true). */
export async function deletePhoto(photoId: string, permanent = false): Promise<void> {
  const qs = permanent ? '?permanent=true' : '';
  await request<void>(`/photos/${photoId}${qs}`, { method: 'DELETE' });
}

/** Toggle favorite status on a photo. */
export async function toggleFavorite(photoId: string): Promise<{ id: string; is_favorite: boolean }> {
  return request<{ id: string; is_favorite: boolean }>(`/photos/${photoId}/favorite`, { method: 'POST' });
}

/** Fetch all soft-deleted photos in trash. */
export async function fetchTrash(): Promise<Photo[]> {
  return request<Photo[]>('/photos/trash');
}

/** Restore a photo from trash. */
export async function restorePhoto(photoId: string): Promise<void> {
  await request<void>(`/photos/${photoId}/restore`, { method: 'POST' });
}

/** Perform a batch action ("move" | "delete" | "permanent_delete" | "restore" | "favorite" | "unfavorite"). */
export async function batchPhotos(
  action: string,
  photoIds: string[],
  albumId?: string,
): Promise<{ action: string; affected: number }> {
  return request<{ action: string; affected: number }>('/photos/batch', {
    method: 'POST',
    body: JSON.stringify({ action, photo_ids: photoIds, album_id: albumId || undefined }),
  });
}

/** Download selected photos as a ZIP archive. */
export async function downloadPhotosZip(photoIds: string[]): Promise<void> {
  const token = getToken();
  const response = await fetch(`${API_BASE}/photos/download`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify({ photo_ids: photoIds }),
  });
  if (!response.ok) {
    throw new Error(`Download failed (${response.status})`);
  }
  const blob = await response.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = 'photobooth-export.zip';
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

/** Retry AI scene tagging + EXIF extraction on pending/failed photos. */
export async function backfillMetadata(
  asyncMode = false,
  mode?: 'ai' | 'exif',
): Promise<{ photos_processed?: number; status?: string }> {
  const params = new URLSearchParams();
  if (asyncMode) params.set('async', '1');
  if (mode) params.set('mode', mode);
  const qs = params.toString();
  return request(`/photos/metadata/backfill${qs ? `?${qs}` : ''}`, { method: 'POST' });
}

/** Server-side search across photos, tags, people, albums, and dates. */
export async function searchPhotos(params: {
  q?: string;
  personId?: string;
  albumId?: string;
  favorite?: boolean;
  from?: string;
  to?: string;
}): Promise<Photo[]> {
  const qs = new URLSearchParams();
  if (params.q) qs.set('q', params.q);
  if (params.personId) qs.set('person_id', params.personId);
  if (params.albumId) qs.set('album_id', params.albumId);
  if (params.favorite) qs.set('favorite', 'true');
  if (params.from) qs.set('from', params.from);
  if (params.to) qs.set('to', params.to);
  return request<Photo[]>(`/search?${qs.toString()}`);
}

/** Trigger an immediate library scan (202; the scan runs in the background). */
export async function scanLibrary(folder?: string): Promise<{
  job_id?: string;
  status: string;
  root?: string;
  total?: number;
  seen?: number;
  indexed?: number;
  skipped?: number;
  failed?: number;
  already_running?: boolean;
}> {
  return request('/scan', {
    method: 'POST',
    body: folder !== undefined ? JSON.stringify({ folder }) : undefined,
  });
}

/** Fetch current library scan status (active or most recently finished job). */
export async function fetchScanStatus(): Promise<{
  id?: string;
  status: string;
  active?: boolean;
  total?: number;
  seen?: number;
  indexed?: number;
  skipped?: number;
  failed?: number;
  current_folder?: string;
  current_path?: string;
  last_error?: string;
  finished_at?: string;
}> {
  return request('/scan/status');
}

/** Permanently empty all photos in trash. */
export async function emptyTrash(): Promise<{ deleted: number }> {
  return request<{ deleted: number }>('/photos/trash', { method: 'DELETE' });
}

/** Edit user-supplied or client-synced metadata on a photo. */
export async function editPhotoMetadata(
  photoId: string,
  updates: {
    title?: string;
    description?: string;
    tags?: string[];
    place?: string;
    taken_at?: string;
    camera?: string;
    make?: string;
    width?: number;
    height?: number;
    gps?: { lat: number; lng: number; alt?: number; accuracy?: number };
  },
): Promise<Photo> {
  return request<Photo>(`/photos/${photoId}`, {
    method: 'PATCH',
    body: JSON.stringify(updates),
  });
}

/** Save an edited photo image blob back to the library (either as a new copy or replacing the original). */
export async function saveEditedPhoto(
  photoId: string,
  blob: Blob,
  options: { mode?: 'copy' | 'overwrite'; title?: string; filename?: string } = {},
): Promise<Photo> {
  const form = new FormData();
  const ext = blob.type === 'image/png' ? 'png' : blob.type === 'image/webp' ? 'webp' : 'jpg';
  form.append('file', blob, options.filename || `edited.${ext}`);
  form.append('mode', options.mode || 'copy');
  if (options.title) form.append('title', options.title);
  return request<Photo>(`/photos/${photoId}/edited`, {
    method: 'POST',
    body: form,
  });
}

/** Force-retry AI tagging and EXIF extraction for a single photo. */
export async function retryPhotoMetadata(photoId: string): Promise<Photo> {
  return request<Photo>(`/photos/${photoId}/metadata/retry`, { method: 'POST' });
}

/** Build a URL for a photo that works in an <img> tag (uses scoped media token). */
export function photoUrl(photoId: string, size: 'full' | 'thumb' = 'full', version?: string): string {
  const token = getMediaToken();
  const params = new URLSearchParams();
  if (token) params.set('token', token);
  if (size === 'thumb') params.set('size', 'thumb');
  if (version) params.set('v', version);
  const qs = params.toString();
  return `${API_BASE}/photos/${photoId}${qs ? `?${qs}` : ''}`;
}

/** Resolve an authenticated URL for a photo object, keeping share links or tokenized URLs intact. */
export function authPhotoUrl(
  photo: { id?: string; url?: string; metadata?: Record<string, unknown> } | null | undefined,
  size: 'full' | 'thumb' = 'full',
): string {
  if (!photo) return '';
  const editedAt = typeof photo.metadata?.edited_at === 'string' ? photo.metadata.edited_at : undefined;
  if (photo.url && (photo.url.includes('/share/') || photo.url.includes('token='))) {
    return photo.url;
  }
  if (photo.id) return photoUrl(photo.id, size, editedAt);
  return photo.url || '';
}

/** Build a URL for a person's cropped face avatar. */
export function personAvatarUrl(personId: string): string {
  const token = getMediaToken();
  return `${API_BASE}/people/${personId}/avatar${token ? `?token=${encodeURIComponent(token)}` : ''}`;
}

/** Build a URL for a detected face's cropped thumbnail. */
export function faceCropUrl(faceId: string): string {
  const token = getMediaToken();
  return `${API_BASE}/faces/${faceId}/crop${token ? `?token=${encodeURIComponent(token)}` : ''}`;
}

// --- People & tagging ---

export interface Person {
  id: string;
  user_id: string;
  name: string;
  created_at: string;
}

export interface PhotoTag {
  id: string;
  photo_id: string;
  person_id: string;
  user_id: string;
  x?: number;
  y?: number;
  w?: number;
  h?: number;
  created_at: string;
  person?: Person;
  photo_url?: string;
}

export interface PersonPhoto {
  id: string;
  album_id: string | null;
  file_path: string;
  created_at: string;
  url: string;
}

/** Fetch the user's people directory. */
export async function fetchPeople(): Promise<Person[]> {
  return request<Person[]>('/people');
}

/** Create a person in the directory. */
export async function createPerson(name: string): Promise<Person> {
  return request<Person>('/people', {
    method: 'POST',
    body: JSON.stringify({ name }),
  });
}

/** Delete a person (and their tags cascade). */
export async function deletePerson(personId: string): Promise<void> {
  const token = getToken();
  const response = await fetch(`${API_BASE}/people/${personId}`, {
    method: 'DELETE',
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (!response.ok) {
    const body = await response.text();
    throw new Error(`API error ${response.status}: ${body}`);
  }
}

/** Fetch all people tagged on a photo. */
export async function fetchPhotoTags(photoId: string): Promise<PhotoTag[]> {
  const token = getToken();
  const response = await fetch(`${API_BASE}/photos/${photoId}/tags`, {
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (!response.ok) {
    const body = await response.text();
    throw new Error(`API error ${response.status}: ${body}`);
  }
  return response.json();
}

/** Tag a person on a photo, optionally with a normalized bounding box. */
export async function addPhotoTag(photoId: string, personId: string, box?: { x: number; y: number; w: number; h: number }): Promise<PhotoTag> {
  return request<PhotoTag>(`/photos/${photoId}/tags`, {
    method: 'POST',
    body: JSON.stringify({ person_id: personId, ...box }),
  });
}

/** Remove a tag. */
export async function deletePhotoTag(tagId: string): Promise<void> {
  const token = getToken();
  const response = await fetch(`${API_BASE}/tags/${tagId}`, {
    method: 'DELETE',
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (!response.ok) {
    const body = await response.text();
    throw new Error(`API error ${response.status}: ${body}`);
  }
}

// --- Automatic face detection (one-click assign) ---

export interface DetectedFace {
  id: string;
  photo_id: string;
  x: number;
  y: number;
  w: number;
  h: number;
  score?: number;
  person_id?: string;
  person?: { id: string; name: string };
}

/** Fetch auto-detected faces for a photo (identified ones carry person_id). */
export async function fetchDetectedFaces(photoId: string): Promise<DetectedFace[]> {
  const token = getToken();
  const response = await fetch(`${API_BASE}/photos/${photoId}/detected-faces`, {
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (!response.ok) {
    const body = await response.text();
    throw new Error(`API error ${response.status}: ${body}`);
  }
  return response.json();
}

/** Run automatic face detection + matching on a photo. */
export async function autotagPhoto(photoId: string): Promise<{ detections: number; autotagged: number; unidentified: number }> {
  return request(`/photos/${photoId}/autotag`, { method: 'POST' });
}

/** One-click assign: tag a detected face box to a person and enroll it. */
export async function assignDetectedFace(photoId: string, faceId: string, personId: string): Promise<PhotoTag> {
  return request<PhotoTag>(`/photos/${photoId}/detected-faces/${faceId}/assign`, {
    method: 'POST',
    body: JSON.stringify({ person_id: personId }),
  });
}

/** Enroll known faces: upload images of a person; detects and enrolls every
 *  face as a reference, then backfills existing photos. Returns counts. */
export async function enrollFaces(personId: string, files: File[]): Promise<{ faces_enrolled: number; images: number; photos_rescanned: number }> {
  const token = getToken();
  const form = new FormData();
  files.forEach((f) => form.append("files", f));
  const response = await fetch(`${API_BASE}/people/${personId}/enroll`, {
    method: "POST",
    headers: token ? { Authorization: `Bearer ${token}` } : {},
    body: form,
  });
  if (!response.ok) {
    const body = await response.text();
    throw new Error(`API error ${response.status}: ${body}`);
  }
  return response.json();
}

/** Re-run auto-matching on all existing photos. */
export async function backfillPhotos(asyncMode = false): Promise<{ photos_rescanned?: number; status?: string }> {
  return request(`/photos/backfill${asyncMode ? '?async=1' : ''}`, { method: "POST" });
}

/** Fetch all photos a person is tagged in, across all albums. */
export async function fetchPersonPhotos(personId: string): Promise<PersonPhoto[]> {
  return request<PersonPhoto[]>(`/people/${personId}/photos`);
}

/** Rename a person. */
export async function renamePerson(personId: string, name: string): Promise<Person> {
  return request<Person>(`/people/${personId}`, {
    method: 'PATCH',
    body: JSON.stringify({ name }),
  });
}

/** Merge sourceId into targetId. */
export async function mergePeople(sourceId: string, targetId: string): Promise<void> {
  await request<void>('/people/merge', {
    method: 'POST',
    body: JSON.stringify({ source_id: sourceId, target_id: targetId }),
  });
}

export interface FaceCluster {
  id: string;
  count: number;
  sample_face?: DetectedFace;
  faces: DetectedFace[];
}

/** Fetch grouped unidentified face clusters across the library. */
export async function fetchFaceClusters(): Promise<FaceCluster[]> {
  return request<FaceCluster[]>('/people/clusters');
}

/** Assign all face IDs in a cluster to a person (and auto-match other similar faces). */
export async function assignFaceCluster(personId: string, faceIds: string[]): Promise<{ assigned: number; auto_matched?: number }> {
  return request<{ assigned: number; auto_matched?: number }>('/people/clusters/assign', {
    method: 'POST',
    body: JSON.stringify({ person_id: personId, face_ids: faceIds }),
  });
}

/** Match unidentified detected faces across the library against already-named people. */
export async function matchUnidentifiedFaces(): Promise<{ matched: number }> {
  return request<{ matched: number }>('/people/match', {
    method: 'POST',
  });
}

export interface AlbumShare {
  id: string;
  album_id: string;
  token: string;
  created_at: string;
}

/** Create or retrieve a public read-only share link for an album. */
export async function createAlbumShare(albumId: string): Promise<AlbumShare> {
  return request<AlbumShare>(`/albums/${albumId}/share`, { method: 'POST' });
}

/** Revoke share links for an album. */
export async function revokeAlbumShare(albumId: string): Promise<void> {
  await request<void>(`/albums/${albumId}/share`, { method: 'DELETE' });
}

/** Fetch a publicly shared album by share token (no auth required). */
export async function fetchSharedAlbum(token: string): Promise<{ album: Album; photos: Photo[] }> {
  const res = await fetch(`${API_BASE}/share/${encodeURIComponent(token)}`);
  if (!res.ok) throw new ApiError(res.status, 'Shared album not found or expired');
  return res.json();
}

export interface InferenceProviderInfo {
  id: string;
  label: string;
  default_base_url: string;
  default_model: string;
  description: string;
}

export interface AISettings {
  user_id?: string;
  provider: string;
  base_url: string;
  model: string;
  has_api_key?: boolean;
  fallback_providers: string[];
  timeout_seconds: number;
  max_tokens: number;
  updated_at?: string;
}

export interface AISettingsResponse {
  settings: AISettings;
  providers: InferenceProviderInfo[];
}

export interface AIProbeResult {
  ok: boolean;
  provider: string;
  base_url: string;
  models: string[];
  error?: string;
}

/** Fetch user's AI inference settings and supported providers. */
export async function fetchAISettings(): Promise<AISettingsResponse> {
  return request<AISettingsResponse>('/settings/ai');
}

export interface LibraryFolderOption {
  name: string;
  path: string;
  relative_path: string;
  image_count: number;
}

export interface LibrarySettings {
  folder: string;
  resolved_path: string;
  library_root: string;
  folders?: LibraryFolderOption[];
}

/** Fetch the current user's configured library folder and available subfolders. */
export async function fetchLibrarySettings(): Promise<LibrarySettings> {
  return request<LibrarySettings>('/settings/library');
}

/** Validate and save the current user's library folder preference. */
export async function updateLibrarySettings(folder: string): Promise<LibrarySettings> {
  return request<LibrarySettings>('/settings/library', {
    method: 'PUT',
    body: JSON.stringify({ folder }),
  });
}

/** Save user's AI inference settings. */
export async function updateAISettings(payload: {
  provider: string;
  base_url: string;
  model: string;
  api_key?: string;
  clear_api_key?: boolean;
  fallback_providers?: string[];
  timeout_seconds?: number;
  max_tokens?: number;
}): Promise<AISettingsResponse> {
  return request<AISettingsResponse>('/settings/ai', {
    method: 'PUT',
    body: JSON.stringify(payload),
  });
}

/** Probe an inference server and list detected models. */
export async function testAIConnection(payload: {
  provider: string;
  base_url: string;
  api_key?: string;
}): Promise<AIProbeResult> {
  return request<AIProbeResult>('/settings/ai/test', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

export interface MemoryVideo {
  id: string;
  user_id: string;
  title: string;
  subtitle: string;
  theme: string;
  source_type: string;
  source_id: string;
  photo_ids: string[];
  cover_photo_id?: string | null;
  duration_seconds: number;
  video_url?: string;
  status: 'queued' | 'rendering' | 'completed' | 'failed';
  error_message?: string;
  created_at: string;
}

export interface MemorySuggestion {
  key: string;
  title: string;
  subtitle: string;
  source_type: string;
  source_id: string;
  photo_count: number;
  cover_photo_id: string;
  photo_ids: string[];
  default_theme: string;
}

/** Fetch auto-curated memory video suggestions. */
export async function fetchMemorySuggestions(): Promise<MemorySuggestion[]> {
  return request<MemorySuggestion[]>('/memories/suggestions');
}

/** List all generated memory videos. */
export async function fetchMemories(): Promise<MemoryVideo[]> {
  return request<MemoryVideo[]>('/memories');
}

/** Create & render a memory highlight video. */
export async function createMemoryVideo(payload: {
  title?: string;
  subtitle?: string;
  prompt?: string;
  theme?: string;
  source_type?: string;
  source_id?: string;
  photo_ids?: string[];
  seconds_per_photo?: number;
}): Promise<MemoryVideo> {
  return request<MemoryVideo>('/memories', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

/** Auto-curate and start rendering up to 3 top memory videos. */
export async function autoGenerateMemories(): Promise<MemoryVideo[]> {
  return request<MemoryVideo[]>('/memories/auto', { method: 'POST' });
}

/** Delete a generated memory video. */
export async function deleteMemoryVideo(id: string): Promise<void> {
  await request<void>(`/memories/${id}`, { method: 'DELETE' });
}

/** Build an authenticated URL for streaming/downloading a rendered memory MP4. */
export function memoryVideoUrl(memoryId: string): string {
  const token = getMediaToken();
  return `${API_BASE}/memories/${memoryId}/video${token ? `?token=${encodeURIComponent(token)}` : ''}`;
}

export interface Family {
  id: string;
  user_id?: string;
  name: string;
  description?: string;
  member_ids?: string[];
  members?: Person[];
  created_at: string;
  updated_at: string;
}

export interface FamilyDetailResponse {
  family: Family;
  photos: Photo[];
}

/** List all families and their members for the current user. */
export async function fetchFamilies(): Promise<Family[]> {
  return request<Family[]>('/families');
}

/** Create a new family with optional initial member person IDs. */
export async function createFamily(payload: {
  name: string;
  description?: string;
  person_ids?: string[];
}): Promise<Family> {
  return request<Family>('/families', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

/** Fetch a family along with all photos containing any tagged member of the family. */
export async function fetchFamilyDetail(familyId: string): Promise<FamilyDetailResponse> {
  return request<FamilyDetailResponse>(`/families/${familyId}`);
}

/** Fetch all photos containing any tagged member of the family. */
export async function fetchFamilyPhotos(familyId: string): Promise<Photo[]> {
  return request<Photo[]>(`/families/${familyId}/photos`);
}

/** Delete a family by ID. */
export async function deleteFamily(familyId: string): Promise<void> {
  await request<void>(`/families/${familyId}`, { method: 'DELETE' });
}

/** Add an existing person to a family. */
export async function addFamilyMember(familyId: string, personId: string): Promise<Family> {
  return request<Family>(`/families/${familyId}/members`, {
    method: 'POST',
    body: JSON.stringify({ person_id: personId }),
  });
}

/** Remove a person from a family. */
export async function removeFamilyMember(familyId: string, personId: string): Promise<Family> {
  return request<Family>(`/families/${familyId}/members/${personId}`, {
    method: 'DELETE',
  });
}

export interface FamilyGroup {
  id: string;
  user_id?: string;
  name: string;
  description?: string;
  family_ids?: string[];
  families?: Family[];
  created_at: string;
  updated_at: string;
}

export interface FamilyGroupDetailResponse {
  group: FamilyGroup;
  photos: Photo[];
}

/** List all family groups and their member families for the current user. */
export async function fetchFamilyGroups(): Promise<FamilyGroup[]> {
  return request<FamilyGroup[]>('/family-groups');
}

/** Create a new family group with optional initial family IDs. */
export async function createFamilyGroup(payload: {
  name: string;
  description?: string;
  family_ids?: string[];
}): Promise<FamilyGroup> {
  return request<FamilyGroup>('/family-groups', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

/** Fetch a family group along with all photos across all families in the group. */
export async function fetchFamilyGroupDetail(groupId: string): Promise<FamilyGroupDetailResponse> {
  return request<FamilyGroupDetailResponse>(`/family-groups/${groupId}`);
}

/** Fetch all photos across all families in the group. */
export async function fetchFamilyGroupPhotos(groupId: string): Promise<Photo[]> {
  return request<Photo[]>(`/family-groups/${groupId}/photos`);
}

/** Delete a family group by ID. */
export async function deleteFamilyGroup(groupId: string): Promise<void> {
  await request<void>(`/family-groups/${groupId}`, { method: 'DELETE' });
}

/** Add an existing family to a family group. */
export async function addFamilyToGroup(groupId: string, familyId: string): Promise<FamilyGroup> {
  return request<FamilyGroup>(`/family-groups/${groupId}/families`, {
    method: 'POST',
    body: JSON.stringify({ family_id: familyId }),
  });
}

/** Remove a family from a family group. */
export async function removeFamilyFromGroup(groupId: string, familyId: string): Promise<FamilyGroup> {
  return request<FamilyGroup>(`/family-groups/${groupId}/families/${familyId}`, {
    method: 'DELETE',
  });
}

export interface DuplicateItem {
  photo_id: string;
  album_id?: string;
  album_title?: string;
  filename: string;
  file_path: string;
  media_type: string;
  is_favorite?: boolean;
  created_at: string;
  thumb_url: string;
}

export interface DuplicateGroup {
  file_hash: string;
  keep: DuplicateItem;
  duplicates: DuplicateItem[];
}

export interface DuplicateScanReport {
  total_photos_scanned: number;
  duplicate_groups: number;
  redundant_count: number;
  groups: DuplicateGroup[];
}

export interface OrganizeRequest {
  mode: 'place' | 'month' | 'place_month';
  source_album_id?: string | null;
  move_files?: boolean;
  prune_empty_albums?: boolean;
}

export interface OrganizeAlbumStat {
  album_id?: string;
  title: string;
  created: boolean;
  migrated_count: number;
}

export interface OrganizeResult {
  mode: string;
  dry_run: boolean;
  albums_created: number;
  albums: OrganizeAlbumStat[];
  photos_migrated: number;
  files_moved: number;
  skipped: number;
  pruned_albums: number;
}

/** Scan active user library for exact duplicate photos/videos. */
export async function scanDuplicates(): Promise<DuplicateScanReport> {
  return request<DuplicateScanReport>('/photos/duplicates/scan', { method: 'POST' });
}

/** Move redundant duplicate copies (or specified IDs) to Trash, keeping one copy per group. */
export async function trashDuplicates(photoIds: string[] = []): Promise<{ trashed: number }> {
  return request<{ trashed: number }>('/photos/duplicates/trash', {
    method: 'POST',
    body: JSON.stringify({ photo_ids: photoIds }),
  });
}

/** Preview which albums would be created and how many photos would migrate. */
export async function previewOrganize(payload: OrganizeRequest): Promise<OrganizeResult> {
  return request<OrganizeResult>('/albums/organize/preview', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

/** Create new albums by Place or Timeline Month and migrate photos into them. */
export async function runOrganize(payload: OrganizeRequest): Promise<OrganizeResult> {
  return request<OrganizeResult>('/albums/organize', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

export interface Trip {
  id: string;
  user_id: string;
  title: string;
  description: string;
  start_date: string;
  end_date: string;
  album_id?: string | null;
  photo_count: number;
  cover_photo_id?: string | null;
  created_at: string;
  updated_at: string;
}

export interface TripRequest {
  title?: string;
  description?: string;
  start_date: string;
  end_date?: string;
  move_files?: boolean;
}

export interface TripPreview {
  title: string;
  start_date: string;
  end_date: string;
  matching_count: number;
}

export interface TripSyncResult {
  trip: Trip;
  album: Album;
  photos_migrated: number;
  files_moved: number;
}

export async function fetchTrips(): Promise<Trip[]> {
  return request<Trip[]>('/trips');
}

export async function previewTrip(payload: TripRequest): Promise<TripPreview> {
  return request<TripPreview>('/trips/preview', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

export async function createTrip(payload: TripRequest): Promise<TripSyncResult> {
  return request<TripSyncResult>('/trips', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

export async function syncTrip(tripId: string): Promise<TripSyncResult> {
  return request<TripSyncResult>(`/trips/${tripId}/sync`, { method: 'POST' });
}

export async function deleteTrip(tripId: string, deleteAlbum = false): Promise<void> {
  await request<void>(`/trips/${tripId}${deleteAlbum ? '?delete_album=true' : ''}`, { method: 'DELETE' });
}

/** Logout, revoke active token server-side, and clear stored tokens. */
export function logoutUser(): void {
  const token = getToken();
  if (token) {
    fetch(`${API_BASE}/auth/logout`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }).catch(() => {});
  }
  localStorage.removeItem('photobooth_token');
  localStorage.removeItem('photobooth_media_token');
}
