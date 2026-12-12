import { Avatar } from './ui/Avatar';

/**
 * PersonCard — the prototype people tile.
 * Accepts either a person object or flattened props so both call styles work.
 */
export default function PersonCard({
  person,
  onOpen,
  name,
  note,
  count,
  avatar,
  id,
  className = '',
}) {
  const p = person || {};
  const label = name || p.name || 'Unknown person';
  const subtitle = note ?? p.note ?? p.relationship ?? 'In your library';
  const photoCount = count ?? p.count ?? 0;
  const image = avatar ?? p.avatar ?? p.photo ?? null;
  const personId = id ?? p.id;
  const open = (event) => {
    event.preventDefault();
    event.stopPropagation();
    onOpen?.({ ...p, id: personId, name: label });
  };

  return (
    <button
      type="button"
      className={`person-card${className ? ` ${className}` : ''}`}
      onClick={open}
      aria-label={`Open ${label}`}
    >
      <span className="person-card__avatar" style={{ display: 'block' }}>
        <Avatar src={image} name={label} size={72} />
      </span>
      <h3>{label}</h3>
      <p>{subtitle}</p>
      <span className="person-card__foot">
        <span className="dot" aria-hidden="true" />
        {photoCount} {photoCount === 1 ? 'photo' : 'photos'} recognized
      </span>
    </button>
  );
}