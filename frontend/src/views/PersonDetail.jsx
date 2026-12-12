import { useCallback, useEffect, useMemo, useState } from 'react';
import { useLibrary } from '../state/library';
import { authPhotoUrl, createMemoryVideo, deletePerson, enrollFaces, fetchPersonPhotos, mergePeople, renamePerson } from '../lib/api';
import MomentCard from '../components/MomentCard';
import Lightbox from '../components/Lightbox';
import { EmptyState } from '../components/ui/EmptyState';
import { Icon } from '../components/ui/Icon';
import { Avatar } from '../components/ui/Avatar';
import { useToast } from '../components/ui/Toast';
import { Modal } from '../components/ui/Modal';

const dateOf = (value) => {
  if (!value) return '';
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleDateString(undefined, {
    year: 'numeric', month: 'short', day: 'numeric',
  });
};

const fullDate = (value) => {
  if (!value) return '';
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleDateString(undefined, {
    year: 'numeric', month: 'long', day: 'numeric',
  });
};

/**
 * PersonDetail — one person, hero stats, enrollment, photo grid, lightbox.
 * Props: personId, onBack, onOpenPhoto
 */
export default function PersonDetail({ personId, onBack, onOpenPhoto }) {
  const lib = useLibrary();
  const { showToast } = useToast();
  const person = (lib.people ?? []).find((item) => item.id === personId);
  const [photos, setPhotos] = useState([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [lightboxIndex, setLightboxIndex] = useState(null);
  const [enrollOpen, setEnrollOpen] = useState(false);
  const [files, setFiles] = useState([]);
  const [previews, setPreviews] = useState([]);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState(null);
  const [errorText, setErrorText] = useState('');
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState('');
  const [renameOpen, setRenameOpen] = useState(false);
  const [renameValue, setRenameValue] = useState('');
  const [renaming, setRenaming] = useState(false);
  const [mergeOpen, setMergeOpen] = useState(false);
  const [mergeTargetId, setMergeTargetId] = useState('');
  const [merging, setMerging] = useState(false);
  const otherPeople = (lib.people ?? []).filter((p) => p.id !== personId);

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const data = await fetchPersonPhotos(personId);
      setPhotos(Array.isArray(data) ? data : []);
    } catch (err) {
      setError(err?.message || 'Could not load photos for this person.');
      setPhotos([]);
    } finally {
      setLoading(false);
    }
  }, [personId]);

  useEffect(() => {
    load();
  }, [load]);

  useEffect(() => {
    const urls = files.map((file) => URL.createObjectURL(file));
    setPreviews(urls);
    return () => urls.forEach((url) => URL.revokeObjectURL(url));
  }, [files]);

  const items = photos.map((photo) => {
    const meta = photo.metadata || {};
    const ratio = typeof meta.aspect_ratio === 'number' && meta.aspect_ratio > 0
      ? meta.aspect_ratio
      : (meta.width && meta.height ? meta.width / meta.height : 1);
    return {
      ...photo,
      url: authPhotoUrl(photo),
      title: meta.title || meta.caption || `Photo from ${dateOf(meta.taken_at || photo?.created_at) || 'your library'}`,
      date: dateOf(meta.taken_at || photo?.created_at),
      place: meta.place || meta.location?.address || meta.location_name || '',
      ratio,
      metadata: meta,
    };
  });

  const albumCount = useMemo(() => new Set(photos.map((photo) => photo.album_id).filter(Boolean)).size, [photos]);
  const firstPhoto = useMemo(() => {
    if (photos.length === 0) return '';
    return photos.reduce((earliest, photo) => (
      !earliest || new Date(photo.created_at) < new Date(earliest.created_at) ? photo : earliest
    ), null);
  }, [photos]);

  const openEnroll = () => {
    setErrorText('');
    setResult(null);
    setFiles([]);
    setEnrollOpen(true);
  };

  const submitEnroll = async () => {
    if (files.length === 0 || busy) return;
    setBusy(true);
    setErrorText('');
    setResult(null);
    try {
      const response = await enrollFaces(personId, files);
      setResult(response || { faces_enrolled: 0, images: files.length, photos_rescanned: 0 });
      await load();
      lib.refreshPeople?.();
    } catch (err) {
      setErrorText(err?.message || 'Could not enroll these faces.');
    } finally {
      setBusy(false);
    }
  };

  const closeEnroll = () => {
    setEnrollOpen(false);
    setFiles([]);
    setResult(null);
    setErrorText('');
  };

  const openDelete = () => {
    setDeleteError('');
    setDeleteOpen(true);
  };

  const closeDelete = () => {
    if (deleting) return;
    setDeleteOpen(false);
    setDeleteError('');
  };

  const confirmDelete = async () => {
    if (deleting) return;
    setDeleting(true);
    setDeleteError('');
    try {
      await deletePerson(personId);
      await lib.refreshPeople?.();
      await lib.refresh?.();
      showToast('Person removed from your people');
      onBack?.();
    } catch (err) {
      setDeleteError(err?.message || 'Could not delete this person. Please try again.');
    } finally {
      setDeleting(false);
    }
  };

  const handleRename = async (e) => {
    e.preventDefault();
    if (!renameValue.trim() || renaming) return;
    setRenaming(true);
    try {
      await renamePerson(personId, renameValue.trim());
      await lib.refreshPeople?.();
      showToast('Name updated');
      setRenameOpen(false);
    } catch (err) {
      showToast(err?.message || 'Could not rename person', 'error');
    } finally {
      setRenaming(false);
    }
  };

  const handleMerge = async () => {
    if (!mergeTargetId || merging) return;
    setMerging(true);
    try {
      await mergePeople(personId, mergeTargetId);
      await Promise.all([lib.refreshPeople?.(), lib.refresh?.()]);
      showToast('People merged');
      setMergeOpen(false);
      onBack?.();
    } catch (err) {
      showToast(err?.message || 'Merge failed', 'error');
    } finally {
      setMerging(false);
    }
  };

  if (loading && !person) {
    return (
      <div className="view">
        <div style={{ marginBottom: 22 }}>
          <button type="button" className="text-link" onClick={onBack}>
            <Icon name="back" size={16} /> All people
          </button>
        </div>
        <div className="person-hero">
          <div className="skeleton" style={{ width: 112, height: 112, borderRadius: '50%', flex: '0 0 auto' }} />
          <div style={{ flex: 1, minWidth: 240 }}>
            <div className="skeleton" style={{ height: 38, width: 240, marginBottom: 12 }} />
            <div className="skeleton" style={{ height: 14, width: 300, maxWidth: '100%' }} />
          </div>
        </div>
        <div className="masonry" aria-hidden="true">
          {Array.from({ length: 6 }).map((_, index) => (
            <div key={index} className="moment">
              <div className="skeleton" style={{ width: '100%', aspectRatio: '1 / 1', borderRadius: 0 }} />
            </div>
          ))}
          <span className="sr-only">Loading photos…</span>
        </div>
      </div>
    );
  }

  if (!person && !loading) {
    return (
      <div className="view">
        <div style={{ marginBottom: 22 }}>
          <button type="button" className="text-link" onClick={onBack}>
            <Icon name="back" size={16} /> All people
          </button>
        </div>
        <EmptyState
          icon="users"
          title="Person not found"
          description="They may have been removed, or the link may be out of date."
          action={<button type="button" className="btn btn--ghost btn--sm" onClick={onBack}>Back to people</button>}
        />
      </div>
    );
  }

  return (
    <div className="view">
      <div style={{ marginBottom: 22 }}>
        <button type="button" className="text-link" onClick={onBack}>
          <Icon name="back" size={16} /> All people
        </button>
      </div>

      <div className="person-hero">
        <div className="person-hero__avatar">
          <Avatar src={lib.avatarForPerson?.(person.id)} name={person.name} size={104} />
        </div>
        <div className="person-hero__text">
          <h1>{person.name}</h1>
          <p>In your library · {photos.length} {photos.length === 1 ? 'photo' : 'photos'}</p>
          <div className="person-hero__stats">
            <div><strong>{photos.length}</strong><span>photos</span></div>
            <div><strong>{albumCount}</strong><span>albums</span></div>
            <div>
              <strong>{firstPhoto ? new Date(firstPhoto.created_at).getFullYear() : '—'}</strong>
              <span>first photo</span>
            </div>
          </div>
        </div>
        <div className="person-hero__actions">
          <button type="button" className="btn btn--ghost btn--sm" onClick={openEnroll}>
            <Icon name="plus" size={16} /> Enroll faces
          </button>
          {photos.length >= 2 ? (
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={async () => {
                try {
                  await createMemoryVideo({
                    title: `Moments with ${person.name}`,
                    source_type: 'person',
                    source_id: person.id,
                    theme: 'warm',
                  });
                  showToast('Memory video queued! View it under Memories.');
                } catch (err) {
                  showToast(err?.message || 'Could not start memory video', 'error');
                }
              }}
            >
              <Icon name="video" size={16} /> Make video
            </button>
          ) : null}
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            onClick={() => { setRenameValue(person.name); setRenameOpen(true); }}
          >
            Rename
          </button>
          {otherPeople.length > 0 ? (
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={() => { setMergeTargetId(otherPeople[0]?.id || ''); setMergeOpen(true); }}
            >
              Merge
            </button>
          ) : null}
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            onClick={openDelete}
            style={{ color: 'var(--red)' }}
          >
            <Icon name="trash" size={16} /> Delete person
          </button>
          <button type="button" className="btn btn--dark btn--sm" onClick={onBack}>
            All people
          </button>
        </div>
      </div>

      {error ? <div className="alert alert--error" role="alert">{error}</div> : null}

      <div className="section-head" style={{ marginBottom: 20, marginTop: 30 }}>
        <div>
          <p className="kicker">Every photo</p>
          <h2 style={{ fontSize: 26, marginTop: 6 }}>Photos of {person.name.split(' ')[0]}</h2>
        </div>
        <button type="button" className="text-link" onClick={load}>
          Refresh <Icon name="arrow" size={16} />
        </button>
      </div>

      {loading ? (
        <div className="masonry" aria-hidden="true">
          {Array.from({ length: 6 }).map((_, index) => (
            <div key={index} className="moment">
              <div className="skeleton" style={{ width: '100%', aspectRatio: '1 / 1', borderRadius: 0 }} />
            </div>
          ))}
          <span className="sr-only">Loading photos…</span>
        </div>
      ) : photos.length === 0 ? (
        <EmptyState
          icon="image"
          title="No photos yet"
          description="Enroll a few faces or add photos to start building this collection."
          action={<button type="button" className="btn btn--dark btn--sm" onClick={openEnroll}>Enroll faces</button>}
        />
      ) : (
        <div className="masonry">
          {items.map((photo, index) => (
            <MomentCard
              key={photo.id}
              photo={photo}
              index={index}
              onOpen={(item, itemIndex) => {
                if (onOpenPhoto) onOpenPhoto(item, items, itemIndex);
                else setLightboxIndex(itemIndex);
              }}
            />
          ))}
        </div>
      )}

      <Modal
        open={enrollOpen}
        onClose={closeEnroll}
        title={`Enroll ${person.name}`}
      >
        <div className="modal__body">
          <p className="muted small" style={{ marginBottom: 16 }}>
            Upload several clear photos of this person. We’ll detect and enroll their faces, then rescan your library.
          </p>

          {result ? (
            <div className="alert alert--success" role="status">
              <div style={{ flex: 1 }}>
                {result.faces_enrolled} {result.faces_enrolled === 1 ? 'face' : 'faces'} enrolled
                {' · '}{result.images || 0} {result.images === 1 ? 'image' : 'images'} processed
                {result.photos_rescanned ? ` · ${result.photos_rescanned} photos rescanned` : ''}
              </div>
              <button type="button" className="btn btn--dark btn--sm" onClick={closeEnroll}>Done</button>
            </div>
          ) : (
            <>
              <label className="dropzone" onDragOver={(event) => event.preventDefault()}>
                <input
                  type="file"
                  accept="image/*"
                  multiple
                  hidden
                  onChange={(event) => setFiles(Array.from(event.target.files || []))}
                />
                <div className="dropzone__icon"><Icon name="image" size={24} /></div>
                <h3>Choose photos</h3>
                <p>or drop them here — up to several at once</p>
              </label>

              {previews.length > 0 ? (
                <div className="previews" aria-label="Enrollment photos">
                  {previews.map((url, index) => (
                    <img key={url} src={url} alt={`Enrollment ${index + 1}`} />
                  ))}
                </div>
              ) : null}

              {errorText ? <div className="alert alert--error" role="alert">{errorText}</div> : null}

              <div className="modal__foot">
                <button type="button" className="btn btn--ghost" onClick={closeEnroll} disabled={busy}>Cancel</button>
                <button
                  type="button"
                  className="btn btn--red"
                  onClick={submitEnroll}
                  disabled={busy || files.length === 0}
                >
                  {busy ? 'Enrolling…' : `Enroll ${files.length} ${files.length === 1 ? 'photo' : 'photos'}`}
                </button>
              </div>
            </>
          )}
        </div>
      </Modal>

      <Modal open={renameOpen} onClose={() => !renaming && setRenameOpen(false)} title="Rename person">
        <form className="modal__body" onSubmit={handleRename}>
          <input
            className="input"
            type="text"
            value={renameValue}
            onChange={(e) => setRenameValue(e.target.value)}
            placeholder="Full name"
            autoFocus
          />
          <div className="modal__foot" style={{ marginTop: 16 }}>
            <button type="button" className="btn btn--ghost" onClick={() => setRenameOpen(false)} disabled={renaming}>
              Cancel
            </button>
            <button type="submit" className="btn btn--dark" disabled={!renameValue.trim() || renaming}>
              {renaming ? 'Saving…' : 'Save name'}
            </button>
          </div>
        </form>
      </Modal>

      <Modal open={mergeOpen} onClose={() => !merging && setMergeOpen(false)} title={`Merge ${person.name} into…`}>
        <div className="modal__body">
          <p className="muted small" style={{ marginBottom: 12 }}>
            All photo tags and face references for <strong>{person.name}</strong> will move to the selected person.
          </p>
          <select
            className="input"
            value={mergeTargetId}
            onChange={(e) => setMergeTargetId(e.target.value)}
          >
            {otherPeople.map((p) => (
              <option key={p.id} value={p.id}>{p.name}</option>
            ))}
          </select>
          <div className="modal__foot" style={{ marginTop: 16 }}>
            <button type="button" className="btn btn--ghost" onClick={() => setMergeOpen(false)} disabled={merging}>
              Cancel
            </button>
            <button type="button" className="btn btn--red" onClick={handleMerge} disabled={!mergeTargetId || merging}>
              {merging ? 'Merging…' : 'Merge people'}
            </button>
          </div>
        </div>
      </Modal>

      <Modal open={deleteOpen} onClose={closeDelete} title="Delete person?">
        <div className="modal__body">
          <p className="muted" style={{ marginBottom: 16 }}>
            Are you sure you want to delete <strong>{person.name}</strong>? Their photo tags and face references will be removed. This cannot be undone.
          </p>
          {deleteError ? <div className="alert alert--error" role="alert">{deleteError}</div> : null}
          <div className="modal__foot">
            <button type="button" className="btn btn--ghost" onClick={closeDelete} disabled={deleting}>
              Cancel
            </button>
            <button type="button" className="btn btn--red" onClick={confirmDelete} disabled={deleting}>
              {deleting ? 'Deleting…' : 'Delete person'}
            </button>
          </div>
        </div>
      </Modal>

      {lightboxIndex !== null ? (
        <Lightbox
          photos={items}
          index={lightboxIndex}
          onClose={() => setLightboxIndex(null)}
          onNavigate={setLightboxIndex}
          onChanged={() => {
            load();
            lib.refresh?.().catch(() => {});
          }}
          people={lib.people || []}
        />
      ) : null}
    </div>
  );
}