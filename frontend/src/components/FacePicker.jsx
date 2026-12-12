import { useMemo, useState } from 'react';
import { Icon } from './ui/Icon';
import { Avatar } from './ui/Avatar';
import { createPerson, faceCropUrl, personAvatarUrl } from '../lib/api';

/**
 * FacePicker — used by the Lightbox to assign a detected face to a person.
 * Lists the people directory with face thumbnails, name search, and create-new action.
 */
export default function FacePicker({ people = [], selectedFace = null, onPick, onClose }) {
  const [search, setSearch] = useState('');
  const [name, setName] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const filteredPeople = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return people;
    return people.filter((p) => (p.name || '').toLowerCase().includes(q));
  }, [people, search]);

  const submitNew = async (event) => {
    event.preventDefault();
    const trimmed = name.trim();
    if (!trimmed || busy) return;
    setBusy(true);
    setError('');
    try {
      const created = await createPerson(trimmed);
      onPick?.(created.id, created);
      setName('');
    } catch (err) {
      setError(err?.message || 'Could not create that person.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="face-picker" role="dialog" aria-modal="false" aria-label="Identify this face">
      <div className="face-picker__head">
        <div className="face-picker__head-title">
          {selectedFace?.id ? (
            <img
              className="face-picker__target"
              src={faceCropUrl(selectedFace.id)}
              alt=""
              onError={(e) => { e.currentTarget.style.display = 'none'; }}
            />
          ) : null}
          <span>Identify this face</span>
        </div>
        <button type="button" className="round-btn" onClick={() => onClose?.()} aria-label="Close identify picker">
          <Icon name="close" size={18} />
        </button>
      </div>

      {people.length > 0 ? (
        <div className="face-picker__search">
          <Icon name="search" size={14} />
          <label className="sr-only" htmlFor="face-picker-search">Search existing people</label>
          <input
            id="face-picker-search"
            type="search"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            placeholder="Search people by name…"
            autoComplete="off"
          />
          {search ? (
            <button
              type="button"
              className="face-picker__clear"
              onClick={() => setSearch('')}
              aria-label="Clear people search"
            >
              <Icon name="close" size={13} />
            </button>
          ) : null}
        </div>
      ) : null}

      <div className="face-picker__list">
        {people.length === 0 ? (
          <p className="face-picker__empty">No people yet. Add a name below.</p>
        ) : filteredPeople.length === 0 ? (
          <p className="face-picker__empty">No one matching “{search.trim()}”.</p>
        ) : (
          filteredPeople.map((person) => {
            const thumbSrc = person.avatar || person.photo_url || person.avatar_url || personAvatarUrl(person.id);
            return (
              <button
                key={person.id}
                type="button"
                className="face-picker__item"
                onClick={() => onPick?.(person.id, person)}
                title={`Tag as ${person.name}`}
              >
                <Avatar src={thumbSrc} name={person.name} size={52} />
                <span className="face-picker__name">{person.name}</span>
              </button>
            );
          })
        )}
      </div>

      <form className="face-picker__new" onSubmit={submitNew}>
        <label className="sr-only" htmlFor="face-picker-new-name">New person’s name</label>
        <input
          id="face-picker-new-name"
          className="input"
          value={name}
          onChange={(event) => setName(event.target.value)}
          placeholder="New person’s name"
          autoComplete="off"
        />
        <button type="submit" className="btn btn--dark btn--sm" disabled={busy || name.trim() === ''}>
          <Icon name="plus" size={16} />
          {busy ? 'Adding…' : 'Create'}
        </button>
      </form>

      {error ? <p className="face-picker__error" role="alert">{error}</p> : null}
    </div>
  );
}

export { FacePicker };