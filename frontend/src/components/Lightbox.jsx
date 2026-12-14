import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Icon } from './ui/Icon';
import { Avatar } from './ui/Avatar';
import { Modal } from './ui/Modal';
import { FacePicker } from './FacePicker';
import PhotoEditor from './PhotoEditor';
import {
  addPhotoTag,
  assignDetectedFace,
  authPhotoUrl,
  autotagPhoto,
  deletePhoto,
  deletePhotoTag,
  editPhotoMetadata,
  faceCropUrl,
  fetchDetectedFaces,
  fetchPhotoTags,
  personAvatarUrl,
  retryPhotoMetadata,
  toggleFavorite,
} from '../lib/api';

const fmtDate = (value) => {
  if (!value) return '';
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleDateString(undefined, {
    year: 'numeric', month: 'short', day: 'numeric',
  });
};

const metaString = (meta, ...keys) => {
  for (const key of keys) {
    const value = meta?.[key];
    if (typeof value === 'string' && value.trim()) return value.trim();
    if (typeof value === 'number' && Number.isFinite(value)) return String(value);
  }
  return '';
};

const metaList = (meta, ...keys) => {
  for (const key of keys) {
    const value = meta?.[key];
    if (Array.isArray(value) && value.length) return value.map(String).join(', ');
  }
  return '';
};

const coordinateText = (meta) => {
  const gps = meta?.gps || meta?.location?.gps || null;
  const lat = gps?.lat ?? meta?.lat ?? meta?.latitude;
  const lng = gps?.lng ?? gps?.lon ?? gps?.longitude ?? meta?.lng ?? meta?.longitude;
  if (typeof lat === 'number' && typeof lng === 'number' && Number.isFinite(lat) && Number.isFinite(lng)) {
    return `${lat.toFixed(4)}, ${lng.toFixed(4)}`;
  }
  return '';
};

const locationText = (photo) => {
  const meta = photo?.metadata || {};
  const candidate = photo?.place
    || meta.place
    || meta.location?.address
    || meta.location_name
    || (typeof meta.location === 'string' ? meta.location : meta.location?.name);
  return typeof candidate === 'string' ? candidate : '';
};

/**
 * Lightbox — full-screen .viewer with a stage and 372px side panel.
 *
 * Props:
 *   photos    array of photo items (API Photo objects or shaped items)
 *   index     currently selected index (controlled when the parent keeps it in sync)
 *   onClose   () => void
 *   onNavigate(index) => void
 *   onChanged(photoId) => void  — call after tags/faces change so the parent refreshes
 *   people    people directory for chips, identify, and create-new
 *   onOpenAlbum?(albumId, albumTitle) => void
 */
export default function Lightbox({
  photos = [],
  index = 0,
  onClose,
  onNavigate,
  onChanged,
  people = [],
  onOpenAlbum,
}) {
  const items = useMemo(() => (Array.isArray(photos) ? photos : []), [photos]);
  const safeIndex = items.length === 0
    ? 0
    : Math.min(Math.max(Number.isFinite(index) ? index : 0, 0), items.length - 1);
  const photo = items[safeIndex];
  const [tags, setTags] = useState([]);
  const [faces, setFaces] = useState([]);
  const [selectedFace, setSelectedFace] = useState(null);
  const [showFaceBoxes, setShowFaceBoxes] = useState(true);
  const [detectSummary, setDetectSummary] = useState('');
  const [pickerOpen, setPickerOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState('');
  const [favOverride, setFavOverride] = useState({});
  const [editingMeta, setEditingMeta] = useState(false);
  const [metaDraft, setMetaDraft] = useState({ title: '', description: '', place: '', tags: '' });
  const [metaSaving, setMetaSaving] = useState(false);
  const [retryingAi, setRetryingAi] = useState(false);
  const [studioOpen, setStudioOpen] = useState(false);
  const studioOpenRef = useRef(false);
  studioOpenRef.current = studioOpen;
  const viewerRef = useRef(null);
  const internalIndexRef = useRef(safeIndex);
  const onCloseRef = useRef(onClose);
  const onNavigateRef = useRef(onNavigate);

  const [internalIndex, setInternalIndex] = useState(safeIndex);
  useEffect(() => {
    setInternalIndex(safeIndex);
    internalIndexRef.current = safeIndex;
  }, [safeIndex]);

  const go = useCallback((delta) => {
    if (items.length === 0) return;
    const next = (internalIndexRef.current + delta + items.length) % items.length;
    internalIndexRef.current = next;
    setInternalIndex(next);
    onNavigateRef.current?.(next);
  }, [items.length]);

  const goRef = useRef(go);
  goRef.current = go;

  const load = useCallback(async () => {
    if (!photo?.id) return;
    try {
      const [nextTags, nextFaces] = await Promise.all([
        fetchPhotoTags(photo.id).catch(() => []),
        fetchDetectedFaces(photo.id).catch(() => []),
      ]);
      setTags(Array.isArray(nextTags) ? nextTags : []);
      setFaces(Array.isArray(nextFaces) ? nextFaces : []);
    } catch {
      setTags([]);
      setFaces([]);
    }
  }, [photo?.id]);

  useEffect(() => {
    if (!photo?.id) return;
    let cancelled = false;
    setSelectedFace(null);
    setDetectSummary('');
    setPickerOpen(false);
    setEditingMeta(false);
    setError('');
    setBusy(false);
    Promise.all([
      fetchPhotoTags(photo.id).catch(() => []),
      fetchDetectedFaces(photo.id).catch(() => []),
    ]).then(([nextTags, nextFaces]) => {
      if (cancelled) return;
      setTags(Array.isArray(nextTags) ? nextTags : []);
      setFaces(Array.isArray(nextFaces) ? nextFaces : []);
    });
    return () => { cancelled = true; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [photo?.id]);

  useEffect(() => {
    if (!photo) return undefined;
    const previouslyFocused = document.activeElement;
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';

    const focusables = () => Array.from(
      viewerRef.current?.querySelectorAll(
        'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
      ) || []
    ).filter((el) => el.offsetParent !== null);

    const timer = window.setTimeout(() => {
      const first = focusables()[0];
      (first || viewerRef.current)?.focus?.();
    }, 30);

    const onKeyDown = (event) => {
      if (studioOpenRef.current) return;
      if (event.key === 'Escape') {
        event.preventDefault();
        event.stopPropagation();
        onCloseRef.current?.();
        return;
      }
      if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
        const tag = document.activeElement?.tagName;
        if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return;
        event.preventDefault();
        goRef.current(event.key === 'ArrowRight' ? 1 : -1);
        return;
      }
      if (event.key === 'Tab') {
        const list = focusables();
        if (list.length === 0) return;
        const firstEl = list[0];
        const lastEl = list[list.length - 1];
        const active = document.activeElement;
        if (!viewerRef.current?.contains(active)) {
          event.preventDefault();
          firstEl.focus();
          return;
        }
        if (event.shiftKey && active === firstEl) {
          event.preventDefault();
          lastEl.focus();
        } else if (!event.shiftKey && active === lastEl) {
          event.preventDefault();
          firstEl.focus();
        }
      }
    };

    document.addEventListener('keydown', onKeyDown);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('keydown', onKeyDown);
      document.body.style.overflow = previousOverflow;
      if (previouslyFocused instanceof HTMLElement && typeof previouslyFocused.focus === 'function') {
        previouslyFocused.focus();
      }
    };
  }, [photo?.id]);

  const isFavorite = photo?.id && photo.id in favOverride
    ? favOverride[photo.id]
    : Boolean(photo?.is_favorite);

  const toggleSaved = async () => {
    if (!photo?.id) return;
    const optimistic = !isFavorite;
    setFavOverride((prev) => ({ ...prev, [photo.id]: optimistic }));
    try {
      const res = await toggleFavorite(photo.id);
      setFavOverride((prev) => ({ ...prev, [photo.id]: Boolean(res?.is_favorite) }));
      onChanged?.(photo.id);
    } catch {
      setFavOverride((prev) => ({ ...prev, [photo.id]: !optimistic }));
    }
  };

  const taggedPeople = useMemo(() => {
    const map = new Map();
    for (const tag of tags) {
      const person = tag?.person || people.find((p) => p.id === (tag.person_id || tag.person?.id));
      if (person && !map.has(person.id)) map.set(person.id, person);
    }
    return Array.from(map.values());
  }, [tags, people]);

  const facesForBoxes = useMemo(() => {
    const source = faces.length > 0
      ? faces
      : tags
          .filter((tag) => typeof tag.x === 'number' && typeof tag.y === 'number')
          .map((tag) => ({
            id: `tag-${tag.id}`,
            x: tag.x, y: tag.y, w: tag.w, h: tag.h,
            person_id: tag.person_id,
            person: tag.person,
          }));
    return source.map((face) => {
      if (face.person || !face.person_id) return face;
      const matched = people.find((p) => p.id === face.person_id);
      return matched ? { ...face, person: matched } : face;
    });
  }, [faces, tags, people]);

  const identify = async (personId) => {
    if (!photo?.id || !personId) return;
    setBusy(true);
    setError('');
    try {
      const box = selectedFace && typeof selectedFace.x === 'number'
        ? { x: selectedFace.x, y: selectedFace.y, w: selectedFace.w, h: selectedFace.h }
        : undefined;
      if (selectedFace && !selectedFace.person_id) {
        await assignDetectedFace(photo.id, selectedFace.id, personId);
      } else {
        await addPhotoTag(photo.id, personId, box);
      }
      setPickerOpen(false);
      setSelectedFace(null);
      await load();
      onChanged?.(photo.id);
    } catch (err) {
      setError(err?.message || 'Could not identify this face.');
    } finally {
      setBusy(false);
    }
  };

  const removeTag = async (tag) => {
    if (!tag?.id) return;
    setBusy(true);
    setError('');
    try {
      await deletePhotoTag(tag.id);
      await load();
      onChanged?.(photo.id);
    } catch (err) {
      setError(err?.message || 'Could not remove that tag.');
    } finally {
      setBusy(false);
    }
  };

  const detect = async () => {
    setBusy(true);
    setError('');
    setDetectSummary('');
    try {
      const res = await autotagPhoto(photo.id);
      setShowFaceBoxes(true);
      if (res && typeof res.detections === 'number') {
        const parts = [`${res.detections} ${res.detections === 1 ? 'face' : 'faces'} detected`];
        if (res.autotagged > 0) parts.push(`${res.autotagged} auto-tagged`);
        setDetectSummary(parts.join(' · '));
      }
      await load();
      onChanged?.(photo.id);
    } catch (err) {
      setError(err?.message || 'Face detection failed.');
    } finally {
      setBusy(false);
    }
  };

  const confirmDelete = async () => {
    if (deleting) return;
    setDeleting(true);
    setDeleteError('');
    try {
      await deletePhoto(photo.id);
      onChanged?.(photo.id);
      onClose?.();
    } catch (err) {
      setDeleteError(err?.message || 'Could not delete this photo. Please try again.');
    } finally {
      setDeleting(false);
    }
  };

  const openMetaEditor = () => {
    const m = photo?.metadata || {};
    setMetaDraft({
      title: photo?.title || m.title || '',
      description: photo?.description || m.description || '',
      place: photo?.place || m.place || m.location?.address || m.location_name || '',
      tags: Array.isArray(m.tags) ? m.tags.join(', ') : '',
    });
    setEditingMeta(true);
  };

  const saveMetaEditor = async (e) => {
    e.preventDefault();
    if (!photo?.id || metaSaving) return;
    setMetaSaving(true);
    setError('');
    try {
      const tagsList = metaDraft.tags
        .split(',')
        .map((t) => t.trim())
        .filter(Boolean);
      await editPhotoMetadata(photo.id, {
        title: metaDraft.title.trim(),
        description: metaDraft.description.trim(),
        place: metaDraft.place.trim(),
        tags: tagsList,
      });
      setEditingMeta(false);
      onChanged?.(photo.id);
    } catch (err) {
      setError(err?.message || 'Could not update photo details.');
    } finally {
      setMetaSaving(false);
    }
  };

  const handleRetryAi = async () => {
    if (!photo?.id || retryingAi) return;
    setRetryingAi(true);
    setError('');
    try {
      await retryPhotoMetadata(photo.id);
      onChanged?.(photo.id);
    } catch (err) {
      setError(err?.message || 'AI metadata retry failed.');
    } finally {
      setRetryingAi(false);
    }
  };

  if (!photo) return null;

  const title = photo.title || photo.name || 'Photo';
  const date = fmtDate(photo.metadata?.taken_at || photo.date || photo.created_at || photo.timestamp);
  const location = locationText(photo);
  const description = photo.description || photo.metadata?.description || '';
  const albumTitle = photo.albumTitle || photo.album?.title || '';
  const meta = photo.metadata || {};
  const dimensions = meta.width && meta.height ? `${meta.width} × ${meta.height}` : '';
  const metadataRows = [
    ['Camera', metaString(meta, 'camera', 'device', 'make')],
    ['Dimensions', dimensions],
    ['Lens', metaString(meta, 'lens')],
    ['ISO', metaString(meta, 'iso')],
    ['Aperture', metaString(meta, 'aperture', 'f_stop')],
    ['Shutter', metaString(meta, 'shutter', 'exposure')],
    ['Focal length', metaString(meta, 'focal_length', 'focal', 'focalLength')],
    ['Taken', date],
    ['Location', location],
    ['GPS', coordinateText(meta)],
  ].filter(([, value]) => Boolean(value));

  const imageSrc = authPhotoUrl(photo);
  const isVideo = photo?.metadata?.media_type === 'video' || String(photo?.metadata?.content_type || '').toLowerCase().startsWith('video/');

  const viewerNode = (
    <div className="viewer" role="dialog" aria-modal="true" aria-label={`Photo viewer: ${title}`} ref={viewerRef}>
      <div className="viewer__stage">
        <div className="viewer__top">
          <button type="button" className="round-btn" onClick={() => onClose?.()} aria-label="Close viewer">
            <Icon name="back" size={22} />
          </button>
          <span className="viewer__counter">{safeIndex + 1} / {items.length}</span>
          <div className="viewer__top-right">
            {!isVideo && facesForBoxes.length > 0 ? (
              <button
                type="button"
                className="viewer__faces-toggle"
                onClick={() => setShowFaceBoxes((prev) => !prev)}
                aria-pressed={showFaceBoxes}
                aria-label={showFaceBoxes ? 'Hide face boxes' : 'Show face boxes'}
                title={showFaceBoxes ? 'Hide detected face overlay' : 'Show detected face overlay'}
              >
                <Icon name="people" size={18} />
                <span>Faces ({facesForBoxes.length})</span>
              </button>
            ) : null}
            {!isVideo ? (
              <button
                id="viewer-edit-photo-btn"
                type="button"
                className="viewer__edit-btn"
                onClick={() => setStudioOpen(true)}
                aria-label="Edit photo in studio"
                title="Open Photoshop-style Photo Studio"
              >
                <Icon name="sparkle" size={17} />
                <span>Edit photo</span>
              </button>
            ) : null}
            <button
              type="button"
              className="viewer__like"
              onClick={toggleSaved}
              aria-pressed={isFavorite}
              aria-label={isFavorite ? 'Remove from favorites' : 'Favorite photo'}
            >
              <Icon name={isFavorite ? 'heartFill' : 'heart'} size={18} />
              <span>{isFavorite ? 'Favorited' : 'Favorite'}</span>
            </button>
            <button
              type="button"
              className="round-btn"
              aria-label="Share"
              title="Share photo"
              onClick={() => {
                const shareTarget = imageSrc ? new URL(imageSrc, window.location.origin).toString() : window.location.href;
                if (navigator.share) {
                  navigator.share({ title, url: shareTarget }).catch(() => {});
                } else if (navigator.clipboard?.writeText) {
                  navigator.clipboard.writeText(shareTarget).catch(() => {});
                }
              }}
            >
              <Icon name="share" size={20} />
            </button>
            <a className="round-btn" href={imageSrc} download aria-label="Download photo">
              <Icon name="download" size={20} />
            </a>
            <button
              type="button"
              className="round-btn"
              onClick={() => setDeleteOpen(true)}
              aria-label="Delete photo"
              title="Delete photo"
              style={{ color: 'var(--red)' }}
            >
              <Icon name="trash" size={20} />
            </button>
            <button type="button" className="round-btn" onClick={() => onClose?.()} aria-label="Close viewer">
              <Icon name="close" size={22} />
            </button>
          </div>
        </div>

        <div className="viewer__frame">
          {isVideo ? (
            <video
              key={photo.id}
              className="viewer__img"
              src={imageSrc}
              controls
              playsInline
              preload="metadata"
              style={{ maxHeight: '100%', maxWidth: '100%' }}
            />
          ) : (
            <img
              className="viewer__img"
              src={imageSrc}
              alt={title}
              draggable="false"
            />
          )}
          {!isVideo && showFaceBoxes && facesForBoxes.map((face) => {
            const left = `${Math.max(0, Math.min(1, Number(face.x) || 0)) * 100}%`;
            const top = `${Math.max(0, Math.min(1, Number(face.y) || 0)) * 100}%`;
            const width = `${Math.max(0.02, Math.min(1, Number(face.w) || 0)) * 100}%`;
            const height = `${Math.max(0.02, Math.min(1, Number(face.h) || 0)) * 100}%`;
            const isSelected = selectedFace?.id === face.id;
            const isTagged = Boolean(face.person_id || face.person);
            const labelText = face.person?.name || 'Tag face';
            return (
              <button
                key={face.id}
                type="button"
                className={`face-box${isSelected ? ' face-box--selected' : ''}${isTagged ? ' face-box--tag' : ' face-box--detect'}`}
                style={{ left, top, width, height }}
                onClick={() => {
                  setSelectedFace(face);
                  if (!isTagged) setPickerOpen(true);
                }}
                aria-label={isTagged ? `Selected face for ${face.person?.name || 'person'}` : 'Unidentified face'}
                aria-pressed={isSelected}
              >
                <span className="face-box__label">{labelText}</span>
              </button>
            );
          })}
        </div>

        {items.length > 1 ? (
          <>
            <button
              type="button"
              className="viewer__arrow viewer__arrow--left"
              onClick={() => go(-1)}
              aria-label="Previous photo"
            >
              <Icon name="back" size={22} />
            </button>
            <button
              type="button"
              className="viewer__arrow viewer__arrow--right"
              onClick={() => go(1)}
              aria-label="Next photo"
            >
              <Icon name="arrow" size={22} />
            </button>
          </>
        ) : null}
      </div>

      <aside className="viewer__side">
        <p className="side__label">Details</p>
        <h2 className="side__title">{title}</h2>
        <div className="side__meta">
          {date ? <div>{date}</div> : null}
          {location ? (
            <div className="row">
              <Icon name="pin" size={15} /> {location}
            </div>
          ) : null}
          {albumTitle ? <div className="row"><Icon name="albums" size={15} /> {albumTitle}</div> : null}
          {metaString(meta, 'camera', 'device') ? (
            <div className="row"><Icon name="image" size={15} /> {metaString(meta, 'camera', 'device')}</div>
          ) : null}
        </div>

        <div className="side__section">
          <h4>People</h4>
          {taggedPeople.length > 0 ? (
            <div className="person-chips">
              {taggedPeople.map((person) => (
                <button
                  key={person.id}
                  type="button"
                  className="person-chip"
                  onClick={() => removeTag(tags.find((tag) => (tag.person?.id || tag.person_id) === person.id))}
                  title="Remove this tag"
                  aria-label={`Remove tag for ${person.name}`}
                >
                  <Avatar src={person.avatar || person.photo_url || person.avatar_url || personAvatarUrl(person.id)} name={person.name} size={24} />
                  {person.name}
                  <Icon name="close" size={14} />
                </button>
              ))}
            </div>
          ) : (
            <span className="small muted">No one tagged yet</span>
          )}
        </div>

        <div className="side__section">
          <h4>Identify</h4>
          {pickerOpen ? (
            <FacePicker
              people={people}
              selectedFace={selectedFace}
              onPick={(personId) => identify(personId)}
              onClose={() => setPickerOpen(false)}
            />
          ) : (
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={() => setPickerOpen(true)}
              disabled={busy}
            >
              <Icon name="plus" size={16} /> Identify a face
            </button>
          )}
          {selectedFace && !pickerOpen ? (
            <p className="side__desc" style={{ marginTop: 10 }}>
              {selectedFace.person?.name || 'This face is selected.'} Choose a person to tag it.
            </p>
          ) : null}
        </div>

        <div className="side__section">
          <h4>Detected faces</h4>
          {faces.length === 0 ? (
            <p className="side__desc">No faces detected yet.</p>
          ) : (
            <div className="tag-row">
              {facesForBoxes.map((face) => {
                const isSelected = selectedFace?.id === face.id;
                const isTagged = Boolean(face.person_id || face.person);
                return (
                  <button
                    key={face.id}
                    type="button"
                    className={`tag face-pill${isTagged ? '' : ' tag--unknown'}${isSelected ? ' tag--selected' : ''}`}
                    onClick={() => {
                      setSelectedFace(face);
                      setShowFaceBoxes(true);
                      if (!isTagged) setPickerOpen(true);
                    }}
                    aria-pressed={isSelected}
                  >
                    <img
                      className="face-pill__thumb"
                      src={faceCropUrl(face.id)}
                      alt=""
                      onError={(e) => { e.currentTarget.style.display = 'none'; }}
                    />
                    <span>{face.person?.name || 'Unidentified'}</span>
                  </button>
                );
              })}
            </div>
          )}
          {detectSummary ? <p className="small muted" style={{ marginTop: 8 }}>{detectSummary}</p> : null}
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            style={{ marginTop: 10 }}
            onClick={detect}
            disabled={busy}
          >
            <Icon name="sparkle" size={16} />
            {busy ? 'Detecting…' : 'Detect faces'}
          </button>
        </div>

        <div className="side__section">
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <h4>About this photo</h4>
            <div style={{ display: 'flex', gap: 6 }}>
              <button type="button" className="text-link small" onClick={handleRetryAi} disabled={retryingAi}>
                {retryingAi ? 'Tagging…' : 'Retry AI'}
              </button>
              <button type="button" className="text-link small" onClick={openMetaEditor}>
                Edit
              </button>
            </div>
          </div>
          {editingMeta ? (
            <form onSubmit={saveMetaEditor} style={{ display: 'grid', gap: 8, marginTop: 8 }}>
              <input
                className="input"
                type="text"
                placeholder="Title"
                value={metaDraft.title}
                onChange={(e) => setMetaDraft((d) => ({ ...d, title: e.target.value }))}
              />
              <textarea
                className="input"
                rows={2}
                placeholder="Description"
                value={metaDraft.description}
                onChange={(e) => setMetaDraft((d) => ({ ...d, description: e.target.value }))}
              />
              <input
                className="input"
                type="text"
                placeholder="Place"
                value={metaDraft.place}
                onChange={(e) => setMetaDraft((d) => ({ ...d, place: e.target.value }))}
              />
              <input
                className="input"
                type="text"
                placeholder="Tags (comma-separated)"
                value={metaDraft.tags}
                onChange={(e) => setMetaDraft((d) => ({ ...d, tags: e.target.value }))}
              />
              <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
                <button type="button" className="btn btn--ghost btn--sm" onClick={() => setEditingMeta(false)} disabled={metaSaving}>
                  Cancel
                </button>
                <button type="submit" className="btn btn--dark btn--sm" disabled={metaSaving}>
                  {metaSaving ? 'Saving…' : 'Save'}
                </button>
              </div>
            </form>
          ) : (
            <>
              <p className="side__desc">{description || 'No description yet.'}</p>
              {Array.isArray(meta.tags) && meta.tags.length > 0 ? (
                <div className="tag-row" style={{ marginTop: 8 }}>
                  {meta.tags.map((t) => (
                    <span key={String(t)} className="tag">{String(t)}</span>
                  ))}
                </div>
              ) : null}
            </>
          )}
        </div>

        <div className="side__section">
          <h4>Details</h4>
          {metadataRows.length === 0 ? (
            <p className="side__desc">No metadata for this photo yet.</p>
          ) : (
            <div className="side__meta">
              {metadataRows.map(([label, value]) => (
                <div className="row" key={label}>
                  <span className="side__meta-label">{label}</span>
                  <span>{value}</span>
                </div>
              ))}
            </div>
          )}
        </div>

        {error ? <p className="lightbox__err" role="alert">{error}</p> : null}

        {albumTitle && onOpenAlbum ? (
          <button
            type="button"
            className="side__album"
            onClick={() => onOpenAlbum(photo.album_id || photo.albumId, albumTitle)}
          >
            Open album <Icon name="arrow" size={17} />
          </button>
        ) : null}
      </aside>

      <Modal
        open={deleteOpen}
        onClose={() => { if (!deleting) setDeleteOpen(false); }}
        title="Move photo to trash?"
      >
        <div className="modal__body">
          <p className="muted" style={{ marginBottom: 16 }}>
            This photo will be moved to Trash. You can restore it or permanently delete it from Trash anytime.
          </p>
          {deleteError ? <div className="alert alert--error" role="alert">{deleteError}</div> : null}
          <div className="modal__foot">
            <button type="button" className="btn btn--ghost" onClick={() => setDeleteOpen(false)} disabled={deleting}>
              Cancel
            </button>
            <button type="button" className="btn btn--red" onClick={confirmDelete} disabled={deleting}>
              {deleting ? 'Moving…' : 'Move to trash'}
            </button>
          </div>
        </div>
      </Modal>

      {studioOpen ? (
        <PhotoEditor
          photo={photo}
          onClose={() => setStudioOpen(false)}
          onSaved={() => {
            setStudioOpen(false);
            onChanged?.(photo.id);
          }}
        />
      ) : null}
    </div>
  );

  return typeof document !== 'undefined' ? createPortal(viewerNode, document.body) : viewerNode;
}