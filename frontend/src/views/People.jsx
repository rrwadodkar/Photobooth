import { useCallback, useEffect, useMemo, useState } from 'react';
import { useLibrary } from '../state/library';
import {
  assignFaceCluster,
  authPhotoUrl,
  backfillPhotos,
  faceCropUrl,
  fetchFaceClusters,
  fetchPersonPhotos,
  matchUnidentifiedFaces,
} from '../lib/api';
import PersonCard from '../components/PersonCard';
import NewPersonModal from '../components/NewPersonModal';
import Lightbox from '../components/Lightbox';
import { EmptyState } from '../components/ui/EmptyState';
import { Icon } from '../components/ui/Icon';
import { useToast } from '../components/ui/Toast';

const INITIAL_CLUSTER_LIMIT = 24;

/**
 * People — directory, counts from /people/:id/photos, and unknown-face cluster naming.
 */
export default function People({ onOpenPerson, onCreatePerson }) {
  const lib = useLibrary();
  const { showToast } = useToast();
  const people = lib.people ?? [];
  const loading = Boolean(lib.loading);
  const error = lib.error || '';
  const [counts, setCounts] = useState({});
  const [clusters, setClusters] = useState([]);
  const [clusterNames, setClusterNames] = useState({});
  const [assigningCluster, setAssigningCluster] = useState('');
  const [matchingAll, setMatchingAll] = useState(false);
  const [scanningFaces, setScanningFaces] = useState(false);
  const [onlyMulti, setOnlyMulti] = useState(false);
  const [visibleCount, setVisibleCount] = useState(INITIAL_CLUSTER_LIMIT);
  const [peopleSearch, setPeopleSearch] = useState('');
  const [previewLightbox, setPreviewLightbox] = useState(null);
  const [addOpen, setAddOpen] = useState(false);
  const peopleKey = useMemo(() => people.map((person) => person.id).join('|'), [people]);
  const photosKey = useMemo(() => (lib.photos ?? []).map((photo) => photo.id).join('|'), [lib.photos]);

  const loadCounts = useCallback(async () => {
    if (people.length === 0) {
      setCounts({});
      return;
    }
    const entries = await Promise.all(people.map(async (person) => {
      try {
        const list = await fetchPersonPhotos(person.id);
        return [person.id, Array.isArray(list) ? list.length : 0];
      } catch {
        return [person.id, 0];
      }
    }));
    setCounts(Object.fromEntries(entries));
  }, [people]);

  useEffect(() => {
    loadCounts();
  }, [peopleKey, loadCounts]);

  const loadClusters = useCallback(async () => {
    try {
      const list = await fetchFaceClusters();
      setClusters(Array.isArray(list) ? list : []);
    } catch {
      setClusters([]);
    }
  }, []);

  useEffect(() => {
    loadClusters();
  }, [photosKey, loadClusters]);

  const totalUnknown = useMemo(
    () => clusters.reduce((sum, c) => sum + (c.count || 0), 0),
    [clusters],
  );

  const multiCount = useMemo(
    () => clusters.filter((c) => (c.count || 0) > 1).length,
    [clusters],
  );

  const filteredClusters = useMemo(
    () => (onlyMulti ? clusters.filter((c) => (c.count || 0) > 1) : clusters),
    [clusters, onlyMulti],
  );

  const visibleClusters = useMemo(
    () => filteredClusters.slice(0, visibleCount),
    [filteredClusters, visibleCount],
  );

  const previewCluster = clusters[0];
  const previewFace = previewCluster?.sample_face;
  const previewSrc = previewFace ? faceCropUrl(previewFace.id) : '';

  const sorted = useMemo(() => [...people].sort((a, b) => {
    const diff = (counts[b.id] || 0) - (counts[a.id] || 0);
    return diff !== 0 ? diff : (a.name || '').localeCompare(b.name || '');
  }), [people, counts]);

  const filteredPeople = useMemo(() => {
    const q = peopleSearch.trim().toLowerCase();
    if (!q) return sorted;
    return sorted.filter((p) => (p.name || '').toLowerCase().includes(q));
  }, [sorted, peopleSearch]);

  const handleCreated = (person) => {
    lib.refreshPeople?.();
    lib.refresh?.();
    onCreatePerson?.(person);
  };

  const assignClusterToName = async (cluster, rawNameInput) => {
    const rawName = (rawNameInput || '').trim();
    if (!rawName || assigningCluster) return;
    setAssigningCluster(cluster.id);
    try {
      let target = people.find((p) => p.name.toLowerCase() === rawName.toLowerCase());
      if (!target) {
        target = await lib.createPerson(rawName);
      }
      const faceIds = (cluster.faces || []).map((f) => f.id);
      const res = await assignFaceCluster(target.id, faceIds);
      const assigned = res?.assigned ?? faceIds.length;
      const autoMatched = res?.auto_matched ?? 0;
      const suffix = autoMatched > 0 ? ` (+${autoMatched} similar faces auto-tagged)` : '';
      showToast(`Tagged ${assigned} ${assigned === 1 ? 'face' : 'faces'} as ${target.name}${suffix}`);
      setClusterNames((prev) => ({ ...prev, [cluster.id]: '' }));
      await Promise.all([loadClusters(), lib.refreshPeople?.(), loadCounts()]);
    } catch (err) {
      showToast(err?.message || 'Could not assign cluster', 'error');
    } finally {
      setAssigningCluster('');
    }
  };

  const handleAssignCluster = (cluster) => assignClusterToName(cluster, clusterNames[cluster.id]);

  const handleAutoMatch = async () => {
    if (matchingAll) return;
    setMatchingAll(true);
    try {
      const res = await matchUnidentifiedFaces();
      const matched = res?.matched ?? 0;
      if (matched > 0) {
        showToast(`Auto-tagged ${matched} matching ${matched === 1 ? 'face' : 'faces'}`);
        await Promise.all([loadClusters(), lib.refreshPeople?.(), loadCounts()]);
      } else {
        showToast('No new matching faces found yet — tag more faces to improve recognition');
      }
    } catch (err) {
      showToast(err?.message || 'Could not auto-match faces', 'error');
    } finally {
      setMatchingAll(false);
    }
  };

  const handleScanLibraryFaces = async () => {
    if (scanningFaces) return;
    setScanningFaces(true);
    try {
      await backfillPhotos(true);
      showToast('Face scan started across your library — refresh in a moment to see face groups');
    } catch (err) {
      showToast(err?.message || 'Could not start library face scan', 'error');
    } finally {
      setScanningFaces(false);
    }
  };

  const openClusterPreview = (cluster, startPhotoId) => {
    const byId = new Map((lib.photos || []).map((p) => [p.id, p]));
    const seen = new Set();
    const photos = [];
    for (const f of cluster.faces || []) {
      if (!f?.photo_id || seen.has(f.photo_id)) continue;
      seen.add(f.photo_id);
      const full = byId.get(f.photo_id);
      photos.push(full ? { ...full, url: authPhotoUrl(full) } : { id: f.photo_id, url: authPhotoUrl({ id: f.photo_id }) });
    }
    if (photos.length === 0) return;
    const idx = startPhotoId ? Math.max(0, photos.findIndex((p) => p.id === startPhotoId)) : 0;
    setPreviewLightbox({ photos, index: idx });
  };

  return (
    <div className="view">
      <div className="page-head">
        <div>
          <h1>People</h1>
          <p className="sub">
            All detected faces are grouped here by similarity. Tag any face once and matching faces auto-tag across your library.
          </p>
        </div>
        <div className="page-head__actions">
          <button type="button" className="btn btn--ghost" onClick={handleScanLibraryFaces} disabled={scanningFaces}>
            <Icon name="sparkle" size={16} />
            {scanningFaces ? 'Starting scan…' : 'Detect faces'}
          </button>
          {people.length > 0 && clusters.length > 0 ? (
            <button type="button" className="btn btn--ghost" onClick={handleAutoMatch} disabled={matchingAll}>
              <Icon name="sparkle" size={16} />
              {matchingAll ? 'Matching…' : 'Auto-tag matches'}
            </button>
          ) : null}
          <button type="button" className="btn btn--red" onClick={() => setAddOpen(true)}>
            <Icon name="plus" size={18} /> Add people
          </button>
        </div>
      </div>

      {error ? (
        <div className="alert alert--error" role="alert">
          {error}
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => lib.refresh?.()}>Try again</button>
        </div>
      ) : null}

      <section className="people-top" aria-labelledby="needs-name-title" style={clusters.length > 0 ? { gridTemplateColumns: '1fr' } : undefined}>
        <div>
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 16 }}>
            <div>
              <p className="kicker">Needs a name</p>
              <h2 id="needs-name-title">
                {totalUnknown > 0
                  ? `${totalUnknown} ${totalUnknown === 1 ? 'face' : 'faces'} across ${clusters.length} ${clusters.length === 1 ? 'group' : 'groups'}.`
                  : 'Every detected face has a name.'}
              </h2>
              <p>
                {totalUnknown > 0
                  ? 'Similar faces are grouped together. Name a group once to tag every photo in it and auto-tag matching faces.'
                  : 'New unidentified faces will appear here as you add and scan photos.'}
              </p>
            </div>
            <div className="people-top__action">
              <div className={`face-preview${previewSrc ? '' : ' face-preview--empty'}`}>
                {previewSrc ? <img src={previewSrc} alt="Sample unidentified face" /> : null}
              </div>
              <button type="button" className="btn btn--red" onClick={() => setAddOpen(true)}>
                Add a person <Icon name="arrow" size={17} />
              </button>
            </div>
          </div>

          {clusters.length > 0 ? (
            <>
              <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 10, marginTop: 18 }}>
                <button
                  type="button"
                  className={`chip${!onlyMulti ? ' is-active' : ''}`}
                  onClick={() => setOnlyMulti(false)}
                >
                  All face groups ({clusters.length})
                </button>
                {multiCount > 0 && multiCount < clusters.length ? (
                  <button
                    type="button"
                    className={`chip${onlyMulti ? ' is-active' : ''}`}
                    onClick={() => setOnlyMulti(true)}
                  >
                    Repeated faces ({multiCount})
                  </button>
                ) : null}
              </div>

              <datalist id="people-name-options">
                {people.map((p) => (
                  <option key={p.id} value={p.name} />
                ))}
              </datalist>

              <div className="cluster-grid">
                {visibleClusters.map((cl) => {
                  const sample = cl.sample_face || cl.faces?.[0];
                  const extraFaces = (cl.faces || []).filter((f) => f.id !== sample?.id).slice(0, 3);
                  const photoCount = new Set((cl.faces || []).map((f) => f.photo_id)).size || cl.count;
                  return (
                    <div key={cl.id} className="cluster-card cluster-pill">
                      <div className="cluster-card__head">
                        {sample ? (
                          <img
                            className="cluster-card__avatar"
                            src={faceCropUrl(sample.id)}
                            alt={`Unidentified face group (${cl.count})`}
                            loading="lazy"
                            onClick={() => openClusterPreview(cl, sample.photo_id)}
                            title="Preview photos in this group"
                          />
                        ) : null}
                        <div className="cluster-card__meta">
                          <div className="cluster-card__count">
                            <strong>{cl.count}</strong> {cl.count === 1 ? 'face' : 'faces'} · {photoCount} {photoCount === 1 ? 'photo' : 'photos'}
                          </div>
                          <div className="cluster-card__hint">Click face to preview</div>
                          {extraFaces.length > 0 ? (
                            <div className="cluster-card__thumbs" style={{ marginTop: 6 }}>
                              {extraFaces.map((f) => (
                                <img
                                  key={f.id}
                                  className="cluster-card__mini"
                                  src={faceCropUrl(f.id)}
                                  alt=""
                                  loading="lazy"
                                  onClick={() => openClusterPreview(cl, f.photo_id)}
                                />
                              ))}
                            </div>
                          ) : null}
                        </div>
                      </div>

                      {people.length > 0 ? (
                        <div className="cluster-card__quick">
                          {people.slice(0, 4).map((p) => (
                            <button
                              key={p.id}
                              type="button"
                              className="cluster-quick-chip"
                              disabled={assigningCluster === cl.id}
                              onClick={() => assignClusterToName(cl, p.name)}
                              title={`Tag this group as ${p.name}`}
                            >
                              {p.name}
                            </button>
                          ))}
                        </div>
                      ) : null}

                      <div className="cluster-card__form">
                        <input
                          className="input"
                          style={{ padding: '7px 10px', fontSize: 13 }}
                          type="text"
                          list="people-name-options"
                          placeholder="Name this person…"
                          value={clusterNames[cl.id] || ''}
                          onChange={(e) => setClusterNames((prev) => ({ ...prev, [cl.id]: e.target.value }))}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter') {
                              e.preventDefault();
                              handleAssignCluster(cl);
                            }
                          }}
                        />
                        <button
                          type="button"
                          className="btn btn--red btn--sm"
                          disabled={!clusterNames[cl.id]?.trim() || assigningCluster === cl.id}
                          onClick={() => handleAssignCluster(cl)}
                        >
                          {assigningCluster === cl.id ? 'Saving…' : 'Assign'}
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>

              {visibleClusters.length < filteredClusters.length ? (
                <div style={{ display: 'flex', gap: 10, marginTop: 16 }}>
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    style={{ color: '#fff', borderColor: 'rgba(255,255,255,0.28)' }}
                    onClick={() => setVisibleCount((c) => c + 36)}
                  >
                    Show more ({filteredClusters.length - visibleClusters.length} remaining)
                  </button>
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    style={{ color: '#fff', borderColor: 'rgba(255,255,255,0.28)' }}
                    onClick={() => setVisibleCount(filteredClusters.length)}
                  >
                    Show all ({filteredClusters.length})
                  </button>
                </div>
              ) : null}
            </>
          ) : null}
        </div>
      </section>

      <div className="section-head" style={{ marginBottom: 20, marginTop: 34 }}>
        <div>
          <p className="kicker">Your people</p>
          <h2 style={{ fontSize: 26, marginTop: 6 }}>Names, with their moments</h2>
        </div>
        <div className="section-head__side">
          {people.length > 0 ? (
            <div className="people-search">
              <Icon name="search" size={15} />
              <label className="sr-only" htmlFor="people-directory-search">Search people by name</label>
              <input
                id="people-directory-search"
                type="search"
                value={peopleSearch}
                onChange={(e) => setPeopleSearch(e.target.value)}
                placeholder="Search people by name…"
                autoComplete="off"
              />
            </div>
          ) : null}
          <span className="chip chip--soft" aria-live="polite">
            {filteredPeople.length === people.length
              ? `${people.length} ${people.length === 1 ? 'person' : 'people'}`
              : `${filteredPeople.length} of ${people.length}`}
          </span>
        </div>
      </div>

      {loading && people.length === 0 ? (
        <div className="people-grid" aria-hidden="true">
          {Array.from({ length: 4 }).map((_, index) => (
            <div key={index} className="person-card">
              <div className="skeleton" style={{ width: 84, height: 84, borderRadius: '50%', margin: '0 auto 14px' }} />
              <div className="skeleton" style={{ height: 15, width: '60%', margin: '0 auto 8px' }} />
              <div className="skeleton" style={{ height: 12, width: '40%', margin: '0 auto' }} />
            </div>
          ))}
          <span className="sr-only">Loading people…</span>
        </div>
      ) : people.length === 0 ? (
        <EmptyState
          icon="people"
          title="No people yet"
          description="Add a person, name a detected face group above, or upload photos to start recognizing faces."
          action={<button type="button" className="btn btn--dark btn--sm" onClick={() => setAddOpen(true)}>Add a person</button>}
        />
      ) : filteredPeople.length === 0 ? (
        <EmptyState
          icon="people"
          title={`No one named “${peopleSearch.trim()}”`}
          description="Try another name or clear your search filter."
          action={<button type="button" className="btn btn--ghost btn--sm" onClick={() => setPeopleSearch('')}>Show all people</button>}
        />
      ) : (
        <div className="people-grid">
          {filteredPeople.map((person) => (
            <PersonCard
              key={person.id}
              person={person}
              count={counts[person.id] || 0}
              avatar={lib.avatarForPerson?.(person.id)}
              note="In your library"
              onOpen={onOpenPerson}
            />
          ))}
        </div>
      )}

      <NewPersonModal
        open={addOpen}
        onClose={() => setAddOpen(false)}
        onCreated={handleCreated}
      />

      {previewLightbox ? (
        <Lightbox
          photos={previewLightbox.photos}
          index={previewLightbox.index}
          people={people}
          onClose={() => setPreviewLightbox(null)}
          onNavigate={(idx) => setPreviewLightbox((prev) => (prev ? { ...prev, index: idx } : prev))}
          onChanged={() => {
            loadClusters();
            lib.refreshPeople?.();
            loadCounts();
          }}
        />
      ) : null}
    </div>
  );
}
