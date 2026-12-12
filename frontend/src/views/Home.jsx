import { useEffect, useMemo, useRef, useState } from 'react';
import { useLibrary } from '../state/library';
import {
  authPhotoUrl,
  backfillMetadata,
  deletePhoto,
  emptyTrash,
  fetchLibrarySettings,
  fetchPhotoTags,
  fetchScanStatus,
  fetchTrash,
  photoUrl,
  restorePhoto,
  scanLibrary,
  updateLibrarySettings,
} from '../lib/api';
import AlbumCard from '../components/AlbumCard';
import MomentCard from '../components/MomentCard';
import { EmptyState } from '../components/ui/EmptyState';
import { Icon } from '../components/ui/Icon';
import { Avatar } from '../components/ui/Avatar';
import { Modal } from '../components/ui/Modal';
import { useToast } from '../components/ui/Toast';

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
  || photo?.name
  || photo?.metadata?.title
  || photo?.metadata?.caption
  || `Moment from ${dateOf(photo?.created_at) || 'your library'}`;

const placeOf = (photo) => {
  const meta = photo?.metadata || {};
  return photo?.place
    || meta.place
    || meta.location?.address
    || meta.location_name
    || '';
};

const ratioOf = (photo) => {
  const meta = photo?.metadata || {};
  if (typeof photo?.ratio === 'number' && photo.ratio > 0) return photo.ratio;
  if (typeof meta.aspect_ratio === 'number' && meta.aspect_ratio > 0) return meta.aspect_ratio;
  if (typeof meta.width === 'number' && typeof meta.height === 'number' && meta.height > 0) {
    return meta.width / meta.height;
  }
  return 1;
};

const idsFor = (photo) => {
  const meta = photo?.metadata || {};
  const raw = photo?.people
    || photo?.person_ids
    || (Array.isArray(meta.people) ? meta.people : []);
  return (Array.isArray(raw) ? raw : [])
    .map((entry) => (entry && typeof entry === 'object' ? entry.id : entry))
    .filter(Boolean);
};

const newestFirst = (a, b) => new Date(b?.created_at || 0) - new Date(a?.created_at || 0);

const greeting = () => {
  const hour = new Date().getHours();
  if (hour < 12) return 'Good morning';
  if (hour < 18) return 'Good afternoon';
  return 'Good evening';
};

const todayLabel = () => new Date().toLocaleDateString(undefined, {
  weekday: 'long', month: 'long', day: 'numeric', year: 'numeric',
});

const recent30 = (photos) => {
  const cutoff = Date.now() - 30 * 24 * 60 * 60 * 1000;
  return photos.filter((photo) => new Date(photo?.created_at || 0).getTime() >= cutoff).length;
};

/**
 * Home — editorial landing view.
 * Props: onOpenAlbum, onOpenPerson, onOpenPhoto, onUpload, onCreateAlbum
 */
export default function Home({
  onOpenAlbum,
  onOpenPerson,
  onOpenPhoto,
  onUpload,
    onCreateAlbum,
    onImportFolder,
  }) {
  const lib = useLibrary();
  const { showToast } = useToast();
  const albums = lib.albums ?? [];
  const photos = lib.photos ?? [];
  const people = lib.people ?? [];
  const loading = Boolean(lib.loading);
  const error = lib.error || '';

  const [momentFilter, setMomentFilter] = useState('all'); // 'all' | 'favorites' | 'people'
  const [scanning, setScanning] = useState(false);
  const [scanStatus, setScanStatus] = useState(null);
  const [scanError, setScanError] = useState('');
  const [retryingAi, setRetryingAi] = useState(false);
  const [trashOpen, setTrashOpen] = useState(false);
  const [trashItems, setTrashItems] = useState([]);
  const [trashLoading, setTrashLoading] = useState(false);
  const [enriched, setEnriched] = useState({});
  const [enriching, setEnriching] = useState(false);
  const [libSettings, setLibSettings] = useState(null);
  const [folderModalOpen, setFolderModalOpen] = useState(false);
  const [folderDraft, setFolderDraft] = useState('');
  const [folderSaving, setFolderSaving] = useState(false);
  const [folderError, setFolderError] = useState('');
  const worthRef = useRef(null);
  const scanTimerRef = useRef(null);

  const sortedAlbums = useMemo(() => [...albums].sort((a, b) => new Date(b?.created_at || 0) - new Date(a?.created_at || 0)), [albums]);
  const recentAlbums = useMemo(() => sortedAlbums.slice(0, 3), [sortedAlbums]);
  const latest = useMemo(() => [...photos].sort(newestFirst).slice(0, 12), [photos]);
  const latestSignature = useMemo(() => latest.map((photo) => photo.id).join('|'), [latest]);
  const hero = useMemo(() => [...photos].sort(newestFirst).slice(0, 3), [photos]);
  const reviewPhotos = useMemo(() => [...photos].sort(newestFirst).slice(0, 3), [photos]);
  const recentCount = useMemo(() => recent30(photos), [photos]);
  const failedAiCount = useMemo(
    () => photos.filter((p) => p?.status === 'failed' || p?.status === 'pending').length,
    [photos],
  );

  useEffect(() => {
    if (momentFilter !== 'people') return undefined;
    let cancelled = false;
    setEnriching(true);
    const batch = latest.slice(0, 12);
    Promise.all(batch.map(async (photo) => {
      const known = idsFor(photo);
      if (known.length > 0) return [photo.id, known];
      const tags = await fetchPhotoTags(photo.id).catch(() => []);
      return [photo.id, (Array.isArray(tags) ? tags : [])
        .map((tag) => tag?.person?.id || tag?.person_id)
        .filter(Boolean)];
    })).then((entries) => {
      if (cancelled) return;
      setEnriched(Object.fromEntries(entries));
      setEnriching(false);
    }).catch(() => {
      if (!cancelled) setEnriching(false);
    });
    return () => {
      cancelled = true;
      setEnriching(false);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [momentFilter, latestSignature]);

  const visibleLatest = useMemo(() => {
    if (momentFilter === 'favorites') {
      return [...photos].filter((p) => p.is_favorite).sort(newestFirst).slice(0, 24);
    }
    if (momentFilter === 'people') {
      return latest.filter((photo) => idsFor(photo).length > 0 || (enriched[photo.id] || []).length > 0);
    }
    return latest;
  }, [momentFilter, photos, latest, enriched]);

  const openAlbum = (album) => {
    if (album) onOpenAlbum?.(album);
    else onUpload?.();
  };

  const openPerson = (person) => {
    if (person) onOpenPerson?.(person);
  };

  const clearScanTimer = () => {
    if (scanTimerRef.current) {
      window.clearTimeout(scanTimerRef.current);
      scanTimerRef.current = null;
    }
  };

  const pollScan = (showIdleResult) => {
    clearScanTimer();
    const tick = async () => {
      try {
        const st = await fetchScanStatus();
        if (st?.active) {
          setScanStatus(st);
          setScanning(true);
          scanTimerRef.current = window.setTimeout(tick, 400);
          return;
        }
        setScanning(false);
        if (st && (showIdleResult || st.status === 'failed')) {
          setScanStatus(st);
        } else if (!showIdleResult) {
          setScanStatus(null);
        }
        if (st?.indexed > 0) {
          lib.refresh?.().catch(() => {});
        }
      } catch {
        setScanning(false);
      }
    };
    tick();
  };

  useEffect(() => {
    // Pick up any background startup/periodic scan already running on mount.
    pollScan(false);
    fetchLibrarySettings()
      .then((cfg) => {
        setLibSettings(cfg);
        setFolderDraft(cfg?.folder || '');
      })
      .catch(() => {});
    return () => clearScanTimer();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const openFolderModal = async () => {
    setFolderError('');
    setFolderModalOpen(true);
    try {
      const cfg = await fetchLibrarySettings();
      setLibSettings(cfg);
      setFolderDraft(cfg?.folder || '');
    } catch {
      // keep existing state
    }
  };

  const saveUserFolder = async (andScan = false) => {
    if (folderSaving) return;
    setFolderSaving(true);
    setFolderError('');
    try {
      const saved = await updateLibrarySettings(folderDraft);
      setLibSettings((prev) => ({ ...(prev || {}), ...saved }));
      setFolderDraft(saved.folder ?? folderDraft);
      showToast('Your library folder has been updated');
      setFolderModalOpen(false);
      if (andScan) {
        await handleScan();
      }
    } catch (err) {
      setFolderError(err?.message || 'Could not update library folder.');
    } finally {
      setFolderSaving(false);
    }
  };

  const handleScan = async () => {
    clearScanTimer();
    setScanning(true);
    setScanError('');
    setScanStatus({
      status: 'starting',
      active: true,
      total: 0,
      seen: 0,
      indexed: 0,
      skipped: 0,
      failed: 0,
    });
    try {
      const res = await scanLibrary();
      showToast(
        res?.already_running
          ? 'Library scan already running — showing live progress.'
          : 'Scan started. Indexing photos and running face/AI tagging…',
      );
      if (res && (res.total || res.seen)) {
        setScanStatus((prev) => ({
          ...(prev || {}),
          active: true,
          status: 'running',
          total: res.total ?? 0,
          seen: res.seen ?? 0,
          indexed: res.indexed ?? 0,
          skipped: res.skipped ?? 0,
          failed: res.failed ?? 0,
        }));
      }
      scanTimerRef.current = window.setTimeout(() => pollScan(true), 200);
    } catch (err) {
      setScanError(err?.message || 'Scan failed.');
      setScanStatus(null);
      setScanning(false);
    }
  };

  const handleRetryMetadata = async () => {
    if (retryingAi) return;
    setRetryingAi(true);
    try {
      const res = await backfillMetadata(true);
      if (res?.status === 'started') {
        showToast('AI tagging started in the background — photos will update as they finish');
      } else {
        showToast(`Updated metadata for ${res?.photos_processed ?? 0} photos`);
      }
      await lib.refresh?.();
    } catch (err) {
      showToast(err?.message || 'Metadata retry failed', 'error');
    } finally {
      setRetryingAi(false);
    }
  };

  const openTrash = async () => {
    setTrashOpen(true);
    setTrashLoading(true);
    try {
      const list = await fetchTrash();
      setTrashItems(Array.isArray(list) ? list : []);
    } catch {
      setTrashItems([]);
    } finally {
      setTrashLoading(false);
    }
  };

  const handleRestore = async (photoId) => {
    await restorePhoto(photoId);
    setTrashItems((prev) => prev.filter((p) => p.id !== photoId));
    showToast('Photo restored to your library');
    lib.refresh?.().catch(() => {});
  };

  const handlePermanentDelete = async (photoId) => {
    await deletePhoto(photoId, true);
    setTrashItems((prev) => prev.filter((p) => p.id !== photoId));
    showToast('Photo permanently deleted');
  };

  const handleEmptyTrash = async () => {
    const res = await emptyTrash();
    setTrashItems([]);
    showToast(`Deleted ${res?.deleted ?? 0} trashed photos`);
  };

  return (
    <div className="view">
      <div className="home-head">
        <div>
          <p className="eyebrow">{todayLabel()}</p>
          <h1>{greeting()}, friend</h1>
        </div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 18, flexWrap: 'wrap' }}>
          <button type="button" className="text-link" onClick={onUpload}>
                      Upload photos <Icon name="upload" size={16} />
                    </button>
                    <button type="button" className="text-link" onClick={onImportFolder}>
                      <Icon name="folder" size={16} /> Import folder
                    </button>
                    <button type="button" className="text-link" onClick={openFolderModal}>
                      <Icon name="folder" size={16} /> Set folder
                    </button>
                    <button type="button" className="text-link" onClick={handleScan} disabled={scanning}>
                      {scanning ? 'Scanning…' : 'Scan mounted folder'} <Icon name="sparkle" size={16} />
                    </button>
                    {failedAiCount > 0 ? (
                      <button type="button" className="text-link" onClick={handleRetryMetadata} disabled={retryingAi}>
                        {retryingAi ? 'Retrying AI…' : `Retry AI tags (${failedAiCount})`} <Icon name="loader" size={15} className={retryingAi ? 'icon--spin' : ''} />
                      </button>
                    ) : null}
                    <button type="button" className="text-link" onClick={openTrash}>
                      <Icon name="trash" size={15} /> Trash
                    </button>
        </div>
      </div>

      {scanError ? <div className="alert alert--error" role="alert" style={{ marginTop: 12 }}>{scanError}</div> : null}
      {scanStatus ? (() => {
        const total = scanStatus.total || 0;
        const seen = scanStatus.seen || 0;
        const indexed = scanStatus.indexed || 0;
        const skipped = scanStatus.skipped || 0;
        const failed = scanStatus.failed || 0;
        const pct = scanStatus.active
          ? (total > 0 ? Math.min(100, Math.round((seen / total) * 100)) : 12)
          : 100;
        const isFailed = scanStatus.status === 'failed';
        return (
          <div
            className={`alert ${isFailed ? 'alert--error' : 'alert--success'}`}
            role="status"
            aria-label="Library scan progress"
            style={{ marginTop: 12, display: 'block' }}
          >
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12 }}>
              <strong style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                {scanStatus.active ? <Icon name="loader" size={15} className="icon--spin" /> : null}
                {scanStatus.active
                  ? `Scanning mounted folder${total > 0 ? `… ${pct}%` : '…'}`
                  : isFailed
                    ? `Scan failed${scanStatus.last_error ? `: ${scanStatus.last_error}` : ''}`
                    : 'Folder scan complete'}
              </strong>
              {!scanStatus.active ? (
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  onClick={() => setScanStatus(null)}
                  aria-label="Dismiss scan summary"
                >
                  Dismiss
                </button>
              ) : null}
            </div>
            <div className="progress" style={{ marginTop: 10 }}>
              <div className="progress__bar">
                <div
                  className="progress__fill"
                  role="progressbar"
                  aria-valuenow={pct}
                  aria-valuemin={0}
                  aria-valuemax={100}
                  style={{ width: `${pct}%` }}
                />
              </div>
              <div className="progress__label" style={{ flexWrap: 'wrap', gap: 8 }}>
                <span>
                  {total > 0 ? `${seen} / ${total} files checked` : `${seen} files checked`}
                  {' · '}
                  {indexed} newly indexed
                  {' · '}
                  {skipped} already indexed
                  {failed > 0 ? ` · ${failed} failed` : ''}
                </span>
                {scanStatus.active && scanStatus.current_folder ? (
                  <span style={{ maxWidth: 420, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    {scanStatus.current_folder}
                  </span>
                ) : null}
              </div>
            </div>
          </div>
        );
      })() : null}
      <p className="small muted" style={{ marginTop: 8 }}>
        Active folder:{' '}
        <code>{libSettings?.resolved_path || libSettings?.folder || libSettings?.library_root || '/library'}</code>
        {' · '}Scans directly into your own library and auto-tags new photos.
      </p>

      <section className="hero" aria-labelledby="hero-title">
        <div className="hero__copy">
          <span className="pill"><span className="spark" aria-hidden="true">✦</span> AI-curated from your library</span>
          <h1 id="hero-title">
            <span className="line">Every memory,</span>
            <span className="line">in its <em>right</em> light.</span>
          </h1>
          <p className="hero__lede">
            {photos.length > 0
              ? `A calmer way through ${photos.length.toLocaleString()} ${photos.length === 1 ? 'photo' : 'photos'}. Find the people, places, and tiny moments you’ve been looking for — without scrolling past them.`
              : 'Your library is waiting. Add a few photos and we’ll start finding the moments worth keeping.'}
          </p>
          <div className="hero__actions">
            <button type="button" className="btn btn--dark" onClick={() => openAlbum(sortedAlbums[0])}>
              Browse memories <Icon name="arrow" size={17} />
            </button>
            <button
              type="button"
              className="btn btn--ghost"
              onClick={() => openPerson(people[0])}
              disabled={people.length === 0}
            >
              Meet your people
            </button>
          </div>
          <div className="hero__stats">
            <div className="stat"><strong>{photos.length.toLocaleString()}</strong><span>photos</span></div>
            <div className="stat"><strong>{people.length.toLocaleString()}</strong><span>people</span></div>
            <div className="stat"><strong>{albums.length.toLocaleString()}</strong><span>albums</span></div>
          </div>
        </div>

        <div className="hero__visual">
          <div className="hero__glow" aria-hidden="true" />
          {hero.length > 0 ? (
            <>
              {hero[0] ? <img className="hero__main" src={srcOf(hero[0])} alt={titleOf(hero[0])} /> : null}
              {hero[1] ? <img className="hero__a" src={srcOf(hero[1])} alt={titleOf(hero[1])} /> : null}
              {hero[2] ? <img className="hero__b" src={srcOf(hero[2])} alt={titleOf(hero[2])} /> : null}
            </>
          ) : (
            <div className="hero__placeholder" role="img" aria-label="No photos yet">
              <Icon name="image" size={30} />
              <span>Your first photo will live here</span>
            </div>
          )}
          <div className="float-chip float-chip--top"><Icon name="sparkle" size={14} /> Best of your library</div>
          <div className="float-chip float-chip--info">
            <div className="float-chip__avatars">
              {people.slice(0, 3).map((person) => (
                <Avatar
                  key={person.id}
                  src={lib.avatarForPerson?.(person.id)}
                  name={person.name}
                  size={26}
                />
              ))}
            </div>
            <div>
              <div className="float-chip__title">AI found {people.length} {people.length === 1 ? 'person' : 'people'}</div>
              <div className="float-chip__sub">in your library</div>
            </div>
          </div>
        </div>
      </section>

      <section className="section" aria-labelledby="recent-title">
        <div className="section-head">
          <div>
            <p className="kicker">01 — Recently kept</p>
            <h2 id="recent-title">Albums you’ve been in</h2>
          </div>
          <div className="section-head__side">
            <button type="button" className="btn btn--ghost btn--sm" onClick={onCreateAlbum}>
              <Icon name="plus" size={16} /> New album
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
        ) : recentAlbums.length === 0 ? (
          <EmptyState
            icon="albums"
            title="No albums yet"
            description="Create an album to start keeping trips, birthdays, and Sundays in between."
            action={<button type="button" className="btn btn--dark btn--sm" onClick={onCreateAlbum}>New album</button>}
          />
        ) : (
          <div className="album-grid">
            {recentAlbums.map((album) => (
              <AlbumCard
                key={album.id}
                album={album}
                count={lib.photosForAlbum?.(album.id)?.length ?? album.count ?? 0}
                cover={lib.coverForAlbum?.(album.id) || album.cover}
                onOpen={openAlbum}
              />
            ))}
          </div>
        )}
      </section>

      <section className="section" aria-labelledby="worth-title" ref={worthRef}>
        <div className="section-head">
          <div>
            <p className="kicker">02 — Moments</p>
            <h2 id="worth-title">Worth keeping</h2>
          </div>
          <div className="section-head__side">
            <div className="chips" role="group" aria-label="Filter moments">
              <button
                type="button"
                className="chip chip--soft"
                aria-pressed={momentFilter === 'all'}
                onClick={() => setMomentFilter('all')}
              >
                All
              </button>
              <button
                type="button"
                className="chip chip--soft"
                aria-pressed={momentFilter === 'favorites'}
                onClick={() => setMomentFilter('favorites')}
              >
                Favorites
              </button>
              <button
                type="button"
                className="chip chip--soft"
                aria-pressed={momentFilter === 'people'}
                onClick={() => setMomentFilter('people')}
              >
                People
              </button>
            </div>
          </div>
        </div>

        {error ? null : null}
        {loading ? (
          <div className="masonry" aria-hidden="true">
            {Array.from({ length: 6 }).map((_, index) => (
              <div key={index} className="moment">
                <div className="skeleton" style={{ width: '100%', aspectRatio: '1 / 1', borderRadius: 0 }} />
              </div>
            ))}
            <span className="sr-only">Loading moments…</span>
          </div>
        ) : photos.length === 0 ? (
          <EmptyState
            icon="image"
            title="No moments yet"
            description="Upload a few photos and we’ll gather the ones worth keeping."
            action={
              <>
                <button type="button" className="btn btn--dark btn--sm" onClick={onImportFolder}>
                  Import folder
                </button>
                <button type="button" className="btn btn--ghost btn--sm" onClick={onUpload}>
                  Upload photos
                </button>
              </>
            }
          />
        ) : (
          <>
            {momentFilter === 'people' && enriching ? <p className="muted small" style={{ marginBottom: 14 }}>Checking people…</p> : null}
            {visibleLatest.length === 0 ? (
              <EmptyState
                icon={momentFilter === 'favorites' ? 'heart' : 'users'}
                title={momentFilter === 'favorites' ? 'No favorite photos yet' : 'No people-tagged moments yet'}
                description={momentFilter === 'favorites'
                  ? 'Tap Favorite in the photo viewer to keep your best shots here.'
                  : 'Try the All filter, or keep tagging faces as you go.'}
                action={<button type="button" className="btn btn--ghost btn--sm" onClick={() => setMomentFilter('all')}>Show all</button>}
              />
            ) : (
              <div className="masonry">
                {visibleLatest.map((photo, index) => (
                  <MomentCard
                    key={photo.id}
                    photo={{
                      ...photo,
                      src: srcOf(photo),
                      title: titleOf(photo),
                      place: placeOf(photo),
                      date: dateOf(photo?.created_at),
                      ratio: ratioOf(photo),
                    }}
                    index={index}
                    onOpen={(item, itemIndex) => {
                      onOpenPhoto?.(item, visibleLatest, itemIndex);
                    }}
                  />
                ))}
              </div>
            )}
          </>
        )}
      </section>

      <section className="review" aria-labelledby="review-title">
        <div className="review__copy">
          <p className="review__eyebrow">A month in review</p>
          <h2 id="review-title">
            {recentCount > 0
              ? `${recentCount} ${recentCount === 1 ? 'photo' : 'photos'} from the last 30 days.`
              : 'Your next chapter is still being developed.'}
          </h2>
          <p>
            {recentCount > 0
              ? 'A little selection from recent days — the kind of moments that are easier to miss when you’re busy.'
              : 'When you add photos, this is where the month will come together.'}
          </p>
          <button
            type="button"
            className="btn btn--light"
            onClick={() => worthRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' })}
          >
            See the moments <Icon name="arrow" size={17} />
          </button>
        </div>
        {reviewPhotos.length > 0 ? (
          <div className="review__stripe">
            {reviewPhotos.map((photo) => (
              <img key={photo.id} src={srcOf(photo)} alt={titleOf(photo)} loading="lazy" />
            ))}
          </div>
        ) : null}
      </section>
      <Modal open={trashOpen} onClose={() => setTrashOpen(false)} title="Trash">
        <div className="modal__body">
          {trashLoading ? (
            <p className="muted small">Loading trash…</p>
          ) : trashItems.length === 0 ? (
            <p className="muted small">Your trash is empty.</p>
          ) : (
            <>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12 }}>
                <span className="small muted">{trashItems.length} in trash (auto-purged after 30 days)</span>
                <button
                  type="button"
                  className="btn btn--red btn--sm"
                  onClick={handleEmptyTrash}
                >
                  Empty trash
                </button>
              </div>
              <div style={{ display: 'grid', gap: 12, maxHeight: '55vh', overflowY: 'auto' }}>
                {trashItems.map((item) => (
                  <div key={item.id} style={{ display: 'flex', alignItems: 'center', gap: 12, justifyContent: 'space-between' }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
                      <img
                        src={photoUrl(item.id, 'thumb')}
                        alt=""
                        style={{ width: 52, height: 52, objectFit: 'cover', borderRadius: 8 }}
                      />
                      <span className="small muted">{dateOf(item.deleted_at || item.created_at)}</span>
                    </div>
                    <div style={{ display: 'flex', gap: 8 }}>
                      <button type="button" className="btn btn--ghost btn--sm" onClick={() => handleRestore(item.id)}>
                        Restore
                      </button>
                      <button
                        type="button"
                        className="btn btn--ghost btn--sm"
                        style={{ color: 'var(--red)' }}
                        onClick={() => handlePermanentDelete(item.id)}
                      >
                        Delete forever
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            </>
          )}
        </div>
      </Modal>

      <Modal open={folderModalOpen} onClose={() => !folderSaving && setFolderModalOpen(false)} title="Choose your photo folder">
        <div className="modal__body" style={{ display: 'grid', gap: 14 }}>
          <p className="small muted">
            Pick one of your mounted folders or enter a subfolder path. Clicking Scan will index only that folder into your account.
          </p>
          {libSettings?.folders?.length > 0 ? (
            <div className="chips" style={{ flexWrap: 'wrap' }} role="group" aria-label="Selectable folders">
              {libSettings.folders.map((opt) => {
                const selected = folderDraft === opt.relative_path || folderDraft === opt.path;
                return (
                  <button
                    key={opt.path}
                    type="button"
                    className="chip chip--soft"
                    aria-pressed={selected}
                    onClick={() => setFolderDraft(opt.relative_path)}
                  >
                    {selected ? <Icon name="check" size={14} /> : <Icon name="folder" size={14} />}
                    {opt.name} ({opt.image_count})
                  </button>
                );
              })}
            </div>
          ) : null}
          <div className="field">
            <label className="label" htmlFor="home-library-folder">Folder path</label>
            <input
              id="home-library-folder"
              className="input"
              type="text"
              value={folderDraft}
              onChange={(e) => setFolderDraft(e.target.value)}
              placeholder={libSettings?.library_root ? `Subfolder (e.g. Album P) inside ${libSettings.library_root}` : '/path/to/photos'}
            />
          </div>
          {folderError ? <div className="alert alert--error" role="alert">{folderError}</div> : null}
          <div className="modal__foot">
            <button type="button" className="btn btn--ghost" onClick={() => setFolderModalOpen(false)} disabled={folderSaving}>
              Cancel
            </button>
            <button type="button" className="btn btn--ghost" onClick={() => saveUserFolder(false)} disabled={folderSaving}>
              Save folder
            </button>
            <button type="button" className="btn btn--red" onClick={() => saveUserFolder(true)} disabled={folderSaving}>
              {folderSaving ? 'Saving…' : 'Save & scan'}
            </button>
          </div>
        </div>
      </Modal>
    </div>
  );
}