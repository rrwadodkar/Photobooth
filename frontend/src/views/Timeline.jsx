import { useMemo, useState } from 'react';
import { useLibrary } from '../state/library';
import { authPhotoUrl } from '../lib/api';
import MomentCard from '../components/MomentCard';
import { EmptyState } from '../components/ui/EmptyState';
import { Icon } from '../components/ui/Icon';

const whenLabel = (value) => {
  if (!value) return 'Undated';
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return 'Undated';
  return d.toLocaleDateString(undefined, { month: 'short', year: 'numeric' });
};

const monthKeyAndLabel = (photo) => {
  const raw = photo?.metadata?.taken_at || photo?.date || photo?.created_at;
  const d = raw ? new Date(raw) : null;
  if (!d || Number.isNaN(d.getTime())) return ['undated', 'Undated'];
  const key = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`;
  const label = d.toLocaleDateString(undefined, { month: 'long', year: 'numeric' });
  return [key, label];
};

const fullDate = (value) => {
  if (!value) return '';
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleDateString(undefined, {
    year: 'numeric', month: 'short', day: 'numeric',
  });
};

/**
 * Timeline — chronological Photos (grouped by month) or Albums.
 */
export default function Timeline({ onOpenAlbum, onOpenPhoto }) {
  const lib = useLibrary();
  const albums = lib.albums ?? [];
  const photos = lib.photos ?? [];
  const loading = Boolean(lib.loading);
  const error = lib.error || '';
  const [mode, setMode] = useState('photos'); // 'photos' | 'albums'

  const sorted = useMemo(
    () => [...albums].sort((a, b) => new Date(b?.created_at || 0) - new Date(a?.created_at || 0)),
    [albums],
  );

  const sortedPhotos = useMemo(
    () => [...photos].sort((a, b) => {
      const da = new Date(a?.metadata?.taken_at || a?.created_at || 0).getTime();
      const db = new Date(b?.metadata?.taken_at || b?.created_at || 0).getTime();
      return db - da;
    }),
    [photos],
  );

  const monthGroups = useMemo(() => {
    const map = new Map();
    for (const p of sortedPhotos) {
      const [key, label] = monthKeyAndLabel(p);
      if (!map.has(key)) map.set(key, { key, label, photos: [] });
      map.get(key).photos.push({
        ...p,
        url: authPhotoUrl(p),
      });
    }
    return Array.from(map.values());
  }, [sortedPhotos]);

  const counts = useMemo(() => {
    const map = {};
    for (const album of albums) {
      map[album.id] = lib.photosForAlbum?.(album.id)?.length ?? album.count ?? 0;
    }
    return map;
  }, [albums, lib.photosForAlbum]);

  const coverFor = (album) => lib.coverForAlbum?.(album.id) || album.cover || null;

  return (
    <div className="view">
      <div className="page-head">
        <div>
          <h1>Timeline</h1>
          <p className="sub">
            {mode === 'photos'
              ? 'Every photo ordered by capture or upload date, grouped by month.'
              : 'Every album, in the order it happened.'}
          </p>
        </div>
        <div className="segmented" role="group" aria-label="Timeline view mode">
          <button
            type="button"
            aria-pressed={mode === 'photos'}
            onClick={() => setMode('photos')}
          >
            Photos
          </button>
          <button
            type="button"
            aria-pressed={mode === 'albums'}
            onClick={() => setMode('albums')}
          >
            Albums
          </button>
        </div>
      </div>

      {error ? (
        <div className="alert alert--error" role="alert">
          {error}
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => lib.refresh?.()}>Try again</button>
        </div>
      ) : null}

      {loading ? (
        <div className="timeline" aria-hidden="true">
          {Array.from({ length: 5 }).map((_, index) => (
            <div key={index} className="tl-item">
              <div className="skeleton" style={{ height: 24, width: 80 }} />
              <span className="tl-mark skeleton" style={{ width: 10, height: 10 }} />
              <div className="skeleton tl-thumb" style={{ width: 112, height: 84 }} />
              <div className="tl-body">
                <div className="skeleton" style={{ height: 16, width: '40%' }} />
                <div className="skeleton" style={{ height: 12, width: '60%', marginTop: 8 }} />
              </div>
              <div className="skeleton" style={{ height: 12, width: 70 }} />
            </div>
          ))}
          <span className="sr-only">Loading timeline…</span>
        </div>
      ) : mode === 'photos' ? (
        monthGroups.length === 0 ? (
          <EmptyState
            icon="timeline"
            title="No photos yet"
            description="Photos you upload or scan will appear here in date order."
          />
        ) : (
          <div style={{ display: 'grid', gap: 32 }}>
            {monthGroups.map((group) => (
              <section key={group.key} className="timeline-month">
                <div className="timeline-month__head">
                  <h2>{group.label}</h2>
                  <span className="small muted">{group.photos.length} {group.photos.length === 1 ? 'photo' : 'photos'}</span>
                </div>
                <div className="masonry">
                  {group.photos.map((photo, idx) => (
                    <MomentCard
                      key={photo.id}
                      photo={photo}
                      index={idx}
                      onOpen={(item) => onOpenPhoto?.(item, sortedPhotos.map((p) => ({ ...p, url: authPhotoUrl(p) })))}
                    />
                  ))}
                </div>
              </section>
            ))}
          </div>
        )
      ) : sorted.length === 0 ? (
        <EmptyState
          icon="timeline"
          title="No albums yet"
          description="Albums you create will appear here in date order."
        />
      ) : (
        <div className="timeline">
          {sorted.map((album) => {
            const cover = coverFor(album);
            const count = counts[album.id] || 0;
            return (
              <button
                key={album.id}
                type="button"
                className="tl-item"
                onClick={() => onOpenAlbum?.(album)}
                aria-label={`Open album ${album.title}`}
              >
                <div className="tl-date">{whenLabel(album.created_at)}</div>
                <span className="tl-mark" aria-hidden="true" />
                {cover ? (
                  <img className="tl-thumb" src={cover} alt="" loading="lazy" />
                ) : (
                  <span className="tl-thumb tl-thumb--empty" aria-hidden="true" />
                )}
                <div className="tl-body">
                  <h3>{album.title}</h3>
                  <p>{album.description || album.desc || 'No description yet.'}</p>
                </div>
                <span className="tl-count">{count} {count === 1 ? 'photo' : 'photos'}</span>
                <span className="tl-arrow" aria-hidden="true"><Icon name="arrow" size={18} /></span>
              </button>
            );
          })}
        </div>
      )}

      {!loading && mode === 'albums' && sorted.length > 0 ? (
        <p className="muted small" style={{ textAlign: 'center', marginTop: 24 }}>
          {sorted.reduce((total, album) => total + (counts[album.id] || 0), 0)} photos kept across {sorted.length} {sorted.length === 1 ? 'album' : 'albums'}
        </p>
      ) : null}
    </div>
  );
}
