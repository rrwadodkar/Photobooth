import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { LibraryProvider, useLibrary } from './state/library';
import Auth from './views/Auth';
import Home from './views/Home';
import Albums from './views/Albums';
import AlbumDetail from './views/AlbumDetail';
import Trips from './views/Trips';
import People from './views/People';
import PersonDetail from './views/PersonDetail';
import Families from './views/Families';
import FamilyGroups from './views/FamilyGroups';
import Timeline from './views/Timeline';
import Places from './views/Places';
import Search from './views/Search';
import Tags from './views/Tags';
import Memories from './views/Memories';
import Settings from './views/Settings';
import ShareView from './views/ShareView';
import UploadModal from './components/UploadModal';
import NewAlbumModal from './components/NewAlbumModal';
import NewPersonModal from './components/NewPersonModal';
import Lightbox from './components/Lightbox';
import { Avatar, Button, Icon } from './components/ui';
import { ToastProvider, useToast } from './components/ui/Toast';
import { authPhotoUrl } from './lib/api';

const TOKEN_KEY = 'photobooth_token';

function readToken() {
  try {
    return localStorage.getItem(TOKEN_KEY);
  } catch {
    return null;
  }
}

function readUser() {
  try {
    return localStorage.getItem('photobooth_user') || '';
  } catch {
    return '';
  }
}

function normalizePhoto(photo) {
  if (!photo) return photo;
  const meta = photo.metadata || {};
  return {
    ...photo,
    url: authPhotoUrl(photo),
    date: photo.date || photo.created_at,
    place: photo.place || meta.place || meta.location?.address || meta.location_name || '',
    title: photo.title || meta.title || 'Photo',
  };
}

function normalizeAlbum(album, photos) {
  if (!album) return album;
  const albumPhotos = photos.filter((photo) => photo.album_id === album.id);
  return {
    ...album,
    count: album.count ?? albumPhotos.length,
    cover: album.cover || albumPhotos[0]?.url || '',
  };
}

function LogoMark({ size = 36 }) {
  return (
    <span className="brand__mark" style={{ width: size, height: size }}>
      <svg viewBox="0 0 32 32" fill="none" aria-hidden="true">
        <circle cx="16" cy="16" r="10.8" stroke="currentColor" strokeWidth="1.8" />
        <path
          d="M16 4.6v10.1M26.2 16H16.1M6.9 16h10.2M16 27.4V26.1M7.1 6.9l7.2 7.2M24.9 25.1l-7.2-7.2M24.9 6.9l-7.2 7.2M7.1 25.1l7.2-7.2"
          stroke="currentColor"
          strokeWidth="1.15"
          opacity=".85"
        />
        <circle cx="16" cy="16" r="2.7" fill="#ff385c" />
      </svg>
    </span>
  );
}

function LoadingScreen() {
  return (
    <div className="loading-screen">
      <div className="loading-card">
        <LogoMark size={44} />
        <p className="loading-eyebrow">Photobooth</p>
        <p className="loading-title">Opening your library…</p>
        <div className="loading-lines" aria-hidden="true">
          <span className="skeleton" style={{ width: '82%' }} />
          <span className="skeleton" style={{ width: '64%' }} />
          <span className="skeleton" style={{ width: '74%' }} />
        </div>
        <span className="sr-only">Loading your photos, albums and people.</span>
      </div>
    </div>
  );
}

function ErrorScreen({ error, onRetry, onLogout }) {
  const message = error?.message || 'We could not load your library.';
  const isOffline = /fetch|network|load library/i.test(message);
  return (
    <div className="error-screen">
      <div className="error-card">
        <span className="error-icon" aria-hidden="true">
          <Icon name="image" size={26} />
        </span>
        <p className="eyebrow">Library unavailable</p>
        <h1>{isOffline ? 'We can’t reach the library yet.' : 'Something went wrong.'}</h1>
        <p>{isOffline ? 'Check that the API and database are running, then try again. Your session is still saved.' : message}</p>
        <div className="error-actions">
          <Button variant="red" onClick={onRetry}>
            <Icon name="plus" size={16} /> Try again
          </Button>
          <Button variant="ghost" onClick={onLogout}>
            Sign out
          </Button>
        </div>
      </div>
    </div>
  );
}

function Gate({ onAuthSuccess, onExpired, onLogout, notice }) {
  const lib = useLibrary();
  const [hasLoaded, setHasLoaded] = useState(false);

  useEffect(() => {
    if (!lib.loading && !lib.error) {
      setHasLoaded(true);
    }
  }, [lib.loading, lib.error]);

  if (lib.error?.status === 401) {
    return <Auth onSuccess={onAuthSuccess} notice={notice} />;
  }
  if (!hasLoaded && lib.loading && lib.albums.length === 0 && lib.photos.length === 0) {
    return <LoadingScreen />;
  }
  if (!hasLoaded && lib.error) {
    return <ErrorScreen error={lib.error} onRetry={() => lib.refresh()} onLogout={onLogout} />;
  }
  return <Shell onExpired={onExpired} onLogout={onLogout} />;
}

function Shell({ onExpired, onLogout }) {
  const lib = useLibrary();
  const { showToast } = useToast();
  const [view, setView] = useState('home');
  const [albumId, setAlbumId] = useState(null);
  const [personId, setPersonId] = useState(null);
  const [familyId, setFamilyId] = useState(null);
  const [familyGroupId, setFamilyGroupId] = useState(null);
  const [query, setQuery] = useState('');
  const [viewer, setViewer] = useState(null);
  const [uploadOpen, setUploadOpen] = useState(false);
  const [uploadAlbumId, setUploadAlbumId] = useState(null);
  const [folderRequest, setFolderRequest] = useState(0);
  const [albumOpen, setAlbumOpen] = useState(false);
  const [personOpen, setPersonOpen] = useState(false);
  const searchRef = useRef(null);

  const displayUser = readUser() || 'Photographer';

  const photos = useMemo(() => lib.photos.map(normalizePhoto), [lib.photos]);
  const albums = useMemo(() => lib.albums.map((album) => normalizeAlbum(album, photos)), [lib.albums, photos]);

  const navigate = useCallback((next) => {
    setView(next);
    if (next !== 'album') setAlbumId(null);
    if (next !== 'person') setPersonId(null);
    if (next !== 'family') setFamilyId(null);
    if (next !== 'family-group') setFamilyGroupId(null);
    if (next !== 'search') setQuery('');
    window.scrollTo({ top: 0, behavior: 'auto' });
  }, []);

  const openAlbum = useCallback((albumOrId) => {
    const id = typeof albumOrId === 'string' ? albumOrId : albumOrId?.id;
    if (!id) return;
    setAlbumId(id);
    setView('album');
    window.scrollTo({ top: 0, behavior: 'auto' });
  }, []);

  const openPerson = useCallback((personOrId) => {
    const id = typeof personOrId === 'string' ? personOrId : personOrId?.id;
    if (!id) return;
    setPersonId(id);
    setView('person');
    window.scrollTo({ top: 0, behavior: 'auto' });
  }, []);

  const openFamily = useCallback((familyOrId) => {
    const id = typeof familyOrId === 'string' ? familyOrId : familyOrId?.id;
    if (!id) return;
    setFamilyId(id);
    setView('family');
    window.scrollTo({ top: 0, behavior: 'auto' });
  }, []);

  const openFamilyGroup = useCallback((groupOrId) => {
    const id = typeof groupOrId === 'string' ? groupOrId : groupOrId?.id;
    if (!id) return;
    setFamilyGroupId(id);
    setView('family-group');
    window.scrollTo({ top: 0, behavior: 'auto' });
  }, []);

  const openPhoto = useCallback(
    (photo, listOrIndex, maybeIndex) => {
      let list = Array.isArray(listOrIndex) ? listOrIndex : null;
      let index = Number.isInteger(listOrIndex)
        ? listOrIndex
        : Number.isInteger(maybeIndex)
          ? maybeIndex
          : 0;
      if (!list || list.length === 0) list = photos;
      const found = list.findIndex((entry) => (photo?.id ? entry.id === photo.id : entry === photo));
      if (found >= 0) index = found;
      else if (!Number.isInteger(index) || index < 0 || index >= list.length) index = 0;
      setViewer({ photos: list, index });
    },
    [photos],
  );

  const closeViewer = useCallback(() => setViewer(null), []);

  const navigateViewer = useCallback((index) => {
    setViewer((current) => (current ? { ...current, index } : current));
  }, []);

  const resolvedViewerPhotos = useMemo(() => {
    if (!viewer?.photos) return [];
    const byId = new Map(photos.map((entry) => [entry.id, entry]));
    return viewer.photos.map((entry) => (entry?.id && byId.get(entry.id)) || entry);
  }, [viewer, photos]);

  const handleViewerChanged = useCallback(() => {
    lib.refresh().catch(() => {});
  }, [lib]);

  const openUpload = useCallback(async () => {
    let albumId = lib.albums[0]?.id || null;
    if (!albumId) {
      try {
        const created = await lib.createAlbum('Unfiled', 'Photos added without an album');
        albumId = created?.id || null;
      } catch {
        // The upload modal can still run if creation fails for another reason.
      }
    }
    setUploadAlbumId(albumId);
    setFolderRequest(0);
    setUploadOpen(true);
  }, [lib]);

  const openImportFolder = useCallback(() => {
    setUploadAlbumId(null);
    setFolderRequest((current) => current + 1);
    setUploadOpen(true);
  }, []);

  const handleUploaded = useCallback(async () => {
    setUploadOpen(false);
    showToast('Photos added to your library');
    await lib.refresh().catch(() => {});
  }, [lib, showToast]);

  const handleAlbumCreated = useCallback(
    (album) => {
      setAlbumOpen(false);
      showToast(`Album “${album?.title || 'New album'}” created`);
      lib.refresh?.().catch(() => {});
      navigate('albums');
    },
    [lib, navigate, showToast],
  );

  const handlePersonCreated = useCallback(
    (person) => {
      setPersonOpen(false);
      showToast(`${person?.name || 'Person'} added to your people`);
      lib.refreshPeople?.().catch(() => {});
      navigate('people');
    },
    [lib, navigate, showToast],
  );

  const handleSearchChange = useCallback(
    (value) => {
      setQuery(value);
      if (value.trim() && view !== 'search') setView('search');
      if (!value.trim() && view === 'search') setView('home');
    },
    [view],
  );

  const handleLogout = useCallback(() => {
    try {
      localStorage.removeItem(TOKEN_KEY);
    } catch {
      /* storage may be unavailable */
    }
    onLogout();
  }, [onLogout]);

  useEffect(() => {
    const onKeyDown = (event) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault();
        searchRef.current?.focus();
      }
      if (event.key === 'Escape' && viewer) setViewer(null);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [viewer]);

  const tagCount = useMemo(() => {
    const set = new Set();
    for (const p of photos) {
      const list = Array.isArray(p?.metadata?.tags) ? p.metadata.tags : [];
      for (const t of list) {
        const clean = String(t || '').trim().toLowerCase();
        if (clean) set.add(clean);
      }
    }
    return set.size;
  }, [photos]);

  const navItems = [
    { id: 'home', label: 'Home', icon: 'home' },
    { id: 'albums', label: 'Albums', icon: 'albums', count: albums.length },
    { id: 'trips', label: 'Trips', icon: 'calendar' },
    { id: 'people', label: 'People', icon: 'people', count: lib.people.length },
    { id: 'families', label: 'Families', icon: 'users', count: (lib.families || []).length },
    { id: 'family-groups', label: 'Family groups', icon: 'users', count: (lib.familyGroups || []).length },
    { id: 'tags', label: 'Tags', icon: 'tag', count: tagCount },
    { id: 'memories', label: 'Memories', icon: 'video' },
    { id: 'timeline', label: 'Timeline', icon: 'timeline' },
    { id: 'places', label: 'Places', icon: 'map' },
    { id: 'settings', label: 'Settings', icon: 'settings' },
  ];

  return (
    <div className="app">
      <aside className="sidebar">
        <button type="button" className="brand" onClick={() => navigate('home')} aria-label="Photobooth home">
          <LogoMark />
          <span className="brand__text">
            <span className="brand__name">Photobooth</span>
            <span className="brand__tag">Your memory library</span>
          </span>
        </button>

        <p className="side-label">Library</p>
        <nav className="nav" aria-label="Library">
          {navItems.map((item) => (
            <button
              key={item.id}
              type="button"
              className="nav__item"
              aria-current={
              view === item.id ||
              (item.id === 'families' && view === 'family') ||
              (item.id === 'family-groups' && view === 'family-group') ||
              (item.id === 'people' && view === 'person') ||
              (item.id === 'albums' && view === 'album')
                ? 'page'
                : undefined
            }
              onClick={() => navigate(item.id)}
            >
              <Icon name={item.icon} size={19} />
              <span>{item.label}</span>
              {item.count ? <span className="nav__count">{item.count}</span> : null}
            </button>
          ))}
        </nav>

        <div className="side-spacer" />

        <div className="storage">
          <div className="storage__top">
            <span className="storage__title">Library</span>
            <span className="storage__size">{photos.length} photos</span>
          </div>
          <div className="storage__track">
            <div
              className="storage__fill"
              style={{ width: `${Math.max(8, Math.min(100, (photos.length / 400) * 100))}%` }}
            />
          </div>
          <div className="storage__note">
            {albums.length} albums · {lib.people.length} people
          </div>
        </div>

        <div className="account">
          <Avatar name={displayUser} size={36} className="account__avatar" />
          <div style={{ minWidth: 0 }}>
            <div className="account__name">{displayUser}</div>
            <div className="account__sub">Personal library</div>
          </div>
          <button
            type="button"
            className="account__more"
            onClick={handleLogout}
            aria-label="Sign out"
            title="Sign out"
          >
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" aria-hidden="true">
              <path
                d="M15 4h4v16h-4M10 17l-5-5 5-5M5 12h11"
                stroke="currentColor"
                strokeWidth="1.7"
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            </svg>
          </button>
        </div>
      </aside>

      <div className="main">
        <header className="topbar">
          <label className="search">
            <Icon name="search" size={18} />
            <span className="sr-only">Search your library</span>
            <input
              ref={searchRef}
              type="search"
              placeholder="Search photos, people, places"
              value={query}
              onChange={(event) => handleSearchChange(event.target.value)}
              autoComplete="off"
            />
            <kbd>Ctrl K</kbd>
          </label>
          <div className="topbar__right">
            <Button variant="red" onClick={openUpload}>
              <Icon name="upload" size={18} />
              <span className="btn__label">Upload</span>
            </Button>
            <Avatar name={displayUser} size={38} />
          </div>
        </header>

        {view === 'home' && (
          <Home
            photos={photos}
            albums={albums}
            people={lib.people}
            onOpenAlbum={openAlbum}
            onOpenPerson={openPerson}
            onOpenPhoto={openPhoto}
            onUpload={openUpload}
            onImportFolder={openImportFolder}
            onCreateAlbum={() => setAlbumOpen(true)}
          />
        )}
        {view === 'albums' && (
          <Albums
            albums={albums}
            onOpenAlbum={openAlbum}
            onCreateAlbum={() => setAlbumOpen(true)}
            onUpload={openUpload}
          />
        )}
        {view === 'trips' && (
          <Trips onOpenAlbum={openAlbum} />
        )}
        {view === 'album' && (
          <AlbumDetail
            albumId={albumId}
            albums={albums}
            onBack={() => navigate('albums')}
            onUpload={openUpload}
            onUploaded={handleUploaded}
          />
        )}
        {view === 'people' && (
          <People
            people={lib.people}
            onOpenPerson={openPerson}
            onCreatePerson={handlePersonCreated}
          />
        )}
        {view === 'person' && (
          <PersonDetail
            personId={personId}
            people={lib.people}
            onBack={() => navigate('people')}
          />
        )}
        {(view === 'families' || view === 'family') && (
          <Families
            familyId={view === 'family' ? familyId : null}
            onOpenFamily={openFamily}
            onBack={() => navigate('families')}
            onOpenPerson={openPerson}
            onOpenPhoto={openPhoto}
          />
        )}
        {(view === 'family-groups' || view === 'family-group') && (
          <FamilyGroups
            groupId={view === 'family-group' ? familyGroupId : null}
            onOpenGroup={openFamilyGroup}
            onBack={() => navigate('family-groups')}
            onOpenFamily={openFamily}
            onOpenPhoto={openPhoto}
          />
        )}
        {view === 'timeline' && <Timeline albums={albums} onOpenAlbum={openAlbum} onOpenPhoto={openPhoto} />}
        {view === 'places' && <Places photos={photos} onOpenPhoto={openPhoto} />}
        {view === 'tags' && <Tags photos={photos} onOpenPhoto={openPhoto} onOpenMemories={() => navigate('memories')} />}
        {view === 'memories' && <Memories />}
        {view === 'settings' && <Settings />}
        {view === 'search' && (
          <Search
            query={query}
            albums={albums}
            photos={photos}
            people={lib.people}
            onOpenAlbum={openAlbum}
            onOpenPerson={openPerson}
            onOpenPhoto={openPhoto}
            onClear={() => setQuery('')}
          />
        )}
      </div>

      <UploadModal
        open={uploadOpen}
        onClose={() => setUploadOpen(false)}
        albums={albums}
        albumId={uploadAlbumId}
        folderRequest={folderRequest}
        onUploaded={handleUploaded}
      />
      <NewAlbumModal open={albumOpen} onClose={() => setAlbumOpen(false)} onCreated={handleAlbumCreated} />
      <NewPersonModal open={personOpen} onClose={() => setPersonOpen(false)} onCreated={handlePersonCreated} />

      {viewer ? (
        <Lightbox
          photos={resolvedViewerPhotos}
          index={viewer.index}
          people={lib.people}
          onClose={closeViewer}
          onNavigate={navigateViewer}
          onChanged={handleViewerChanged}
          onOpenAlbum={openAlbum}
        />
      ) : null}
    </div>
  );
}

export default function App() {
  const shareToken = useMemo(() => {
    try {
      return new URLSearchParams(window.location.search).get('share') || '';
    } catch {
      return '';
    }
  }, []);

  const [authed, setAuthed] = useState(() => Boolean(readToken()));
  const [libraryKey, setLibraryKey] = useState(0);
  const [notice, setNotice] = useState('');

  const handleAuthSuccess = useCallback(() => {
    setNotice('');
    setLibraryKey((key) => key + 1);
    setAuthed(true);
  }, []);

  const handleExpired = useCallback(() => {
    setNotice('Your session expired. Please sign in again.');
    setAuthed(false);
  }, []);

  const handleLogout = useCallback(() => {
    try {
      localStorage.removeItem('photobooth_token');
      localStorage.removeItem('photobooth_media_token');
      localStorage.removeItem('photobooth_user');
    } catch {
      /* ignore */
    }
    setNotice('');
    setAuthed(false);
  }, []);

  if (shareToken) {
    return <ShareView token={shareToken} />;
  }

  if (!authed) {
    return (
      <ToastProvider>
        <Auth onSuccess={handleAuthSuccess} notice={notice} />
      </ToastProvider>
    );
  }

  return (
    <ToastProvider>
      <LibraryProvider key={libraryKey}>
        <Gate
          onAuthSuccess={handleAuthSuccess}
          onExpired={handleExpired}
          onLogout={handleLogout}
          notice={notice}
        />
      </LibraryProvider>
    </ToastProvider>
  );
}