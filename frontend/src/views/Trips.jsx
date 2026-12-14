import { useCallback, useEffect, useState } from 'react';
import { createTrip, deleteTrip, fetchTrips, photoUrl, previewTrip, syncTrip } from '../lib/api';
import { useLibrary } from '../state/library';
import { Icon } from '../components/ui/Icon';
import { EmptyState } from '../components/ui/EmptyState';
import { useToast } from '../components/ui/Toast';

/**
 * Trips — define trips by date range to auto-create an album and gather matching photos/videos.
 */
export default function Trips({ onOpenAlbum }) {
  const lib = useLibrary();
  const { showToast } = useToast();

  const [trips, setTrips] = useState([]);
  const [loading, setLoading] = useState(true);
  const [title, setTitle] = useState('');
  const [startDate, setStartDate] = useState('');
  const [endDate, setEndDate] = useState('');
  const [preview, setPreview] = useState(null);
  const [busy, setBusy] = useState(false);
  const [syncingId, setSyncingId] = useState('');

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const list = await fetchTrips();
      setTrips(Array.isArray(list) ? list : []);
    } catch {
      setTrips([]);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const handlePreview = async () => {
    if (!startDate || busy) return;
    setBusy(true);
    try {
      const res = await previewTrip({
        title: title.trim(),
        start_date: startDate,
        end_date: endDate || startDate,
      });
      setPreview(res);
    } catch (err) {
      showToast(err?.message || 'Could not preview trip', 'error');
    } finally {
      setBusy(false);
    }
  };

  const handleCreate = async (e) => {
    e.preventDefault();
    if (!startDate || busy) return;
    setBusy(true);
    try {
      const res = await createTrip({
        title: title.trim(),
        start_date: startDate,
        end_date: endDate || startDate,
        move_files: true,
      });
      showToast(`Created trip album "${res?.album?.title}" with ${res?.photos_migrated ?? 0} migrated item(s)`);
      setTitle('');
      setStartDate('');
      setEndDate('');
      setPreview(null);
      await load();
      await lib.refresh?.();
    } catch (err) {
      showToast(err?.message || 'Could not create trip', 'error');
    } finally {
      setBusy(false);
    }
  };

  const handleSync = async (tripId) => {
    if (syncingId) return;
    setSyncingId(tripId);
    try {
      const res = await syncTrip(tripId);
      showToast(
        res.photos_migrated > 0
          ? `Added ${res.photos_migrated} new photo(s) to "${res.trip?.title}"`
          : `"${res.trip?.title}" is up to date`,
      );
      await load();
      await lib.refresh?.();
    } catch (err) {
      showToast(err?.message || 'Trip sync failed', 'error');
    } finally {
      setSyncingId('');
    }
  };

  const handleDelete = async (trip) => {
    try {
      await deleteTrip(trip.id, false);
      showToast(`Removed trip "${trip.title}" (album & photos kept)`);
      await load();
    } catch (err) {
      showToast(err?.message || 'Could not delete trip', 'error');
    }
  };

  return (
    <div className="view">
      <div className="page-head">
        <div>
          <h1>Trips</h1>
          <p className="sub">
            Set start and end dates for a trip — an album is automatically created and populated with matching photos &amp; videos.
          </p>
        </div>
      </div>

      <form className="settings-card" onSubmit={handleCreate} style={{ marginBottom: 24 }}>
        <div className="settings-section">
          <p className="kicker">Create Trip Album</p>
          <p className="small muted" style={{ marginTop: 4 }}>
            Pick a date window to gather every photo and video from those days into a dedicated album.
          </p>
        </div>

        <div className="field" style={{ marginBottom: 14 }}>
          <label className="label" htmlFor="trip-title-input">Trip name (optional)</label>
          <input
            id="trip-title-input"
            className="input"
            type="text"
            placeholder="e.g. Goa Family Trip"
            value={title}
            onChange={(e) => {
              setTitle(e.target.value);
              setPreview(null);
            }}
          />
        </div>

        <div className="settings-grid-inline" style={{ marginBottom: 16 }}>
          <div className="field">
            <label className="label" htmlFor="trip-start-date">Start date</label>
            <input
              id="trip-start-date"
              className="input"
              type="date"
              required
              value={startDate}
              onChange={(e) => {
                setStartDate(e.target.value);
                if (!endDate || endDate < e.target.value) setEndDate(e.target.value);
                setPreview(null);
              }}
            />
          </div>
          <div className="field">
            <label className="label" htmlFor="trip-end-date">End date</label>
            <input
              id="trip-end-date"
              className="input"
              type="date"
              min={startDate || undefined}
              value={endDate}
              onChange={(e) => {
                setEndDate(e.target.value);
                setPreview(null);
              }}
            />
          </div>
        </div>

        {preview ? (
          <div className="alert alert--success" style={{ marginBottom: 14 }}>
            <strong>{preview.title}</strong> ({preview.start_date} → {preview.end_date}):{' '}
            <strong>{preview.matching_count}</strong> matching item(s) found in your library.
          </div>
        ) : null}

        <div className="settings-actions">
          <button
            type="button"
            id="trip-preview-btn"
            className="btn btn--ghost"
            disabled={!startDate || busy}
            onClick={handlePreview}
          >
            <Icon name="search" size={16} /> Preview photos
          </button>
          <button
            type="submit"
            id="trip-create-btn"
            className="btn btn--red"
            disabled={!startDate || busy}
          >
            <Icon name="calendar" size={16} />
            {busy ? 'Creating…' : 'Create trip album'}
          </button>
        </div>
      </form>

      {loading ? (
        <div className="album-grid">
          <div className="album-card"><div className="album-cover skeleton" style={{ aspectRatio: '4 / 3' }} /></div>
        </div>
      ) : trips.length === 0 ? (
        <EmptyState
          icon="calendar"
          title="No trips yet"
          description="Enter a trip start and end date above to automatically build an album for that trip."
        />
      ) : (
        <div className="album-grid album-page-grid">
          {trips.map((trip) => {
            const cover = trip.cover_photo_id ? photoUrl(trip.cover_photo_id, 'thumb') : null;
            return (
              <article key={trip.id} className="album-card" style={{ display: 'flex', flexDirection: 'column' }}>
                <button
                  type="button"
                  style={{ background: 'none', border: 0, padding: 0, textAlign: 'left', cursor: 'pointer' }}
                  onClick={() => trip.album_id && onOpenAlbum?.({ id: trip.album_id, title: trip.title })}
                >
                  <div className="album-cover" style={{ aspectRatio: '4 / 3' }}>
                    {cover ? <img src={cover} alt={trip.title} loading="lazy" /> : (
                      <div className="album-highlight__empty" style={{ height: '100%', display: 'grid', placeItems: 'center' }}>
                        <Icon name="calendar" size={28} />
                      </div>
                    )}
                  </div>
                  <div className="album-body">
                    <h3>{trip.title}</h3>
                    <p className="muted small">
                      {trip.start_date} → {trip.end_date} · {trip.photo_count} {trip.photo_count === 1 ? 'item' : 'items'}
                    </p>
                  </div>
                </button>
                <div style={{ display: 'flex', gap: 8, padding: '0 16px 14px', flexWrap: 'wrap' }}>
                  {trip.album_id ? (
                    <button
                      type="button"
                      className="btn btn--dark btn--sm"
                      onClick={() => onOpenAlbum?.({ id: trip.album_id, title: trip.title })}
                    >
                      Open album
                    </button>
                  ) : null}
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    disabled={syncingId === trip.id}
                    onClick={() => handleSync(trip.id)}
                  >
                    {syncingId === trip.id ? 'Syncing…' : 'Sync'}
                  </button>
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    style={{ color: 'var(--red)', marginLeft: 'auto' }}
                    onClick={() => handleDelete(trip)}
                  >
                    Remove
                  </button>
                </div>
              </article>
            );
          })}
        </div>
      )}
    </div>
  );
}
