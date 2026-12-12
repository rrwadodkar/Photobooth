import { useEffect, useState } from 'react';
import { fetchSharedAlbum } from '../lib/api';
import MomentCard from '../components/MomentCard';
import { EmptyState } from '../components/ui/EmptyState';
import { Icon } from '../components/ui/Icon';

/**
 * ShareView — read-only public gallery opened via ?share=<token>.
 */
export default function ShareView({ token }) {
  const [album, setAlbum] = useState(null);
  const [photos, setPhotos] = useState([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [activeIndex, setActiveIndex] = useState(null);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError('');
    fetchSharedAlbum(token)
      .then((data) => {
        if (cancelled) return;
        setAlbum(data?.album || null);
        setPhotos(Array.isArray(data?.photos) ? data.photos : []);
      })
      .catch((err) => {
        if (!cancelled) setError(err?.message || 'Shared album not found.');
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => { cancelled = true; };
  }, [token]);

  const activePhoto = activeIndex !== null ? photos[activeIndex] : null;

  return (
    <div className="view" style={{ maxWidth: 1180, margin: '0 auto', padding: '40px 24px' }}>
      <div className="page-head">
        <div>
          <p className="eyebrow">Shared album</p>
          <h1>{album?.title || 'Photobooth'}</h1>
          {album?.description ? <p className="sub">{album.description}</p> : null}
        </div>
        <a className="btn btn--ghost btn--sm" href="/">Open Photobooth</a>
      </div>

      {loading ? (
        <p className="muted">Loading shared album…</p>
      ) : error ? (
        <EmptyState icon="albums" title="Unavailable" description={error} />
      ) : photos.length === 0 ? (
        <EmptyState icon="image" title="Empty album" description="No photos in this shared album." />
      ) : (
        <div className="masonry">
          {photos.map((photo, index) => (
            <MomentCard
              key={photo.id}
              photo={photo}
              index={index}
              onOpen={(_, idx) => setActiveIndex(idx)}
            />
          ))}
        </div>
      )}

      {activePhoto ? (
        <div className="viewer" role="dialog" aria-modal="true" aria-label="Shared photo viewer">
          <div className="viewer__stage" style={{ gridColumn: '1 / -1' }}>
            <div className="viewer__top">
              <button type="button" className="round-btn" onClick={() => setActiveIndex(null)} aria-label="Close">
                <Icon name="back" size={22} />
              </button>
              <span className="viewer__counter">{activeIndex + 1} / {photos.length}</span>
              <a className="round-btn" href={activePhoto.url} download aria-label="Download photo">
                <Icon name="download" size={20} />
              </a>
            </div>
            <div className="viewer__frame">
              <img className="viewer__img" src={activePhoto.url} alt="" />
            </div>
            {photos.length > 1 ? (
              <>
                <button
                  type="button"
                  className="viewer__arrow viewer__arrow--left"
                  onClick={() => setActiveIndex((activeIndex - 1 + photos.length) % photos.length)}
                  aria-label="Previous"
                >
                  <Icon name="back" size={22} />
                </button>
                <button
                  type="button"
                  className="viewer__arrow viewer__arrow--right"
                  onClick={() => setActiveIndex((activeIndex + 1) % photos.length)}
                  aria-label="Next"
                >
                  <Icon name="arrow" size={22} />
                </button>
              </>
            ) : null}
          </div>
        </div>
      ) : null}
    </div>
  );
}
