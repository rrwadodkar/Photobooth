import { useEffect, useMemo, useState } from 'react';
import { useLibrary } from '../state/library';
import { authPhotoUrl, fetchPersonPhotos, searchPhotos } from '../lib/api';
import AlbumCard from '../components/AlbumCard';
import MomentCard from '../components/MomentCard';
import PersonCard from '../components/PersonCard';
import { EmptyState } from '../components/ui/EmptyState';
import { Icon } from '../components/ui/Icon';

const srcOf = (photo) => authPhotoUrl(photo);

const dateOf = (value) => {
  if (!value) return '';
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleDateString(undefined, {
    year: 'numeric', month: 'short', day: 'numeric',
  });
};

const titleOf = (photo) =>
  photo?.title
  || photo?.metadata?.title
  || photo?.metadata?.caption
  || `Photo from ${dateOf(photo?.created_at) || 'your library'}`;

const placeOf = (photo) => {
  const meta = photo?.metadata || {};
  return photo?.place || meta.place || meta.location?.address || meta.location_name || '';
};

const ratioOf = (photo) => {
  const meta = photo?.metadata || {};
  if (typeof meta.aspect_ratio === 'number' && meta.aspect_ratio > 0) return meta.aspect_ratio;
  if (typeof meta.width === 'number' && typeof meta.height === 'number' && meta.height > 0) {
    return meta.width / meta.height;
  }
  return 1;
};

const textOf = (...parts) => parts
  .filter((part) => part !== undefined && part !== null && part !== '')
  .join(' ')
  .toLowerCase();

/**
 * Search — live results across albums, photos, and people.
 * Props: query (controlled), onOpenAlbum, onOpenPerson, onOpenPhoto, onClear
 */
export default function Search({ query, onOpenAlbum, onOpenPerson, onOpenPhoto, onClear }) {
  const lib = useLibrary();
  const albums = lib.albums ?? [];
  const photos = lib.photos ?? [];
  const people = lib.people ?? [];
  const loading = Boolean(lib.loading);
  const error = lib.error || '';

  const isControlled = query !== undefined;
  const [internalQuery, setInternalQuery] = useState('');
  const rawQuery = (isControlled ? query : internalQuery) ?? '';
  const [tab, setTab] = useState('all');
  const [favOnly, setFavOnly] = useState(false);
  const [filterPersonId, setFilterPersonId] = useState('');
  const [filterAlbumId, setFilterAlbumId] = useState('');
  const [remotePhotos, setRemotePhotos] = useState(null);

  const q = rawQuery.trim().toLowerCase();
  const hasFilters = Boolean(q || favOnly || filterPersonId || filterAlbumId);

  useEffect(() => {
    if (!hasFilters) {
      setRemotePhotos(null);
      return undefined;
    }
    let cancelled = false;
    const timer = window.setTimeout(() => {
      searchPhotos({
        q: rawQuery.trim() || undefined,
        personId: filterPersonId || undefined,
        albumId: filterAlbumId || undefined,
        favorite: favOnly || undefined,
      })
        .then((res) => {
          if (!cancelled && Array.isArray(res)) setRemotePhotos(res);
        })
        .catch(() => {
          if (!cancelled) setRemotePhotos(null);
        });
    }, 180);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [hasFilters, rawQuery, filterPersonId, filterAlbumId, favOnly]);

  const albumResults = useMemo(() => {
    if (!q) return [];
    return albums
      .filter((album) => textOf(album.title, album.description, album.desc, album.tag, album.category).includes(q))
      .sort((a, b) => new Date(b?.created_at || 0) - new Date(a?.created_at || 0));
  }, [albums, q]);

  const photoResults = useMemo(() => {
    if (!hasFilters) return [];
    if (Array.isArray(remotePhotos)) {
      return [...remotePhotos].sort((a, b) => new Date(b?.created_at || 0) - new Date(a?.created_at || 0));
    }
    const albumTitles = new Map(albums.map((album) => [album.id, album.title]));
    return photos
      .filter((photo) => {
        if (favOnly && !photo.is_favorite) return false;
        if (filterAlbumId && photo.album_id !== filterAlbumId) return false;
        if (!q) return true;
        const meta = photo.metadata || {};
        const albumTitle = albumTitles.get(photo.album_id) || '';
        return textOf(
          titleOf(photo),
          placeOf(photo),
          dateOf(photo?.created_at),
          albumTitle,
          meta.place,
          meta.location?.address,
          meta.location_name,
          ...(Array.isArray(meta.tags) ? meta.tags : []),
        ).includes(q);
      })
      .sort((a, b) => new Date(b?.created_at || 0) - new Date(a?.created_at || 0));
  }, [hasFilters, remotePhotos, photos, albums, q, favOnly, filterAlbumId]);

  const personResults = useMemo(() => {
    if (!q) return [];
    return people
      .filter((person) => textOf(person.name, person.note, person.relationship).includes(q))
      .sort((a, b) => (a.name || '').localeCompare(b.name || ''));
  }, [people, q]);

  const [personCounts, setPersonCounts] = useState({});
  const personKey = useMemo(() => personResults.map((person) => person.id).join('|'), [personResults]);
  useEffect(() => {
    if (personResults.length === 0) {
      setPersonCounts({});
      return undefined;
    }
    let cancelled = false;
    Promise.all(personResults.map(async (person) => {
      try {
        const list = await fetchPersonPhotos(person.id);
        return [person.id, Array.isArray(list) ? list.length : 0];
      } catch {
        return [person.id, 0];
      }
    })).then((entries) => {
      if (!cancelled) setPersonCounts(Object.fromEntries(entries));
    });
    return () => { cancelled = true; };
  }, [personKey]);

  const counts = {
    all: albumResults.length + photoResults.length + personResults.length,
    albums: albumResults.length,
    photos: photoResults.length,
    people: personResults.length,
  };

  const clear = () => {
    if (isControlled) onClear?.();
    else setInternalQuery('');
    setFavOnly(false);
    setFilterPersonId('');
    setFilterAlbumId('');
    setTab('all');
  };

  const tabs = [
    { id: 'all', label: 'All', count: counts.all },
    { id: 'albums', label: 'Albums', count: counts.albums },
    { id: 'photos', label: 'Photos', count: counts.photos },
    { id: 'people', label: 'People', count: counts.people },
  ];

  const photoItems = photoResults.map((photo) => ({
    ...photo,
    src: srcOf(photo),
    title: titleOf(photo),
    place: placeOf(photo),
    date: dateOf(photo?.created_at),
    ratio: ratioOf(photo),
  }));

  const showMessage = tab === 'all'
    ? 'Nothing matches that search yet.'
    : `No ${tab === 'albums' ? 'albums' : tab === 'people' ? 'people' : 'photos'} match that search.`;

  return (
    <div className="view">
      <div className="page-head">
        <div>
          <h1>Search</h1>
          <p className="sub">Find a person, a place, or a moment from your library.</p>
        </div>
        <div className="page-head__actions">
          <button type="button" className="btn btn--ghost" onClick={clear} disabled={!hasFilters}>
            <Icon name="close" size={16} /> Clear
          </button>
        </div>
      </div>

      <div className="chips" style={{ marginBottom: 16, flexWrap: 'wrap' }} role="group" aria-label="Search filters">
        <button
          type="button"
          className="chip chip--soft"
          aria-pressed={favOnly}
          onClick={() => setFavOnly((v) => !v)}
        >
          <Icon name={favOnly ? 'heartFill' : 'heart'} size={14} /> Favorites only
        </button>
        {people.length > 0 ? (
          <select
            className="input"
            style={{ padding: '6px 12px', fontSize: 13, width: 'auto' }}
            value={filterPersonId}
            onChange={(e) => setFilterPersonId(e.target.value)}
            aria-label="Filter by person"
          >
            <option value="">Any person</option>
            {people.map((p) => (
              <option key={p.id} value={p.id}>{p.name}</option>
            ))}
          </select>
        ) : null}
        {albums.length > 0 ? (
          <select
            className="input"
            style={{ padding: '6px 12px', fontSize: 13, width: 'auto' }}
            value={filterAlbumId}
            onChange={(e) => setFilterAlbumId(e.target.value)}
            aria-label="Filter by album"
          >
            <option value="">Any album</option>
            {albums.map((a) => (
              <option key={a.id} value={a.id}>{a.title}</option>
            ))}
          </select>
        ) : null}
      </div>

      {error ? (
        <div className="alert alert--error" role="alert">
          {error}
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => lib.refresh?.()}>Try again</button>
        </div>
      ) : null}

      <div className="search-bar" role="search">
        <Icon name="search" size={18} />
        {isControlled ? (
          <span className="search-bar__value">{rawQuery || 'Search your library'}</span>
        ) : (
          <input
            className="input search-bar__input"
            type="search"
            value={internalQuery}
            onChange={(event) => setInternalQuery(event.target.value)}
            placeholder="Search photos, people, places"
            aria-label="Search your library"
          />
        )}
        {rawQuery ? (
          <button type="button" className="round-btn" onClick={clear} aria-label="Clear search">
            <Icon name="close" size={18} />
          </button>
        ) : null}
      </div>

      {loading ? (
        <div className="masonry" aria-hidden="true">
          {Array.from({ length: 6 }).map((_, index) => (
            <div key={index} className="moment">
              <div className="skeleton" style={{ width: '100%', aspectRatio: '1 / 1', borderRadius: 0 }} />
            </div>
          ))}
          <span className="sr-only">Loading results…</span>
        </div>
      ) : !hasFilters ? (
        <EmptyState
          icon="search"
          title="Search your library"
          description="Try a name, a place, or a moment. Results appear as you type."
          action={<span className="muted small">{albums.length} albums · {photos.length} photos · {people.length} people</span>}
        />
      ) : counts.all === 0 ? (
        <EmptyState
          icon="search"
          title="No results"
          description={showMessage}
          action={<button type="button" className="btn btn--ghost btn--sm" onClick={clear}>Clear search</button>}
        />
      ) : (
        <>
          <div className="result-head">
            <h2>Search results</h2>
            <span className="count">{counts.all} {counts.all === 1 ? 'result' : 'results'}</span>
          </div>

          <div className="chips" role="group" aria-label="Filter results" style={{ marginBottom: 22 }}>
            {tabs.map((item) => (
              <button
                key={item.id}
                type="button"
                className={`chip ${tab === item.id ? '' : 'chip--soft'}`}
                aria-pressed={tab === item.id}
                onClick={() => setTab(item.id)}
              >
                {item.label} {item.count}
              </button>
            ))}
          </div>

          {tab === 'all' ? (
            <div className="stack">
              {albumResults.length > 0 ? (
                <section>
                  <div className="section-head" style={{ marginBottom: 16 }}>
                    <div>
                      <p className="kicker">Albums</p>
                      <h2 style={{ fontSize: 24, marginTop: 4 }}>Collections</h2>
                    </div>
                  </div>
                  <div className="album-grid">
                    {albumResults.map((album) => (
                      <AlbumCard
                        key={album.id}
                        album={album}
                        count={lib.photosForAlbum?.(album.id)?.length ?? album.count ?? 0}
                        cover={lib.coverForAlbum?.(album.id) || album.cover}
                        onOpen={onOpenAlbum}
                      />
                    ))}
                  </div>
                </section>
              ) : null}

              {photoResults.length > 0 ? (
                <section>
                  <div className="section-head" style={{ marginBottom: 16 }}>
                    <div>
                      <p className="kicker">Photos</p>
                      <h2 style={{ fontSize: 24, marginTop: 4 }}>Moments</h2>
                    </div>
                  </div>
                  <div className="masonry">
                    {photoItems.map((photo, index) => (
                      <MomentCard
                        key={photo.id}
                        photo={photo}
                        index={index}
                        onOpen={(item, itemIndex) => onOpenPhoto?.(item, photoItems, itemIndex)}
                      />
                    ))}
                  </div>
                </section>
              ) : null}

              {personResults.length > 0 ? (
                <section>
                  <div className="section-head" style={{ marginBottom: 16 }}>
                    <div>
                      <p className="kicker">People</p>
                      <h2 style={{ fontSize: 24, marginTop: 4 }}>Names</h2>
                    </div>
                  </div>
                  <div className="people-grid">
                    {personResults.map((person) => (
                      <PersonCard
                        key={person.id}
                        person={person}
                        count={personCounts[person.id] || 0}
                        avatar={lib.avatarForPerson?.(person.id)}
                        onOpen={onOpenPerson}
                      />
                    ))}
                  </div>
                </section>
              ) : null}
            </div>
          ) : tab === 'albums' ? (
            <div className="album-grid">
              {albumResults.map((album) => (
                <AlbumCard
                  key={album.id}
                  album={album}
                  count={lib.photosForAlbum?.(album.id)?.length ?? album.count ?? 0}
                  cover={lib.coverForAlbum?.(album.id) || album.cover}
                  onOpen={onOpenAlbum}
                />
              ))}
            </div>
          ) : tab === 'photos' ? (
            <div className="masonry">
              {photoItems.map((photo, index) => (
                <MomentCard
                  key={photo.id}
                  photo={photo}
                  index={index}
                  onOpen={(item, itemIndex) => onOpenPhoto?.(item, photoItems, itemIndex)}
                />
              ))}
            </div>
          ) : (
            <div className="people-grid">
              {personResults.map((person) => (
                <PersonCard
                  key={person.id}
                  person={person}
                  count={personCounts[person.id] || 0}
                  avatar={lib.avatarForPerson?.(person.id)}
                  onOpen={onOpenPerson}
                />
              ))}
            </div>
          )}
        </>
      )}
    </div>
  );
}