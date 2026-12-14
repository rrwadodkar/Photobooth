import { useEffect, useMemo, useRef, useState } from 'react';
import { Modal } from './ui/Modal';
import { Dropzone } from './ui/Dropzone';
import Icon from './ui/Icon';
import { uploadPhoto } from '../lib/api';
import { useLibrary } from '../state/library';

/**
 * UploadModal — real sequential uploads with per-file progress.
 * Props: open, onClose, albumId, onUploaded(count), folderRequest
 */
export default function UploadModal({ open, onClose, albumId, onUploaded, folderRequest = 0 }) {
  const { albums = [], createAlbum } = useLibrary();
  const [files, setFiles] = useState([]);
  const [uploading, setUploading] = useState(false);
  const [progress, setProgress] = useState({ done: 0, total: 0, label: '', pct: 0 });
  const [error, setError] = useState('');
  const [done, setDone] = useState('');
  const [targetAlbum, setTargetAlbum] = useState(albumId || '');
  const [objectUrls, setObjectUrls] = useState([]);
  const folderInputRef = useRef(null);
  const [folderInfo, setFolderInfo] = useState('');
  const [folderCreating, setFolderCreating] = useState(false);

  useEffect(() => {
    if (!albumId) setTargetAlbum((current) => current || albums[0]?.id || '');
  }, [albumId, albums]);

  useEffect(() => {
    const urls = files.slice(0, 24).map((file) => URL.createObjectURL(file));
    setObjectUrls(urls);
    return () => urls.forEach((url) => URL.revokeObjectURL(url));
  }, [files]);

  useEffect(() => {
    if (!open) {
      setFiles([]);
      setError('');
      setDone('');
      setUploading(false);
      setFolderInfo('');
      setFolderCreating(false);
    }
  }, [open]);

  useEffect(() => {
    if (open && folderRequest > 0) folderInputRef.current?.click();
  }, [open, folderRequest]);

  const previews = useMemo(() => objectUrls, [objectUrls]);

  const fileKey = (file) => `${file.name}:${file.size}:${file.lastModified}`;
  const isVideoFile = (file) => file.type.startsWith('video/') || /\.(mp4|m4v|mov|webm|mkv|3gp|3g2|avi)$/i.test(file.name);
  const isMediaFile = (file) =>
    file.type.startsWith('image/') ||
    /\.(jpe?g|png|webp|gif)$/i.test(file.name) ||
    isVideoFile(file);

  const appendFiles = (incoming, { silentNonImage = false } = {}) => {
    const all = Array.from(incoming || []);
    const list = all.filter(isMediaFile);
    if (!silentNonImage && list.length !== all.length) {
      setError('Some files were skipped because they are not supported images or videos.');
    } else {
      setError('');
    }
    setFiles((current) => {
      const seen = new Set(current.map(fileKey));
      const additions = list.filter((file) => {
        const key = fileKey(file);
        if (seen.has(key)) return false;
        seen.add(key);
        return true;
      });
      return [...current, ...additions];
    });
    setDone('');
    setFolderInfo('');
    return list.length;
  };

  const handleFiles = (incoming) => appendFiles(incoming);

  const removeFile = (index) => {
    setFiles((current) => current.filter((_, i) => i !== index));
  };

  const clearFiles = () => {
    setFiles([]);
    setFolderInfo('');
    setError('');
    setDone('');
  };

  const handleFolderFiles = async (event) => {
    const input = event.target;
    const all = Array.from(input.files || []);
    input.value = '';
    if (all.length === 0) return;
    const images = all.filter(isMediaFile);
    const skipped = all.length - images.length;
    if (images.length === 0) {
      setError('No supported images or videos found in that folder.');
      return;
    }
    const existing = new Set(files.map(fileKey));
    const additions = images.filter((file) => !existing.has(fileKey(file)));
    if (additions.length === 0) {
      setFolderInfo('Those photos are already in the queue.');
      return;
    }
    setFiles((current) => [...current, ...additions]);
    setDone('');
    const folderName = images[0]?.webkitRelativePath?.split('/')[0] || 'Imported folder';
    setFolderCreating(true);
    setFolderInfo('Creating album…');
    try {
      const base = folderName.length > 60 ? `${folderName.slice(0, 57)}...` : folderName;
      let name = base;
      let suffix = 2;
      const taken = new Set(albums.map((album) => (album.title || '').toLowerCase()));
      while (taken.has(name.toLowerCase())) {
        name = `${base} (${suffix++})`;
      }
      const album = await createAlbum(name, `Photos imported from ${folderName}`);
      setTargetAlbum(album.id);
      setFolderInfo(
        `${additions.length} new photo${additions.length === 1 ? '' : 's'} from "${folderName}" · album "${name}"`
        + (skipped ? ` · ${skipped} non-image skipped` : ''),
      );
    } catch (err) {
      setError(`Could not create the import album: ${err?.message || ''}`);
      setTargetAlbum('');
    } finally {
      setFolderCreating(false);
    }
  };

  const start = async () => {
    if (!targetAlbum) {
      setError('Choose an album to add these photos to.');
      return;
    }
    if (files.length === 0 || uploading) return;
    setUploading(true);
    setError('');
    setDone('');
    const failures = [];
    let succeeded = 0;
    let duplicates = 0;
    for (let i = 0; i < files.length; i += 1) {
      setProgress({
        done: i,
        total: files.length,
        label: `Uploading ${i + 1} of ${files.length}: ${files[i].name}`,
        pct: Math.round((i / files.length) * 100),
      });
      try {
        await uploadPhoto(targetAlbum, files[i], {
          onProgress: (filePct) => {
            const overall = Math.round(((i + filePct / 100) / files.length) * 100);
            setProgress({
              done: i,
              total: files.length,
              label: `Uploading ${i + 1} of ${files.length}: ${files[i].name} (${filePct}%)`,
              pct: overall,
            });
          },
        });
        succeeded += 1;
      } catch (err) {
        if (err?.status === 409) {
          duplicates += 1;
        } else {
          failures.push(`${files[i].name}: ${err?.message || 'upload failed'}`);
        }
      }
      setProgress({
        done: i + 1,
        total: files.length,
        label: `Uploaded ${i + 1} of ${files.length}`,
        pct: Math.round(((i + 1) / files.length) * 100),
      });
    }
    setUploading(false);
    if (failures.length === 0) {
      const dupNote = duplicates > 0 ? ` (${duplicates} duplicate${duplicates === 1 ? '' : 's'} skipped)` : '';
      setDone(`${succeeded} ${succeeded === 1 ? 'photo' : 'photos'} added to your library${dupNote}.`);
      onUploaded?.(succeeded);
      if (duplicates === 0) close();
    } else {
      setError(
        `${failures.length} ${failures.length === 1 ? 'file failed' : 'files failed'}. `
        + failures.slice(0, 3).join(' · ')
        + (failures.length > 3 ? ' …' : ''),
      );
    }
  };

  const close = () => {
    setFiles([]);
    setError('');
    setDone('');
    onClose?.();
  };

  return (
    <Modal open={open} onClose={close} title="Add photos">
      <div className="modal__body">
        {!albumId ? (
          <div className="field" style={{ marginBottom: 16 }}>
            <label className="label" htmlFor="upload-album">Album</label>
            <select
              id="upload-album"
              className="input"
              value={targetAlbum}
              onChange={(event) => setTargetAlbum(event.target.value)}
            >
              <option value="">Choose an album…</option>
              {albums.map((album) => (
                <option key={album.id} value={album.id}>{album.title}</option>
              ))}
            </select>
          </div>
        ) : null}

        <Dropzone onFiles={handleFiles} multiple />

        <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap', margin: '10px 0' }}>
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => folderInputRef.current?.click()}>
            <Icon name="folder" size={16} /> Choose folder
          </button>
          <span className="muted small">
            {folderInfo || 'Import every photo from a local folder (C:, D:, etc.).'}
          </span>
          {files.length > 0 ? (
            <button type="button" className="text-link small" onClick={clearFiles}>Clear</button>
          ) : null}
        </div>
        <input
          ref={folderInputRef}
          type="file"
          multiple
          hidden
          webkitdirectory=""
          onChange={handleFolderFiles}
        />

        {files.length > 0 ? (
          <>
            <div className="previews" aria-label="Selected photos">
            {files.slice(0, 24).map((file, index) => (
              <div key={`${file.name}-${file.size}-${index}`} style={{ position: 'relative' }}>
                {isVideoFile(file) ? (
                  previews[index] ? (
                    <video src={previews[index]} muted playsInline preload="metadata" style={{ width: '100%', height: '100%', objectFit: 'cover', borderRadius: 10 }} />
                  ) : null
                ) : (
                  previews[index] ? <img src={previews[index]} alt={file.name} /> : null
                )}
                {isVideoFile(file) ? (
                  <span style={{ position: 'absolute', bottom: 4, left: 4, background: 'rgba(0,0,0,.72)', color: '#fff', fontSize: 10, fontWeight: 600, padding: '2px 5px', borderRadius: 4 }}>
                    VIDEO
                  </span>
                ) : null}
                <button
                  type="button"
                  className="round-btn"
                  style={{ position: 'absolute', top: 4, right: 4, width: 24, height: 24, background: 'rgba(20,18,15,.7)', color: '#fff' }}
                  onClick={() => removeFile(index)}
                  aria-label={`Remove ${file.name}`}
                >
                  <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" aria-hidden="true">
                    <path d="m6 6 12 12M18 6 6 18" />
                  </svg>
                </button>
              </div>
            ))}
          </div>
            {files.length > 24 ? (
              <div className="muted small" style={{ marginTop: 8 }}>
                +{files.length - 24} more photo{files.length - 24 === 1 ? '' : 's'} — all will be uploaded.
              </div>
            ) : null}
          </>
        ) : null}

        {progress.total > 0 ? (
          <div className="progress" role="group" aria-label="Upload progress">
            <div className="progress__bar">
              <div
                className="progress__fill"
                style={{ width: `${progress.pct}%` }}
                aria-valuenow={progress.pct}
                aria-valuemin={0}
                aria-valuemax={100}
                role="progressbar"
              />
            </div>
            <div className="progress__label">
              <span>{progress.label}</span>
              <span>{progress.done}/{progress.total}</span>
            </div>
          </div>
        ) : null}

        {done ? <div className="alert alert--success" role="status">✓ {done}</div> : null}
        {error ? <div className="alert alert--error" role="alert">{error}</div> : null}
      </div>
      <div className="modal__foot">
        <button type="button" className="btn btn--ghost" onClick={close} disabled={uploading}>
          {done ? 'Done' : 'Cancel'}
        </button>
        {!done ? (
          <button
            type="button"
            className="btn btn--red"
            onClick={start}
            disabled={uploading || folderCreating || files.length === 0 || !targetAlbum}
          >
            {uploading ? 'Uploading…' : folderCreating ? 'Creating album…' : `Upload ${files.length} ${files.length === 1 ? 'photo' : 'photos'}`}
          </button>
        ) : null}
      </div>
    </Modal>
  );
}