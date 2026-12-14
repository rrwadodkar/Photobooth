import { useMemo } from 'react';
import { useLibrary } from '../state/library';
import { photoUrl } from '../lib/api';
import PlacesMap from '../components/PlacesMap';
import { EmptyState } from '../components/ui/EmptyState';
import { Icon } from '../components/ui/Icon';

const srcOf = (photo) => (photo?.id ? photoUrl(photo.id, 'thumb') : '') || photo?.url || '';

const dateLabel = (value) => {
  if (!value) return '';
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleDateString(undefined, {
    year: 'numeric', month: 'short', day: 'numeric',
  });
};

/**
 * Places — only locations actually present in photo metadata.
 * No synthetic pins or map guesses.
 * Prop: onOpenPhoto(photo, photosInPlace)
 */
export default function Places({ onOpenPhoto }) {
  const lib = useLibrary();
  const photos = lib.photos ?? [];
  const loading = Boolean(lib.loading);
  const error = lib.error || '';

  const places = useMemo(() => {
    const groups = new Map();
    for (const photo of photos) {
      const meta = photo.metadata || {};
      const loc = meta.location || {};
      const rawLat = loc.lat ?? meta.gps?.lat ?? meta.lat;
      const rawLng = loc.lng ?? loc.lon ?? meta.gps?.lng ?? meta.lng ?? meta.longitude;
      const hasCoords = typeof rawLat === 'number' && typeof rawLng === 'number'
        && Number.isFinite(rawLat) && Number.isFinite(rawLng)
        && (rawLat !== 0 || rawLng !== 0);
      const lat = hasCoords ? rawLat : undefined;
      const lng = hasCoords ? rawLng : undefined;
      const name = loc.address
        || loc.name
        || meta.place
        || meta.location_name
        || (hasCoords
          ? `${lat.toFixed(2)}, ${lng.toFixed(2)}`
          : '');
      if (!name) continue;
      const key = String(name);
      if (!groups.has(key)) {
        groups.set(key, { name: String(name), lat, lng, photos: [] });
      }
      groups.get(key).photos.push(photo);
    }

    return Array.from(groups.values())
      .map((place) => {
        const list = [...place.photos].sort((a, b) => new Date(b?.created_at || 0) - new Date(a?.created_at || 0));
        const dates = list.map((photo) => new Date(photo?.created_at).getTime()).filter((time) => Number.isFinite(time));
        return {
          ...place,
          photos: list,
          count: list.length,
          latest: dates.length ? new Date(Math.max(...dates)) : null,
          earliest: dates.length ? new Date(Math.min(...dates)) : null,
        };
      })
      .sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
  }, [photos]);

  const totalWithPlaces = places.reduce((total, place) => total + place.count, 0);

  return (
    <div className="view">
      <div className="page-head">
        <div>
          <h1>Places</h1>
          <p className="sub">
            {places.length > 0
              ? `${places.length} ${places.length === 1 ? 'place' : 'places'} · ${totalWithPlaces} ${totalWithPlaces === 1 ? 'photo' : 'photos'} with location data`
              : 'Locations gathered from the GPS and metadata your photos actually contain.'}
          </p>
        </div>
      </div>

      {error ? (
        <div className="alert alert--error" role="alert">
          {error}
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => lib.refresh?.()}>Try again</button>
        </div>
      ) : null}

      {loading ? (
        <div className="album-grid" aria-hidden="true">
          {Array.from({ length: 3 }).map((_, index) => (
            <div key={index} className="album-card">
              <div className="album-cover skeleton" style={{ aspectRatio: '4 / 3' }} />
              <div className="album-body">
                <div className="skeleton" style={{ height: 16, width: '70%' }} />
                <div className="skeleton" style={{ height: 12, width: '45%', marginTop: 8 }} />
              </div>
            </div>
          ))}
          <span className="sr-only">Loading places…</span>
        </div>
      ) : places.length === 0 ? (
        <EmptyState
          icon="map"
          title="No places yet"
          description="We don’t guess where a photo was taken. Add photos with GPS or location metadata and your places will gather here."
          action={<span className="muted small">No map pins are fabricated.</span>}
        />
      ) : (
        <>
          <PlacesMap places={places} onOpenPlace={(place) => onOpenPhoto?.(place.photos[0], place.photos)} />
          <div className="album-grid">
            {places.map((place) => {
              const cover = srcOf(place.photos[0]);
              const range = place.earliest && place.latest
                ? `${dateLabel(place.earliest)} – ${dateLabel(place.latest)}`
                : dateLabel(place.latest || place.earliest);
              const coords = typeof place.lat === 'number' && typeof place.lng === 'number'
                ? `${place.lat.toFixed(4)}, ${place.lng.toFixed(4)}`
                : '';
              return (
                <button
                  key={place.name}
                  type="button"
                  className="album-card"
                  onClick={() => onOpenPhoto?.(place.photos[0], place.photos)}
                  aria-label={`Open a photo from ${place.name}`}
                >
                  <div className="album-cover">
                    {cover ? <img src={cover} alt={place.name} loading="lazy" /> : null}
                    <span className="album-badge">Place</span>
                    <span className="album-count">{place.count} {place.count === 1 ? 'photo' : 'photos'}</span>
                  </div>
                  <div className="album-body">
                    <div className="album-body__main">
                      <h3>{place.name}</h3>
                      <p>
                        {range}
                        {coords ? ` · ${coords}` : ''}
                      </p>
                    </div>
                    <span className="album-arrow" aria-hidden="true"><Icon name="arrow" size={17} /></span>
                  </div>
                </button>
              );
            })}
          </div>
          <p className="muted small" style={{ marginTop: 20 }}>
            Locations come from photo metadata. Photos without GPS or location data are intentionally left out.
          </p>
        </>
      )}
    </div>
  );
}