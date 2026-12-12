import { useState } from 'react';
import { Modal } from './ui/Modal';
import { createAlbum } from '../lib/api';

/**
 * NewAlbumModal — accessible create-album form.
 * Props: open, onClose, onCreated(album)
 */
export default function NewAlbumModal({ open, onClose, onCreated }) {
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const reset = () => {
    setTitle('');
    setDescription('');
    setError('');
    setBusy(false);
  };

  const submit = async (event) => {
    event.preventDefault();
    const trimmed = title.trim();
    if (!trimmed || busy) return;
    setBusy(true);
    setError('');
    try {
      const album = await createAlbum(trimmed, description.trim() || undefined);
      onCreated?.(album);
      reset();
      onClose?.();
    } catch (err) {
      setError(err?.message || 'Could not create that album.');
      setBusy(false);
    }
  };

  const requestClose = () => {
    if (busy) return;
    reset();
    onClose?.();
  };

  return (
    <Modal open={open} onClose={requestClose} title="New album">
      <form className="stack" onSubmit={submit}>
        <div className="field">
          <label className="label" htmlFor="new-album-title">Album title</label>
          <input
            id="new-album-title"
            className="input"
            value={title}
            onChange={(event) => setTitle(event.target.value)}
            placeholder="e.g. Weekend in Copenhagen"
            maxLength={120}
            required
            autoFocus
            aria-describedby="new-album-title-hint"
          />
          <span id="new-album-title-hint" className="muted small">A name you’ll recognize months from now.</span>
        </div>

        <div className="field" style={{ marginTop: 16 }}>
          <label className="label" htmlFor="new-album-description">
            Description <span className="muted small">(optional)</span>
          </label>
          <textarea
            id="new-album-description"
            className="input"
            rows={3}
            value={description}
            onChange={(event) => setDescription(event.target.value)}
            placeholder="A few words about this album"
            maxLength={500}
          />
        </div>

        {error ? <div className="alert alert--error" role="alert">{error}</div> : null}

        <div className="modal__foot">
          <button type="button" className="btn btn--ghost" onClick={requestClose} disabled={busy}>Cancel</button>
          <button type="submit" className="btn btn--red" disabled={busy || title.trim() === ''}>
            {busy ? 'Creating…' : 'Create album'}
          </button>
        </div>
      </form>
    </Modal>
  );
}