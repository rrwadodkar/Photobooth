import { useEffect, useMemo, useState } from 'react';
import { useLibrary } from '../state/library';
import { getSpamAlbum, scanSpamAlbum } from '../lib/api';
import AlbumCard from '../components/AlbumCard';
import NewAlbumModal from '../components/NewAlbumModal';
import { EmptyState } from '../components/ui/EmptyState';
import { Icon } from '../components/ui/Icon';

/**
 * Albums — browse, filter, and create collections, plus inspect the Smart Spam album.
 * Props: onOpenAlbum, onCreateAlbum, onUpload
 */
export default function Albums({ onOpenAlbum, onCreateAlbum, onUpload }) {
  const lib = useLibrary();
  const albums = lib.albums ?? [];
  const loading = Boolean(lib.loading);
  const error = lib.error || '';
  const [newOpen, setNewOpen] = useState(false);
  const [filter, setFilter] = useState('all');
  const [spamCount, setSpamCount] = useState(null);
  const [spamScanning, setSpamScanning] = useState(false);

  useEffect(() => {
    let active = true;
    getSpamAlbum()
      .then((res) => {
        if (active) setSpamCount(res?.album?.count ?? res?.photos?.length ?? 0);
      })
      .catch(() => {});
    return () => { active = false; };
  }, [albums.length]);

  const handleQuickSpamScan = async () => {
    if (spamScanning) return;
    setSpamScanning(true);
    try {
      const res = await scanSpamAlbum();
      setSpamCount(res?.summary?.spam_count ?? res?.photos?.length ?? 0);
      onOpenAlbum?.({ id: 'spam', title: 'Spam' });
    } catch {
      onOpenAlbum?.({ id: 'spam', title: 'Spam' });
    } finally {
      setSpamScanning(false);
    }
  };

  const sorted = useMemo(
    () => [...albums].sort((a, b) => new Date(b?.created_at || 0) - new Date(a?.created_at || 0)),
    [albums],
  );

  const counts = useMemo(() => {
    const map = {};
    for (const album of albums) {
      map[album.id] = lib.photosForAlbum?.(album.id)?.length ?? album.count ?? 0;
    }
    return map;
  }, [albums, lib.photosForAlbum]);

  const tags = useMemo(() => {
    const set = new Set();
    for (const album of albums) {
      const tag = album.tag || album.category;
      if (tag && tag !== 'all') set.add(tag);
    }
    return Array.from(set).sort((a, b) => a.localeCompare(b));
  }, [albums]);

  const visible = useMemo(
    () => (filter === 'all' ? sorted : sorted.filter((album) => (album.tag || album.category) === filter)),
    [sorted, filter],
  );

  const featured = useMemo(() => {
    if (sorted.length === 0) return null;
    return [...sorted].sort((a, b) => (counts[b.id] || 0) - (counts[a.id] || 0))[0];
  }, [sorted, counts]);

  const coverFor = (album) => lib.coverForAlbum?.(album.id) || album.cover || null;

  return (
    <div className="view">
      <div className="page-head">
        <div>
          <h1>Albums</h1>
          <p className="sub">
            {albums.length} {albums.length === 1 ? 'album' : 'albums'} · every trip, birthday, and Sunday in between
          </p>
        </div>
        <div className="page-head__actions">
          <button type="button" className="btn btn--ghost" onClick={() => onUpload?.()}>
            <Icon name="upload" size={18} /> Upload photos
          </button>
          <button type="button" className="btn btn--red" onClick={() => setNewOpen(true)}>
            <Icon name="plus" size={18} /> New album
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
          <span className="sr-only">Loading albums…</span>
        </div>
      ) : albums.length === 0 ? (
        <EmptyState
          icon="albums"
          title="No albums yet"
          description="Create an album or upload photos and we’ll gather them into something worth keeping."
          action={
            <div className="row" style={{ justifyContent: 'center', marginTop: 16 }}>
              <button type="button" className="btn btn--dark btn--sm" onClick={() => setNewOpen(true)}>New album</button>
              <button type="button" className="btn btn--ghost btn--sm" onClick={() => onUpload?.()}>Upload photos</button>
            </div>
          }
        />
      ) : (
        <>
          {featured ? (
            <button
              type="button"
              className="album-highlight"
              onClick={() => onOpenAlbum?.(featured)}
              aria-label={`Open highlighted album ${featured.title}`}
            >
              {coverFor(featured) ? (
                <img src={coverFor(featured)} alt={featured.title} />
              ) : (
                <div className="album-highlight__empty" aria-hidden="true" />
              )}
              <div className="album-highlight__copy">
                <p className="kicker">Highlight album</p>
                <h2>{featured.title}</h2>
                <p>{featured.description || featured.desc || 'A collection worth coming back to.'}</p>
                <span className="btn">
                  Open album {counts[featured.id] || 0} {counts[featured.id] === 1 ? 'photo' : 'photos'}
                  <Icon name="arrow" size={17} />
                </span>
              </div>
            </button>
          ) : null}

          <div className="section-head" style={{ marginBottom: 20 }}>
            <div>
              <p className="kicker">All albums</p>
              <h2 style={{ fontSize: 26, marginTop: 6 }}>Find a collection</h2>
            </div>
            <div className="chips" role="group" aria-label="Filter albums">
              <button
                type="button"
                className="chip chip--soft"
                aria-pressed={filter === 'all'}
                onClick={() => setFilter('all')}
              >
                All
              </button>
              {tags.map((tag) => (
                <button
                  key={tag}
                  type="button"
                  className="chip chip--soft"
                  aria-pressed={filter === tag}
                  onClick={() => setFilter(tag)}
                >
                  {tag}
                </button>
              ))}
            </div>
          </div>

          {visible.length === 0 ? (
            <EmptyState
              icon="albums"
              title="No albums in this collection"
              description="Try a different filter to see more of your library."
              action={<button type="button" className="btn btn--ghost btn--sm" onClick={() => setFilter('all')}>Show all albums</button>}
            />
          ) : (
            <div className="album-grid album-page-grid">
              {visible.map((album) => (
                <AlbumCard
                  key={album.id}
                  album={album}
                  count={counts[album.id] || 0}
                  cover={coverFor(album)}
                  onOpen={onOpenAlbum}
                />
              ))}
            </div>
          )}

          <div className="spam-banner" role="region" aria-label="Smart Spam Album">
            <div>
              <p className="kicker">Smart filter</p>
              <h3>Spam &amp; Clutter ({spamCount ?? 0})</h3>
              <p className="muted small" style={{ marginTop: 4 }}>
                Memes, screenshots, receipts, and images without detected faces — originals stay untouched until trashed.
              </p>
            </div>
            <div className="spam-banner__actions">
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                disabled={spamScanning}
                onClick={handleQuickSpamScan}
              >
                <Icon name="search" size={16} /> {spamScanning ? 'Scanning…' : 'Scan images for spam'}
              </button>
              <button
                type="button"
                className="btn btn--dark btn--sm"
                onClick={() => onOpenAlbum?.({ id: 'spam', title: 'Spam' })}
              >
                Open Spam album
              </button>
            </div>
          </div>
        </>
      )}

      <NewAlbumModal
        open={newOpen}
        onClose={() => setNewOpen(false)}
        onCreated={(album) => {
          lib.refresh?.();
          onOpenAlbum?.(album);
        }}
      />
    </div>
  );
}