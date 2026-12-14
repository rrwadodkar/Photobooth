import { useCallback, useEffect, useState } from 'react';
import { useLibrary } from '../state/library';
import {
  batchPhotos,
  createAlbumShare,
  createMemoryVideo,
  authPhotoUrl,
  deleteAlbum,
  downloadPhotosZip,
  fetchPhotos,
  getSpamAlbum,
  markNotSpam,
  moveSpamToTrash,
  photoUrl,
  revokeAlbumShare,
  scanSpamAlbum,
  updateAlbum,
} from '../lib/api';
import MomentCard from '../components/MomentCard';
import Lightbox from '../components/Lightbox';
import UploadModal from '../components/UploadModal';
import { Modal } from '../components/ui/Modal';
import { EmptyState } from '../components/ui/EmptyState';
import { Icon } from '../components/ui/Icon';
import { useToast } from '../components/ui/Toast';

const dateOf = (value) => {
  if (!value) return '';
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleDateString(undefined, {
    year: 'numeric', month: 'short', day: 'numeric',
  });
};

const titleOf = (photo, albumTitle) =>
  photo?.metadata?.title
  || photo?.metadata?.caption
  || (albumTitle ? `${albumTitle} · ${dateOf(photo?.created_at)}` : `Photo from ${dateOf(photo?.created_at)}`);

/**
 * AlbumDetail — one album, batch selection toolbar, share link, upload, and lightbox.
 */
export default function AlbumDetail({ albumId, onBack, onOpenPhoto, onUploaded, onOpenAlbum }) {
  const lib = useLibrary();
  const { showToast } = useToast();
  const isSpam = albumId === 'spam';
  const [spamAlbum, setSpamAlbum] = useState({
    id: 'spam',
    title: 'Spam',
    description: 'Memes, screenshots, receipts, and images with no detected faces. Original albums remain untouched until moved to Trash.',
    virtual: true,
  });
  const [spamBusy, setSpamBusy] = useState(false);
  const album = isSpam ? spamAlbum : (lib.albums ?? []).find((item) => item.id === albumId);
  const otherAlbums = (lib.albums ?? []).filter((item) => item.id !== albumId);
  const [photos, setPhotos] = useState([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [lightboxIndex, setLightboxIndex] = useState(null);
  const [uploadOpen, setUploadOpen] = useState(false);
  const [deleteAlbumOpen, setDeleteAlbumOpen] = useState(false);
  const [deletingAlbum, setDeletingAlbum] = useState(false);
  const [deleteAlbumError, setDeleteAlbumError] = useState('');

  const [selectMode, setSelectMode] = useState(false);
  const [selectedIds, setSelectedIds] = useState([]);
  const [moveAlbumId, setMoveAlbumId] = useState('');
  const [batchBusy, setBatchBusy] = useState(false);

  const [shareOpen, setShareOpen] = useState(false);
  const [shareToken, setShareToken] = useState('');
  const [shareBusy, setShareBusy] = useState(false);

  const [editOpen, setEditOpen] = useState(false);
  const [editTitle, setEditTitle] = useState('');
  const [editDesc, setEditDesc] = useState('');
  const [editBusy, setEditBusy] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      if (isSpam) {
        const res = await getSpamAlbum();
        if (res?.album) setSpamAlbum(res.album);
        setPhotos(Array.isArray(res?.photos) ? res.photos : []);
      } else {
        const data = await fetchPhotos(albumId);
        setPhotos(Array.isArray(data) ? data : []);
      }
    } catch (err) {
      setError(err?.message || 'Could not load this album.');
      setPhotos([]);
    } finally {
      setLoading(false);
    }
  }, [albumId, isSpam]);

  const handleSpamScan = async () => {
    if (spamBusy) return;
    setSpamBusy(true);
    try {
      const res = await scanSpamAlbum();
      setPhotos(Array.isArray(res?.photos) ? res.photos : []);
      const s = res?.summary;
      if (s) {
        const pendingNote = s.unscanned_faces > 0 ? ` (${s.unscanned_faces} still awaiting face scan)` : '';
        showToast(`Scanned ${s.scanned} images · ${s.spam_count} in Spam${pendingNote}`);
      }
    } catch (err) {
      showToast(err?.message || 'Spam scan failed', 'error');
    } finally {
      setSpamBusy(false);
    }
  };

  const handleMarkNotSpam = async (ids) => {
    if (!ids?.length || batchBusy) return;
    setBatchBusy(true);
    try {
      await markNotSpam(ids);
      showToast(`Marked ${ids.length} ${ids.length === 1 ? 'item' : 'items'} as not spam`);
      setSelectedIds([]);
      setSelectMode(false);
      await load();
    } catch (err) {
      showToast(err?.message || 'Failed to update spam status', 'error');
    } finally {
      setBatchBusy(false);
    }
  };

  const handleSpamTrash = async (ids = []) => {
    if (batchBusy) return;
    setBatchBusy(true);
    try {
      const res = await moveSpamToTrash(ids);
      showToast(`Moved ${res?.trashed ?? 0} item(s) to Trash`);
      setSelectedIds([]);
      setSelectMode(false);
      await load();
      lib.refresh?.().catch(() => {});
    } catch (err) {
      showToast(err?.message || 'Failed to move items to Trash', 'error');
    } finally {
      setBatchBusy(false);
    }
  };

  useEffect(() => {
    setSelectMode(false);
    setSelectedIds([]);
    load();
  }, [load]);

  const handleUploaded = () => {
    load();
    onUploaded?.();
  };

  const toggleSelect = (photo) => {
    setSelectedIds((prev) =>
      prev.includes(photo.id) ? prev.filter((id) => id !== photo.id) : [...prev, photo.id],
    );
  };

  const runBatch = async (action, targetAlbumId) => {
    if (selectedIds.length === 0 || batchBusy) return;
    setBatchBusy(true);
    try {
      await batchPhotos(action, selectedIds, targetAlbumId);
      showToast(`Updated ${selectedIds.length} ${selectedIds.length === 1 ? 'photo' : 'photos'}`);
      setSelectedIds([]);
      setSelectMode(false);
      await load();
      lib.refresh?.().catch(() => {});
    } catch (err) {
      showToast(err?.message || 'Batch action failed', 'error');
    } finally {
      setBatchBusy(false);
    }
  };

  const handleZip = async () => {
    if (selectedIds.length === 0 || batchBusy) return;
    setBatchBusy(true);
    try {
      await downloadPhotosZip(selectedIds);
    } catch (err) {
      showToast(err?.message || 'ZIP download failed', 'error');
    } finally {
      setBatchBusy(false);
    }
  };

  const openShareModal = async () => {
    setShareOpen(true);
    setShareBusy(true);
    try {
      const share = await createAlbumShare(album.id);
      setShareToken(share?.token || '');
    } catch (err) {
      showToast(err?.message || 'Could not create share link', 'error');
    } finally {
      setShareBusy(false);
    }
  };

  const handleRevokeShare = async () => {
    setShareBusy(true);
    try {
      await revokeAlbumShare(album.id);
      setShareToken('');
      showToast('Share link revoked');
      setShareOpen(false);
    } catch (err) {
      showToast(err?.message || 'Failed to revoke share link', 'error');
    } finally {
      setShareBusy(false);
    }
  };

  const openEditAlbum = () => {
    setEditTitle(album?.title || '');
    setEditDesc(album?.description || '');
    setEditOpen(true);
  };

  const handleSaveAlbum = async (e) => {
    e.preventDefault();
    if (!editTitle.trim() || editBusy) return;
    setEditBusy(true);
    try {
      await updateAlbum(album.id, editTitle.trim(), editDesc.trim());
      await lib.refresh?.();
      showToast('Album updated');
      setEditOpen(false);
    } catch (err) {
      showToast(err?.message || 'Could not update album', 'error');
    } finally {
      setEditBusy(false);
    }
  };

  const shareUrl = shareToken
    ? `${window.location.origin}/?share=${encodeURIComponent(shareToken)}`
    : '';

  const confirmDeleteAlbum = async () => {
    if (deletingAlbum) return;
    setDeletingAlbum(true);
    setDeleteAlbumError('');
    try {
      await deleteAlbum(album.id);
      await lib.refresh?.();
      onBack?.();
    } catch (err) {
      setDeleteAlbumError(err?.message || 'Could not delete this album. Please try again.');
    } finally {
      setDeletingAlbum(false);
    }
  };

  const items = photos.map((photo) => ({
    ...photo,
    url: authPhotoUrl(photo),
    title: titleOf(photo, album?.title),
    date: dateOf(photo?.metadata?.taken_at || photo?.created_at),
    description: photo.metadata?.description || '',
    albumId: photo.album_id || albumId,
    albumTitle: album?.title || '',
    metadata: photo.metadata || {},
  }));

  if (loading && photos.length === 0 && !uploadOpen) {
    return (
      <div className="view">
        <div style={{ marginBottom: 22 }}>
          <button type="button" className="text-link" onClick={onBack}>
            <Icon name="back" size={16} /> All albums
          </button>
        </div>
        <div className="page-head">
          <div>
            <div className="skeleton" style={{ height: 38, width: 280, marginBottom: 12 }} />
            <div className="skeleton" style={{ height: 14, width: 360, maxWidth: '100%' }} />
          </div>
        </div>
        <div className="masonry" aria-hidden="true">
          {Array.from({ length: 8 }).map((_, index) => (
            <div key={index} className="moment">
              <div className="skeleton" style={{ width: '100%', aspectRatio: '1 / 1', borderRadius: 0 }} />
            </div>
          ))}
          <span className="sr-only">Loading photos…</span>
        </div>
      </div>
    );
  }

  if (error && photos.length === 0) {
    return (
      <div className="view">
        <div style={{ marginBottom: 22 }}>
          <button type="button" className="text-link" onClick={onBack}>
            <Icon name="back" size={16} /> All albums
          </button>
        </div>
        <div className="alert alert--error" role="alert">
          {error}
          <button type="button" className="btn btn--ghost btn--sm" onClick={load}>Try again</button>
        </div>
      </div>
    );
  }

  if (!album && !loading) {
    return (
      <div className="view">
        <div style={{ marginBottom: 22 }}>
          <button type="button" className="text-link" onClick={onBack}>
            <Icon name="back" size={16} /> All albums
          </button>
        </div>
        <EmptyState
          icon="albums"
          title="Album not found"
          description="It may have been deleted, or the link may be out of date."
          action={<button type="button" className="btn btn--ghost btn--sm" onClick={onBack}>Back to albums</button>}
        />
      </div>
    );
  }

  return (
    <div className="view">
      <div style={{ marginBottom: 22 }}>
        <button type="button" className="text-link" onClick={onBack}>
          <Icon name="back" size={16} /> All albums
        </button>
      </div>

      <div className="page-head">
        <div>
          <h1>{album.title}</h1>
          <p className="sub">
            {album.description || 'No description yet.'}
            {' · '}
            {photos.length} {photos.length === 1 ? 'photo' : 'photos'}
          </p>
        </div>
        <div className="page-head__actions">
          {photos.length > 0 ? (
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={() => {
                setSelectMode((v) => !v);
                setSelectedIds([]);
              }}
            >
              <Icon name="check" size={16} /> {selectMode ? 'Done' : 'Select'}
            </button>
          ) : null}
          {!isSpam ? (
            <button type="button" className="btn btn--ghost btn--sm" onClick={openEditAlbum}>
              Edit
            </button>
          ) : null}
          {!isSpam && photos.length >= 2 ? (
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={async () => {
                try {
                  await createMemoryVideo({
                    title: album.title,
                    subtitle: album.description || `${photos.length} photos`,
                    source_type: 'album',
                    source_id: album.id,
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
          {isSpam ? (
            <>
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                disabled={spamBusy}
                onClick={handleSpamScan}
              >
                <Icon name="search" size={16} /> {spamBusy ? 'Scanning…' : 'Scan images for spam'}
              </button>
              {photos.length > 0 ? (
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  disabled={batchBusy}
                  onClick={() => handleSpamTrash([])}
                  style={{ color: 'var(--red)' }}
                >
                  <Icon name="trash" size={16} /> Move all to Trash
                </button>
              ) : null}
            </>
          ) : (
            <>
              <button type="button" className="btn btn--ghost btn--sm" onClick={openShareModal}>
                <Icon name="share" size={16} /> Share
              </button>
              <button type="button" className="btn btn--ghost" onClick={() => setUploadOpen(true)}>
                <Icon name="upload" size={18} /> Add photos
              </button>
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                onClick={() => setDeleteAlbumOpen(true)}
                style={{ color: 'var(--red)' }}
              >
                <Icon name="trash" size={16} /> Delete album
              </button>
            </>
          )}
        </div>
      </div>

      {selectMode ? (
        <div className="batch-bar" role="region" aria-label="Batch actions">
          <span><strong>{selectedIds.length}</strong> selected</span>
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            onClick={() => setSelectedIds(selectedIds.length === items.length ? [] : items.map((i) => i.id))}
          >
            {selectedIds.length === items.length ? 'Clear' : 'Select all'}
          </button>
          {isSpam ? (
            <button
              type="button"
              className="btn btn--dark btn--sm"
              disabled={selectedIds.length === 0 || batchBusy}
              onClick={() => handleMarkNotSpam(selectedIds)}
            >
              <Icon name="check" size={15} /> Not spam
            </button>
          ) : null}
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            disabled={selectedIds.length === 0 || batchBusy}
            onClick={() => runBatch('favorite')}
          >
            <Icon name="heart" size={15} /> Favorite
          </button>
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            disabled={selectedIds.length === 0 || batchBusy}
            onClick={handleZip}
          >
            <Icon name="download" size={15} /> ZIP
          </button>
          {!isSpam && otherAlbums.length > 0 ? (
            <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
              <select
                className="input"
                style={{ padding: '6px 10px', fontSize: 13 }}
                value={moveAlbumId}
                onChange={(e) => setMoveAlbumId(e.target.value)}
                aria-label="Target album"
              >
                <option value="">Move to album…</option>
                {otherAlbums.map((a) => (
                  <option key={a.id} value={a.id}>{a.title}</option>
                ))}
              </select>
              <button
                type="button"
                className="btn btn--dark btn--sm"
                disabled={!moveAlbumId || selectedIds.length === 0 || batchBusy}
                onClick={() => runBatch('move', moveAlbumId)}
              >
                Move
              </button>
            </div>
          ) : null}
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            style={{ color: 'var(--red)' }}
            disabled={selectedIds.length === 0 || batchBusy}
            onClick={() => (isSpam ? handleSpamTrash(selectedIds) : runBatch('delete'))}
          >
            <Icon name="trash" size={15} /> Trash
          </button>
        </div>
      ) : null}

      {error ? (
        <div className="alert alert--error" role="alert">
          {error}
          <button type="button" className="btn btn--ghost btn--sm" onClick={load}>Retry</button>
        </div>
      ) : null}

      {photos.length === 0 ? (
        <EmptyState
          icon="image"
          title={isSpam ? 'No spam images found' : 'This album is still empty'}
          description={
            isSpam
              ? 'Scan your library to find memes, screenshots, receipts, and photos with no detected faces.'
              : 'Add photos from your device to start filling it in.'
          }
          action={
            isSpam ? (
              <button type="button" className="btn btn--dark btn--sm" disabled={spamBusy} onClick={handleSpamScan}>
                {spamBusy ? 'Scanning…' : 'Scan images for spam'}
              </button>
            ) : (
              <button type="button" className="btn btn--dark btn--sm" onClick={() => setUploadOpen(true)}>Add photos</button>
            )
          }
        />
      ) : (
        <div className="masonry">
          {items.map((photo, index) => (
            <MomentCard
              key={photo.id}
              photo={photo}
              index={index}
              selectable={selectMode}
              selected={selectedIds.includes(photo.id)}
              showSpamBadge={isSpam}
              onToggleSelect={toggleSelect}
              onOpen={(item, itemIndex) => {
                if (onOpenPhoto) onOpenPhoto(item, items, itemIndex);
                else setLightboxIndex(itemIndex);
              }}
            />
          ))}
        </div>
      )}

      <UploadModal
        open={uploadOpen}
        onClose={() => setUploadOpen(false)}
        albumId={albumId}
        onUploaded={handleUploaded}
      />

      <Modal open={editOpen} onClose={() => !editBusy && setEditOpen(false)} title="Edit album">
        <form className="modal__body" onSubmit={handleSaveAlbum} style={{ display: 'grid', gap: 12 }}>
          <div>
            <label className="label" htmlFor="edit-album-title">Title</label>
            <input
              id="edit-album-title"
              className="input"
              type="text"
              value={editTitle}
              onChange={(e) => setEditTitle(e.target.value)}
              required
            />
          </div>
          <div>
            <label className="label" htmlFor="edit-album-desc">Description</label>
            <textarea
              id="edit-album-desc"
              className="input"
              rows={3}
              value={editDesc}
              onChange={(e) => setEditDesc(e.target.value)}
            />
          </div>
          <div className="modal__foot">
            <button type="button" className="btn btn--ghost" onClick={() => setEditOpen(false)} disabled={editBusy}>
              Cancel
            </button>
            <button type="submit" className="btn btn--dark" disabled={!editTitle.trim() || editBusy}>
              {editBusy ? 'Saving…' : 'Save changes'}
            </button>
          </div>
        </form>
      </Modal>

      <Modal open={shareOpen} onClose={() => setShareOpen(false)} title={`Share “${album.title}”`}>
        <div className="modal__body">
          <p className="muted small" style={{ marginBottom: 14 }}>
            Anyone with this read-only link can browse photos in this album without signing in.
          </p>
          {shareBusy ? (
            <p className="small muted">Generating link…</p>
          ) : shareUrl ? (
            <div style={{ display: 'grid', gap: 12 }}>
              <input className="input" type="text" readOnly value={shareUrl} onFocus={(e) => e.target.select()} />
              <div className="modal__foot">
                <button type="button" className="btn btn--ghost btn--sm" style={{ color: 'var(--red)' }} onClick={handleRevokeShare}>
                  Revoke link
                </button>
                <button
                  type="button"
                  className="btn btn--dark btn--sm"
                  onClick={() => {
                    navigator.clipboard?.writeText(shareUrl);
                    showToast('Share link copied');
                  }}
                >
                  Copy link
                </button>
              </div>
            </div>
          ) : null}
        </div>
      </Modal>

      <Modal
        open={deleteAlbumOpen}
        onClose={() => { if (!deletingAlbum) setDeleteAlbumOpen(false); }}
        title="Delete album?"
      >
        <div className="modal__body">
          <p className="muted" style={{ marginBottom: 16 }}>
            Delete “{album.title}”? The album will be removed and its photos detached; the photos stay in your library.
          </p>
          {deleteAlbumError ? <div className="alert alert--error" role="alert">{deleteAlbumError}</div> : null}
          <div className="modal__foot">
            <button type="button" className="btn btn--ghost" onClick={() => setDeleteAlbumOpen(false)} disabled={deletingAlbum}>
              Cancel
            </button>
            <button type="button" className="btn btn--red" onClick={confirmDeleteAlbum} disabled={deletingAlbum}>
              {deletingAlbum ? 'Deleting…' : 'Delete album'}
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
          albumTitle={album.title}
          onOpenAlbum={onOpenAlbum}
        />
      ) : null}
    </div>
  );
}
