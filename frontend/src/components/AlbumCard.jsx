import { Icon } from '../components/ui/Icon';

/**
 * AlbumCard — the prototype album tile.
 * Props:
 *   album    { id, title, description|desc, tag|category, count, cover }
 *   onOpen   (album) => void
 *   featured boolean — renders the large two-column featured variant
 */
export default function AlbumCard({
  album,
  onOpen,
  featured = false,
  count,
  cover,
  tag,
  description,
  className = '',
}) {
  const a = album || {};
  const title = a.title || 'Untitled album';
  const desc = a.description ?? a.desc ?? description ?? '';
  const photoCount = count ?? a.count ?? 0;
  const image = cover ?? a.cover ?? '';
  const tagLabel = a.tag ?? a.category ?? tag ?? '';
  const handled = (event) => {
    event.preventDefault();
    event.stopPropagation();
    onOpen?.(a);
  };

  return (
    <button
      type="button"
      className={`album-card${featured ? ' album-card--featured' : ''}${className ? ` ${className}` : ''}`}
      onClick={handled}
      aria-label={`Open album: ${title}`}
    >
      <div className="album-cover">
        {image ? (
          <img src={image} alt={title} loading="lazy" />
        ) : (
          <div className="album-cover__empty" role="img" aria-label={`No cover photo for ${title}`}>
            <Icon name="image" size={26} />
          </div>
        )}
        {tagLabel ? <span className="album-badge">{tagLabel}</span> : null}
        <span className="album-count">{photoCount} {photoCount === 1 ? 'photo' : 'photos'}</span>
      </div>
      <div className="album-body">
        <div className="album-body__main">
          <h3>{title}</h3>
          {desc ? <p>{desc}</p> : null}
        </div>
        <span className="album-arrow" aria-hidden="true">
          <Icon name="arrow" size={17} />
        </span>
      </div>
    </button>
  );
}