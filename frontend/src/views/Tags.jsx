import { useEffect, useMemo, useState } from 'react';
import { DEFAULT_TAG_PHOTO_LIMIT, useLibrary } from '../state/library';
import { authPhotoUrl, backfillMetadata, createMemoryVideo, photoUrl } from '../lib/api';
import MomentCard from '../components/MomentCard';
import { EmptyState } from '../components/ui/EmptyState';
import { Icon } from '../components/ui/Icon';
import { useToast } from '../components/ui/Toast';

/**
 * Tags — browse all AI-generated and custom tags across your library.
 */
export default function Tags({ photos: propPhotos, onOpenPhoto, onOpenMemories }) {
  const lib = useLibrary();
  const { showToast } = useToast();
  const photos = propPhotos ?? lib.photos ?? [];
  const [filter, setFilter] = useState('');
  const [selectedTag, setSelectedTag] = useState('');
  const [taggingBusy, setTaggingBusy] = useState(false);
  const [videoBusy, setVideoBusy] = useState(false);
  const contextLimit = typeof lib.tagPhotoLimit === 'number' ? lib.tagPhotoLimit : DEFAULT_TAG_PHOTO_LIMIT;
  const [photoLimit, setPhotoLimit] = useState(contextLimit);
  const [showAllPhotos, setShowAllPhotos] = useState(false);
  const maxTagsLimit = typeof lib.maxTagsLimit === 'number' ? lib.maxTagsLimit : 25;

  useEffect(() => {
    setPhotoLimit(contextLimit);
  }, [contextLimit]);

  const updatePhotoLimit = (nextRaw) => {
    const parsed = parseInt(String(nextRaw), 10);
    if (Number.isNaN(parsed)) {
      setPhotoLimit('');
      return;
    }
    const resolved = lib.setTagPhotoLimit ? lib.setTagPhotoLimit(parsed) : Math.max(1, Math.min(5000, parsed));
    setPhotoLimit(resolved);
    setShowAllPhotos(false);
  };

  const commitPhotoLimit = () => {
    const resolved = lib.setTagPhotoLimit ? lib.setTagPhotoLimit(photoLimit) : DEFAULT_TAG_PHOTO_LIMIT;
    setPhotoLimit(resolved);
  };

  const effectiveLimit =
    typeof photoLimit === 'number' && photoLimit >= 1 ? photoLimit : contextLimit;

  const pendingCount = useMemo(
    () => photos.filter((p) => p?.status === 'pending' || p?.status === 'failed').length,
    [photos],
  );

  const tagGroups = useMemo(() => {
    const map = new Map();
    for (const p of photos) {
      const list = Array.isArray(p?.metadata?.tags) ? p.metadata.tags : [];
      const seenForPhoto = new Set();
      for (const raw of list) {
        const label = String(raw || '').trim();
        if (!label) continue;
        const key = label.toLowerCase();
        if (seenForPhoto.has(key)) continue;
        seenForPhoto.add(key);
        if (!map.has(key)) {
          map.set(key, { key, label, photos: [] });
        }
        map.get(key).photos.push({ ...p, url: authPhotoUrl(p) });
      }
    }
    return Array.from(map.values()).sort((a, b) => (
      b.photos.length - a.photos.length || a.label.localeCompare(b.label)
    ));
  }, [photos]);

  const limitedGroups = useMemo(
    () => tagGroups.slice(0, Math.max(0, Math.min(100, maxTagsLimit))),
    [tagGroups, maxTagsLimit],
  );

  const filteredGroups = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return limitedGroups;
    return limitedGroups.filter((g) => g.label.toLowerCase().includes(q));
  }, [limitedGroups, filter]);

  const activeGroup = useMemo(
    () => (selectedTag ? tagGroups.find((g) => g.key === selectedTag.toLowerCase()) || null : null),
    [tagGroups, selectedTag],
  );

  const handleBackfillTags = async () => {
    if (taggingBusy) return;
    setTaggingBusy(true);
    try {
      await backfillMetadata(true);
      showToast('AI tagging started in the background — new tags will appear as photos finish');
    } catch (err) {
      showToast(err?.message || 'Could not start AI tagging', 'error');
    } finally {
      setTaggingBusy(false);
    }
  };

  const handleMakeTagVideo = async (group) => {
    if (!group || videoBusy) return;
    setVideoBusy(true);
    try {
      await createMemoryVideo({
        title: `#${group.label}`,
        source_type: 'tag',
        source_id: group.label,
        photo_ids: group.photos.slice(0, 18).map((p) => p.id),
      });
      showToast(`Memory video queued for #${group.label}`);
      onOpenMemories?.();
    } catch (err) {
      showToast(err?.message || 'Could not generate video for this tag', 'error');
    } finally {
      setVideoBusy(false);
    }
  };

  const renderPhotoLimitControl = () => (
    <label className="tag-limit-control" htmlFor="tag-photo-limit-input">
      <span className="tag-limit-control__label"># of photos</span>
      <input
        id="tag-photo-limit-input"
        type="number"
        min={1}
        max={5000}
        step={1}
        className="input tag-limit-control__input"
        value={photoLimit}
        onChange={(e) => updatePhotoLimit(e.target.value)}
        onBlur={commitPhotoLimit}
      />
    </label>
  );

  if (activeGroup) {
    const visiblePhotos = showAllPhotos
      ? activeGroup.photos
      : activeGroup.photos.slice(0, effectiveLimit);
    const hasMorePhotos = activeGroup.photos.length > effectiveLimit;

    return (
      <div className="view">
        <div style={{ marginBottom: 16 }}>
          <button
            type="button"
            className="text-link"
            onClick={() => {
              setSelectedTag('');
              setShowAllPhotos(false);
            }}
          >
            <Icon name="back" size={16} /> All tags
          </button>
        </div>

        <div className="page-head">
          <div>
            <h1>#{activeGroup.label}</h1>
            <p className="sub">
              {visiblePhotos.length < activeGroup.photos.length
                ? `Showing ${visiblePhotos.length} of ${activeGroup.photos.length} photos tagged with #${activeGroup.label}`
                : `${activeGroup.photos.length} ${activeGroup.photos.length === 1 ? 'photo' : 'photos'} tagged with #${activeGroup.label}`}
            </p>
          </div>
          <div className="page-head__actions">
            {renderPhotoLimitControl()}
            {hasMorePhotos ? (
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                onClick={() => setShowAllPhotos((prev) => !prev)}
              >
                {showAllPhotos ? `Limit to ${effectiveLimit}` : `Show all (${activeGroup.photos.length})`}
              </button>
            ) : null}
            <button
              type="button"
              className="btn btn--red"
              onClick={() => handleMakeTagVideo(activeGroup)}
              disabled={videoBusy}
            >
              <Icon name="video" size={16} />
              {videoBusy ? 'Queueing…' : 'Make video'}
            </button>
          </div>
        </div>

        <div className="masonry">
          {visiblePhotos.map((photo, idx) => (
            <MomentCard
              key={photo.id}
              photo={photo}
              index={idx}
              onOpen={(item) => onOpenPhoto?.(item, visiblePhotos)}
            />
          ))}
        </div>
      </div>
    );
  }

  return (
    <div className="view">
      <div className="page-head">
        <div>
          <h1>Tags</h1>
          <p className="sub">
            {tagGroups.length > maxTagsLimit
              ? `Showing top ${limitedGroups.length} of ${tagGroups.length} tags (Settings limit: ${maxTagsLimit})`
              : `${limitedGroups.length} ${limitedGroups.length === 1 ? 'tag' : 'tags'} across your library`}
            {pendingCount > 0 ? ` · ${pendingCount} awaiting AI tagging` : ''}
          </p>
        </div>
        <div className="page-head__actions">
          {renderPhotoLimitControl()}
          {pendingCount > 0 ? (
            <button type="button" className="btn btn--ghost" onClick={handleBackfillTags} disabled={taggingBusy}>
              <Icon name="sparkle" size={16} />
              {taggingBusy ? 'Starting…' : `Run AI tagging (${pendingCount})`}
            </button>
          ) : null}
        </div>
      </div>

      {limitedGroups.length > 0 ? (
        <div style={{ marginBottom: 22, maxWidth: 380 }}>
          <input
            id="tag-filter-input"
            type="search"
            className="input"
            placeholder="Filter tags…"
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
          />
        </div>
      ) : null}

      {tagGroups.length === 0 ? (
        <EmptyState
          icon="tag"
          title="No tags yet"
          description="Run AI scene tagging on your library or edit tags on any photo to see them organized here."
          action={
            <button type="button" className="btn btn--red btn--sm" onClick={handleBackfillTags} disabled={taggingBusy}>
              {taggingBusy ? 'Starting…' : 'Run AI tagging'}
            </button>
          }
        />
      ) : maxTagsLimit === 0 ? (
        <EmptyState
          icon="tag"
          title="Tags hidden by settings"
          description="Your tag limit is set to 0 in Settings. Raise the slider to show key tags."
        />
      ) : filteredGroups.length === 0 ? (
        <EmptyState
          icon="tag"
          title="No matching tags"
          description={`No tags match "${filter}".`}
          action={<button type="button" className="btn btn--ghost btn--sm" onClick={() => setFilter('')}>Clear filter</button>}
        />
      ) : (
        <div className="tags-grid">
          {filteredGroups.map((group) => {
            const cover = group.photos[0];
            return (
              <button
                key={group.key}
                type="button"
                className="tag-card"
                onClick={() => setSelectedTag(group.key)}
              >
                <div className="tag-card__thumb">
                  {cover ? <img src={photoUrl(cover.id, 'thumb')} alt={group.label} loading="lazy" /> : null}
                </div>
                <div className="tag-card__body">
                  <strong>#{group.label}</strong>
                  <span>{group.photos.length} {group.photos.length === 1 ? 'photo' : 'photos'}</span>
                </div>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}
