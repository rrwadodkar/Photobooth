import React, {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import {
  ApiError,
  createAlbum as createAlbumRequest,
  createPerson as createPersonRequest,
  fetchAISettings,
  fetchAllPhotos,
  fetchAlbums,
  fetchFamilies,
  fetchFamilyGroups,
  fetchPeople,
  fetchPersonPhotos,
  fetchPhotos,
  fetchScanStatus,
  personAvatarUrl,
  photoUrl,
  refreshMediaToken,
  toggleFavorite as toggleFavoriteRequest,
  uploadPhotos as uploadPhotosRequest,
} from '../lib/api';

const TOKEN_KEY = 'photobooth_token';
const LibraryContext = createContext(null);

function isUnauthorized(error) {
  return error instanceof ApiError && error.status === 401;
}

function clearToken() {
  try {
    localStorage.removeItem(TOKEN_KEY);
    localStorage.removeItem('photobooth_media_token');
    localStorage.removeItem('photobooth_user');
  } catch {
    // Storage can be unavailable (private mode); the error still propagates.
  }
}

function unauthorizedError() {
  return new ApiError(401, 'Your session has expired. Please sign in again.');
}

function dedupePhotos(list) {
  const byId = new Map();
  for (const photo of list) {
    if (photo && photo.id) byId.set(photo.id, photo);
  }
  return Array.from(byId.values());
}

/** The person-photos endpoint returns a bare serving path; rewrite it with the
 *  session token so an <img> tag can load it (the photo route accepts ?token=). */
function withAuthenticatedUrl(photo) {
  if (photo?.url?.startsWith('/api/v1/photos/')) {
    return { ...photo, url: photoUrl(photo.id) };
  }
  return photo;
}

function initialsFor(name) {
  const parts = (name || '').trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return '?';
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
  return `${parts[0][0]}${parts[parts.length - 1][0]}`.toUpperCase();
}

/** Deterministic, non-photo avatar built from a person's name. */
function initialsAvatar(name) {
  const initials = initialsFor(name);
  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" width="160" height="160">` +
    `<rect width="160" height="160" rx="80" fill="#efe9de"/>` +
    `<text x="80" y="80" dy=".36em" text-anchor="middle" font-family="DM Sans, sans-serif" ` +
    `font-size="58" font-weight="600" fill="#1c1a17">${initials}</text></svg>`;
  return `data:image/svg+xml;charset=UTF-8,${encodeURIComponent(svg)}`;
}

export const TAG_PHOTO_LIMIT_STORAGE_KEY = 'photobooth_tags_photo_limit';
export const DEFAULT_TAG_PHOTO_LIMIT = 50;

function readInitialTagPhotoLimit() {
  try {
    const raw = localStorage.getItem(TAG_PHOTO_LIMIT_STORAGE_KEY);
    if (raw === null) return DEFAULT_TAG_PHOTO_LIMIT;
    const n = Number(raw);
    if (Number.isFinite(n) && n >= 1) return Math.min(5000, Math.floor(n));
  } catch {
    // ignore storage failures
  }
  return DEFAULT_TAG_PHOTO_LIMIT;
}

export function LibraryProvider({ children }) {
  const [albums, setAlbums] = useState([]);
  const [photos, setPhotos] = useState([]);
  const [people, setPeople] = useState([]);
  const [families, setFamilies] = useState([]);
  const [familyGroups, setFamilyGroups] = useState([]);
  const [maxTagsLimit, setMaxTagsLimit] = useState(25);
  const [tagPhotoLimit, setTagPhotoLimitState] = useState(readInitialTagPhotoLimit);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(null);

  const setTagPhotoLimit = useCallback((nextValue) => {
    const parsed = parseInt(String(nextValue), 10);
    const resolved = Number.isFinite(parsed) && parsed >= 1 ? Math.min(5000, parsed) : DEFAULT_TAG_PHOTO_LIMIT;
    setTagPhotoLimitState(resolved);
    try {
      localStorage.setItem(TAG_PHOTO_LIMIT_STORAGE_KEY, String(resolved));
    } catch {
      // ignore storage failures
    }
    return resolved;
  }, []);

  const requestRef = useRef(0);
  const personPhotoCache = useRef(new Map());

  const loadPeople = useCallback(async () => {
    const list = await fetchPeople();
    setPeople(list);
    return list;
  }, []);

  const refreshFamilies = useCallback(async () => {
    const list = await fetchFamilies().catch(() => []);
    setFamilies(Array.isArray(list) ? list : []);
    return Array.isArray(list) ? list : [];
  }, []);

  const refreshFamilyGroups = useCallback(async () => {
    const list = await fetchFamilyGroups().catch(() => []);
    setFamilyGroups(Array.isArray(list) ? list : []);
    return Array.isArray(list) ? list : [];
  }, []);

  // Fallback for deployments without GET /photos: fetch each album in parallel.
  const loadPhotosPerAlbum = useCallback(async (albumsData) => {
    const results = await Promise.allSettled(albumsData.map((album) => fetchPhotos(album.id)));
    const merged = [];
    results.forEach((result, index) => {
      if (result.status !== 'fulfilled' || !Array.isArray(result.value)) return;
      merged.push(
        ...result.value.map((photo) => ({
          ...photo,
          album_id: photo.album_id ?? albumsData[index].id,
        })),
      );
    });

    const unique = dedupePhotos(merged);
    if (unique.length === 0 && albumsData.length > 0) {
      const failure = results.find((result) => result.status === 'rejected');
      if (failure) throw failure.reason;
    }
    return unique;
  }, []);

  const scanRevisionRef = useRef(null);
  const scanWasActiveRef = useRef(false);

  const refresh = useCallback(async ({ silent = false } = {}) => {
    const requestId = ++requestRef.current;
    personPhotoCache.current.clear();
    if (!silent) {
      setLoading(true);
      setError(null);
    }

    try {
      fetchScanStatus()
        .then((st) => {
          if (typeof st?.revision === 'number') {
            scanRevisionRef.current = st.revision;
          }
          scanWasActiveRef.current = Boolean(st?.active);
        })
        .catch(() => {});
      const [, albumsData, peopleData, familiesData, groupsData, aiCfg] = await Promise.all([
        refreshMediaToken().catch(() => {}),
        fetchAlbums(),
        fetchPeople(),
        fetchFamilies().catch(() => []),
        fetchFamilyGroups().catch(() => []),
        fetchAISettings().catch(() => null),
      ]);
      if (requestId !== requestRef.current) return;

      setAlbums(albumsData);
      setPeople(peopleData);
      setFamilies(Array.isArray(familiesData) ? familiesData : []);
      setFamilyGroups(Array.isArray(groupsData) ? groupsData : []);
      if (typeof aiCfg?.settings?.max_tags_limit === 'number') {
        setMaxTagsLimit(aiCfg.settings.max_tags_limit);
      }

      let photosData;
      try {
        photosData = await fetchAllPhotos();
      } catch (error) {
        if (isUnauthorized(error)) throw error;
        // The library endpoint is new; fall back to per-album reads.
        photosData = await loadPhotosPerAlbum(albumsData);
      }
      if (requestId !== requestRef.current) return;

      setPhotos(dedupePhotos(photosData));
    } catch (error) {
      if (isUnauthorized(error)) {
        clearToken();
        const typed = unauthorizedError();
        if (requestId === requestRef.current) setError(typed);
        throw typed;
      }
      if (!silent) {
        const normalized = error instanceof Error ? error : new Error('Failed to load library');
        if (requestId === requestRef.current) setError(normalized);
        throw normalized;
      }
    } finally {
      if (!silent && requestId === requestRef.current) setLoading(false);
    }
  }, [loadPhotosPerAlbum]);

  useEffect(() => {
    // refresh() surfaces failures through the error state; swallowing the
    // promise here keeps the initial load from producing unhandled rejections.
    refresh().catch(() => {});
  }, [refresh]);

  // Auto-refresh silently when the server's file watcher indexes new folders/files.
  useEffect(() => {
    let cancelled = false;
    const checkWatcherRevision = async () => {
      if (cancelled || document.visibilityState === 'hidden') return;
      try {
        const st = await fetchScanStatus();
        if (cancelled || !st) return;
        const wasActive = scanWasActiveRef.current;
        scanWasActiveRef.current = Boolean(st.active);
        if (typeof st.revision === 'number' && scanRevisionRef.current === null) {
          scanRevisionRef.current = st.revision;
          return;
        }
        const revisionChanged =
          typeof st.revision === 'number' && st.revision !== scanRevisionRef.current;
        const scanJustIndexed = wasActive && !st.active && (st.indexed ?? 0) > 0;
        if (revisionChanged || scanJustIndexed) {
          if (typeof st.revision === 'number') {
            scanRevisionRef.current = st.revision;
          }
          refresh({ silent: true }).catch(() => {});
        }
      } catch {
        // Ignore transient network/auth errors during background check.
      }
    };

    const timer = window.setInterval(checkWatcherRevision, 4500);
    const onVisible = () => {
      if (document.visibilityState !== 'hidden') {
        checkWatcherRevision();
      }
    };
    window.addEventListener('focus', onVisible);
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
      window.removeEventListener('focus', onVisible);
      document.removeEventListener('visibilitychange', onVisible);
    };
  }, [refresh]);

  // Poll gently while any photos are still running background AI/EXIF processing.
  const hasPendingProcessing = useMemo(
    () => photos.some((p) => p?.status === 'pending' || p?.status === 'processing'),
    [photos],
  );
  useEffect(() => {
    if (!hasPendingProcessing) return undefined;
    const timer = window.setTimeout(() => {
      fetchAllPhotos()
        .then((next) => {
          if (Array.isArray(next)) setPhotos(dedupePhotos(next));
        })
        .catch(() => {});
    }, 4500);
    return () => window.clearTimeout(timer);
  }, [hasPendingProcessing, photos]);

  const refreshPeople = useCallback(async () => {
    try {
      const list = await loadPeople();
      return list;
    } catch (error) {
      if (isUnauthorized(error)) {
        clearToken();
        throw unauthorizedError();
      }
      throw error;
    }
  }, [loadPeople]);

  const photosForAlbum = useCallback(
    (albumId) => photos.filter((photo) => photo.album_id === albumId),
    [photos],
  );

  // /people/{id}/photos is the authoritative person→photo index. It is
  // cached because the all-photos endpoint does not carry person tags.
  const photosForPerson = useCallback(async (personId) => {
    if (personPhotoCache.current.has(personId)) {
      return personPhotoCache.current.get(personId);
    }
    const list = await fetchPersonPhotos(personId);
    const authenticated = list.map(withAuthenticatedUrl);
    personPhotoCache.current.set(personId, authenticated);
    return authenticated;
  }, []);

  const coverForAlbum = useCallback(
    (albumId) => {
      const cover = photos.find((photo) => photo.album_id === albumId);
      return cover ? photoUrl(cover.id, 'thumb') : null;
    },
    [photos],
  );

  const toggleFavorite = useCallback(async (photoId) => {
    const res = await toggleFavoriteRequest(photoId);
    setPhotos((prev) =>
      prev.map((p) => (p.id === photoId ? { ...p, is_favorite: Boolean(res?.is_favorite) } : p)),
    );
    return Boolean(res?.is_favorite);
  }, []);

  const avatarForPerson = useCallback(
    (personId) => {
      const person = people.find((entry) => entry.id === personId);
      if (!person) return null;
      return person.photo_url || person.avatar_url || personAvatarUrl(person.id);
    },
    [people],
  );

  const createAlbum = useCallback(async (title, description) => {
    try {
      const album = await createAlbumRequest(title, description);
      setAlbums((previous) => [album, ...previous]);
      return album;
    } catch (error) {
      if (isUnauthorized(error)) {
        clearToken();
        throw unauthorizedError();
      }
      throw error;
    }
  }, []);

  const createPerson = useCallback(async (name) => {
    try {
      const person = await createPersonRequest(name);
      setPeople((previous) => [...previous, person]);
      return person;
    } catch (error) {
      if (isUnauthorized(error)) {
        clearToken();
        throw unauthorizedError();
      }
      throw error;
    }
  }, []);

  const uploadPhotos = useCallback(async (albumId, files) => {
    try {
      const uploaded = await uploadPhotosRequest(albumId, files);
      setPhotos((previous) => {
        const byId = new Map(previous.map((photo) => [photo.id, photo]));
        for (const photo of uploaded) byId.set(photo.id, photo);
        return Array.from(byId.values());
      });
      return uploaded;
    } catch (error) {
      if (isUnauthorized(error)) {
        clearToken();
        throw unauthorizedError();
      }
      throw error;
    }
  }, []);

  const value = useMemo(
    () => ({
      albums,
      photos,
      people,
      families,
      familyGroups,
      maxTagsLimit,
      setMaxTagsLimit,
      tagPhotoLimit,
      setTagPhotoLimit,
      loading,
      error,
      refresh,
      photosForAlbum,
      photosForPerson,
      coverForAlbum,
      avatarForPerson,
      createAlbum,
      createPerson,
      uploadPhotos,
      refreshPeople,
      refreshFamilies,
      refreshFamilyGroups,
      toggleFavorite,
    }),
    [
      albums,
      photos,
      people,
      families,
      familyGroups,
      maxTagsLimit,
      tagPhotoLimit,
      setTagPhotoLimit,
      loading,
      error,
      refresh,
      photosForAlbum,
      photosForPerson,
      coverForAlbum,
      avatarForPerson,
      createAlbum,
      createPerson,
      uploadPhotos,
      refreshPeople,
      refreshFamilies,
      refreshFamilyGroups,
      toggleFavorite,
    ],
  );

  return <LibraryContext.Provider value={value}>{children}</LibraryContext.Provider>;
}

export function useLibrary() {
  const context = useContext(LibraryContext);
  if (!context) {
    throw new Error('useLibrary must be used within a LibraryProvider');
  }
  return context;
}

export default LibraryProvider;