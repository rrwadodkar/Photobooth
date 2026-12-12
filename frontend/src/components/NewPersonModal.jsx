import { useEffect, useState } from 'react';
import { Modal } from './ui/Modal';
import { createPerson, enrollFaces } from '../lib/api';

/**
 * NewPersonModal — add a person and optionally enroll reference faces.
 * Props: open, onClose, onCreated(person)
 */
export default function NewPersonModal({ open, onClose, onCreated }) {
  const [name, setName] = useState('');
  const [files, setFiles] = useState([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [status, setStatus] = useState('');
  const [previews, setPreviews] = useState([]);

  useEffect(() => {
    const urls = files.map((file) => URL.createObjectURL(file));
    setPreviews(urls);
    return () => urls.forEach((url) => URL.revokeObjectURL(url));
  }, [files]);

  const reset = () => {
    setName('');
    setFiles([]);
    setError('');
    setStatus('');
    setBusy(false);
  };

  const submit = async (event) => {
    event.preventDefault();
    const trimmed = name.trim();
    if (!trimmed || busy) return;
    setBusy(true);
    setError('');
    setStatus('');
    try {
      const person = await createPerson(trimmed);
      if (files.length > 0) {
        setStatus('Enrolling faces…');
        await enrollFaces(person.id, files);
      }
      onCreated?.(person);
      reset();
      onClose?.();
    } catch (err) {
      setError(err?.message || 'Could not add that person.');
      setBusy(false);
    }
  };

  const requestClose = () => {
    if (busy) return;
    reset();
    onClose?.();
  };

  return (
    <Modal open={open} onClose={requestClose} title="Add a person">
      <form className="stack" onSubmit={submit}>
        <div className="field">
          <label className="label" htmlFor="new-person-name">Name</label>
          <input
            id="new-person-name"
            className="input"
            value={name}
            onChange={(event) => setName(event.target.value)}
            placeholder="e.g. Priya"
            maxLength={80}
            required
            autoFocus
            aria-describedby="new-person-name-hint"
          />
          <span id="new-person-name-hint" className="muted small">Names get better every time you confirm a photo.</span>
        </div>

        <div className="field" style={{ marginTop: 16 }}>
          <span className="label" id="new-person-files-label">Photos to enroll (optional)</span>
          <input
            id="new-person-files"
            type="file"
            accept="image/*"
            multiple
            className="input"
            aria-labelledby="new-person-files-label"
            onChange={(event) => setFiles(Array.from(event.target.files || []))}
          />
          {files.length > 0 ? (
            <div className="previews" style={{ gridTemplateColumns: 'repeat(4, 1fr)' }}>
              {previews.map((url, index) => (
                <img key={`${url}-${index}`} src={url} alt={`Enrollment ${index + 1}`} />
              ))}
            </div>
          ) : null}
          <span className="muted small">Clear, well-lit photos help the face match.</span>
        </div>

        {status ? <div className="alert alert--info" role="status">{status}</div> : null}
        {error ? <div className="alert alert--error" role="alert">{error}</div> : null}

        <div className="modal__foot">
          <button type="button" className="btn btn--ghost" onClick={requestClose} disabled={busy}>Cancel</button>
          <button type="submit" className="btn btn--red" disabled={busy || name.trim() === ''}>
            {busy ? 'Adding…' : 'Add person'}
          </button>
        </div>
      </form>
    </Modal>
  );
}