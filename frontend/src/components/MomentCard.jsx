import { Icon } from '../components/ui/Icon';
import { photoUrl } from '../lib/api';

const ratioOf = (photo) => {
  const meta = photo?.metadata || {};
  if (typeof photo?.ratio === 'number' && photo.ratio > 0) return photo.ratio;
  if (typeof meta.aspect_ratio === 'number' && meta.aspect_ratio > 0) return meta.aspect_ratio;
  if (typeof meta.width === 'number' && typeof meta.height === 'number' && meta.height > 0) {
    return meta.width / meta.height;
  }
  return 1;
};

const dateOf = (photo) => {
  const raw = photo?.metadata?.taken_at || photo?.date || photo?.created_at || photo?.timestamp;
  if (!raw) return '';
  const d = new Date(raw);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleDateString(undefined, {
    year: 'numeric', month: 'short', day: 'numeric',
  });
};

const placeOf = (photo) => {
  const meta = photo?.metadata || {};
  return photo?.place || meta.place || meta.location?.address || meta.location_name || '';
};

const titleOf = (photo) =>
  photo?.title || photo?.name || photo?.metadata?.title || photo?.metadata?.caption || 'Moment';

/**
 * MomentCard — masonry photo tile with thumbnail loading, favorite badge, and optional selection mode.
 */
export default function MomentCard({
  photo,
  onOpen,
  index,
  className = '',
  selectable = false,
  selected = false,
  onToggleSelect,
}) {
  if (!photo) return null;
  const src = photo.thumb_url || (photo.id ? photoUrl(photo.id, 'thumb') : '') || photo.url || photo.src || '';
  const title = titleOf(photo);
  const place = placeOf(photo);
  const date = dateOf(photo);
  const meta = [place, date].filter(Boolean).join(' · ');
  const ratio = ratioOf(photo);

  const handleClick = (event) => {
    event.preventDefault();
    event.stopPropagation();
    if (selectable) {
      onToggleSelect?.(photo);
      return;
    }
    onOpen?.(photo, index);
  };

  return (
    <button
      type="button"
      className={`moment${selected ? ' moment--selected' : ''}${className ? ` ${className}` : ''}`}
      style={{ '--ar': ratio }}
      onClick={handleClick}
      aria-label={selectable ? `Select photo: ${title}` : `Open photo: ${title}`}
      aria-pressed={selectable ? selected : undefined}
    >
      {src ? (
        <img src={src} alt={title} loading="lazy" />
      ) : (
        <span className="moment__placeholder" aria-hidden="true">
          <Icon name="image" size={24} />
        </span>
      )}
      {photo.is_favorite ? (
        <span className="moment__fav" aria-label="Favorite" title="Favorite">
          <Icon name="heartFill" size={14} />
        </span>
      ) : null}
      {selectable ? (
        <span className={`moment__check${selected ? ' is-checked' : ''}`} aria-hidden="true">
          {selected ? <Icon name="check" size={14} /> : null}
        </span>
      ) : null}
      <span className="moment__caption">
        <span className="moment__title">{title}</span>
        {meta ? <span className="moment__meta">{meta}</span> : null}
      </span>
    </button>
  );
}
