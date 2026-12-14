import { useMemo, useState } from 'react';
import { photoUrl } from '../lib/api';

function lon2x(lon, zoom) {
  return ((lon + 180) / 360) * Math.pow(2, zoom);
}

function lat2y(lat, zoom) {
  const rad = (Math.max(-85, Math.min(85, lat)) * Math.PI) / 180;
  return ((1 - Math.log(Math.tan(rad) + 1 / Math.cos(rad)) / Math.PI) / 2) * Math.pow(2, zoom);
}

/**
 * Interactive Web Mercator map displaying photo location pins over OpenStreetMap tiles.
 * Gracefully degrades to a coordinate canvas if map tiles cannot be loaded offline.
 */
export default function PlacesMap({ places = [], onOpenPlace }) {
  const geoPlaces = useMemo(
    () => places.filter((p) => typeof p.lat === 'number' && typeof p.lng === 'number' && Number.isFinite(p.lat) && Number.isFinite(p.lng) && (p.lat !== 0 || p.lng !== 0)),
    [places],
  );

  const initialCenter = useMemo(() => {
    if (geoPlaces.length === 0) return { lat: 20, lng: 0 };
    const sum = geoPlaces.reduce((acc, p) => ({ lat: acc.lat + p.lat, lng: acc.lng + p.lng }), { lat: 0, lng: 0 });
    return { lat: sum.lat / geoPlaces.length, lng: sum.lng / geoPlaces.length };
  }, [geoPlaces]);

  const [zoom, setZoom] = useState(() => (geoPlaces.length === 1 ? 11 : 3));
  const [center, setCenter] = useState(initialCenter);

  if (geoPlaces.length === 0) return null;

  const width = 900;
  const height = 340;
  const tileSize = 256;

  const cx = lon2x(center.lng, zoom) * tileSize;
  const cy = lat2y(center.lat, zoom) * tileSize;
  const minTx = Math.floor((cx - width / 2) / tileSize);
  const maxTx = Math.floor((cx + width / 2) / tileSize);
  const minTy = Math.floor((cy - height / 2) / tileSize);
  const maxTy = Math.floor((cy + height / 2) / tileSize);
  const maxTile = Math.pow(2, zoom);

  const tiles = [];
  for (let tx = minTx; tx <= maxTx; tx++) {
    for (let ty = minTy; ty <= maxTy; ty++) {
      if (ty < 0 || ty >= maxTile) continue;
      const wrappedX = ((tx % maxTile) + maxTile) % maxTile;
      tiles.push({
        key: `${zoom}-${tx}-${ty}`,
        left: tx * tileSize - (cx - width / 2),
        top: ty * tileSize - (cy - height / 2),
        url: `https://tile.openstreetmap.org/${zoom}/${wrappedX}/${ty}.png`,
      });
    }
  }

  return (
    <div className="places-map" role="region" aria-label="Places map">
      <div className="places-map__canvas">
        {tiles.map((t) => (
          <img
            key={t.key}
            src={t.url}
            alt=""
            className="places-map__tile"
            style={{ left: `${(t.left / width) * 100}%`, top: `${(t.top / height) * 100}%`, width: `${(tileSize / width) * 100}%`, height: `${(tileSize / height) * 100}%` }}
            loading="lazy"
            onError={(e) => { e.currentTarget.style.display = 'none'; }}
          />
        ))}
        {geoPlaces.map((place) => {
          const px = lon2x(place.lng, zoom) * tileSize - (cx - width / 2);
          const py = lat2y(place.lat, zoom) * tileSize - (cy - height / 2);
          if (px < -30 || px > width + 30 || py < -30 || py > height + 30) return null;
          const thumb = place.photos?.[0]?.id ? photoUrl(place.photos[0].id, 'thumb') : '';
          return (
            <button
              key={place.name}
              type="button"
              className="places-map__pin"
              style={{ left: `${(px / width) * 100}%`, top: `${(py / height) * 100}%` }}
              onClick={() => {
                setCenter({ lat: place.lat, lng: place.lng });
                onOpenPlace?.(place);
              }}
              title={`${place.name} (${place.count})`}
              aria-label={`Open ${place.name} (${place.count} photos)`}
            >
              {thumb ? <img src={thumb} alt="" /> : null}
              <span>{place.count}</span>
            </button>
          );
        })}
      </div>
      <div className="places-map__controls">
        <button type="button" className="btn btn--ghost btn--sm" onClick={() => setZoom((z) => Math.min(16, z + 1))} aria-label="Zoom in">+</button>
        <button type="button" className="btn btn--ghost btn--sm" onClick={() => setZoom((z) => Math.max(2, z - 1))} aria-label="Zoom out">−</button>
        <button
          type="button"
          className="btn btn--ghost btn--sm"
          onClick={() => {
            setCenter(initialCenter);
            setZoom(geoPlaces.length === 1 ? 11 : 3);
          }}
        >
          Reset
        </button>
      </div>
    </div>
  );
}
