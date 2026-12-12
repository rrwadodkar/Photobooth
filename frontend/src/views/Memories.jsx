import { useCallback, useEffect, useMemo, useState } from 'react';
import { useLibrary } from '../state/library';
import {
  autoGenerateMemories,
  createMemoryVideo,
  deleteMemoryVideo,
  fetchMemories,
  fetchMemorySuggestions,
  memoryVideoUrl,
  photoUrl,
} from '../lib/api';
import { EmptyState } from '../components/ui/EmptyState';
import { Icon } from '../components/ui/Icon';
import { Modal } from '../components/ui/Modal';
import { useToast } from '../components/ui/Toast';

const THEMES = [
  { id: 'warm', label: 'Warm', desc: 'Golden tones, 2.8s/photo' },
  { id: 'cinematic', label: 'Cinematic', desc: 'Cool contrast, 3.2s/photo' },
  { id: 'upbeat', label: 'Upbeat', desc: 'Crisp & brisk, 2.0s/photo' },
];

/**
 * Memories — auto-curated highlight reels and rendered MP4 memory videos.
 */
export default function Memories() {
  const lib = useLibrary();
  const { showToast } = useToast();
  const albums = lib.albums ?? [];
  const people = lib.people ?? [];

  const [suggestions, setSuggestions] = useState([]);
  const [videos, setVideos] = useState([]);
  const [loading, setLoading] = useState(true);
  const [autoBusy, setAutoBusy] = useState(false);
  const [renderingKey, setRenderingKey] = useState('');

  const [createOpen, setCreateOpen] = useState(false);
  const [title, setTitle] = useState('');
  const [sourceType, setSourceType] = useState('recent');
  const [sourceId, setSourceId] = useState('');
  const [theme, setTheme] = useState('warm');
  const [secondsPerPhoto, setSecondsPerPhoto] = useState(2.8);
  const [creating, setCreating] = useState(false);
  const [promptText, setPromptText] = useState('');
  const [promptTheme, setPromptTheme] = useState('');
  const [promptBusy, setPromptBusy] = useState(false);

  const promptHints = useMemo(() => {
    const hints = [];
    if (people[0]?.name) hints.push(`Warm highlights with ${people[0].name}`);
    const topTag = (lib.photos || [])
      .flatMap((p) => (Array.isArray(p?.metadata?.tags) ? p.metadata.tags : []))
      .map((t) => String(t).trim())
      .find(Boolean);
    if (topTag) hints.push(`Cinematic reel of ${topTag}`);
    if (albums[0]?.title) hints.push(`Upbeat video from ${albums[0].title}`);
    if (hints.length === 0) hints.push('Warm highlights of recent photos');
    return hints.slice(0, 3);
  }, [people, albums, lib.photos]);

  const load = useCallback(async () => {
    try {
      const [sugs, vids] = await Promise.all([
        fetchMemorySuggestions().catch(() => []),
        fetchMemories().catch(() => []),
      ]);
      setSuggestions(Array.isArray(sugs) ? sugs : []);
      setVideos(Array.isArray(vids) ? vids : []);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const hasRendering = useMemo(
    () => videos.some((v) => v.status === 'queued' || v.status === 'rendering'),
    [videos],
  );

  useEffect(() => {
    if (!hasRendering) return undefined;
    const timer = window.setTimeout(() => {
      fetchMemories()
        .then((next) => {
          if (Array.isArray(next)) setVideos(next);
        })
        .catch(() => {});
    }, 2500);
    return () => window.clearTimeout(timer);
  }, [hasRendering, videos]);

  const handleAutoGenerate = async () => {
    if (autoBusy) return;
    setAutoBusy(true);
    try {
      const created = await autoGenerateMemories();
      const count = Array.isArray(created) ? created.length : 0;
      if (count > 0) {
        showToast(`Rendering ${count} memory ${count === 1 ? 'video' : 'videos'}…`);
        await load();
      } else {
        showToast('All suggested memories are already generated (or add more photos)');
      }
    } catch (err) {
      showToast(err?.message || 'Could not auto-generate memories', 'error');
    } finally {
      setAutoBusy(false);
    }
  };

  const handleGenerateSuggestion = async (sug) => {
    if (renderingKey) return;
    setRenderingKey(sug.key);
    try {
      await createMemoryVideo({
        title: sug.title,
        subtitle: sug.subtitle,
        theme: sug.default_theme || 'warm',
        source_type: sug.source_type,
        source_id: sug.source_id,
        photo_ids: sug.photo_ids,
      });
      showToast(`Rendering “${sug.title}”…`);
      await load();
    } catch (err) {
      showToast(err?.message || 'Could not start video render', 'error');
    } finally {
      setRenderingKey('');
    }
  };

  const handleCreateCustom = async (e) => {
    e.preventDefault();
    if (creating) return;
    setCreating(true);
    try {
      await createMemoryVideo({
        title: title.trim() || undefined,
        theme,
        source_type: sourceType,
        source_id: sourceType === 'album' || sourceType === 'person' ? sourceId : '',
        seconds_per_photo: Number(secondsPerPhoto) || 2.8,
      });
      showToast('Memory video queued for rendering');
      setCreateOpen(false);
      setTitle('');
      await load();
    } catch (err) {
      showToast(err?.message || 'Failed to create memory video', 'error');
    } finally {
      setCreating(false);
    }
  };

  const handleGeneratePrompt = async (e) => {
    e.preventDefault();
    const cleanPrompt = promptText.trim();
    if (!cleanPrompt || promptBusy) return;
    setPromptBusy(true);
    try {
      await createMemoryVideo({
        prompt: cleanPrompt,
        source_type: 'prompt',
        theme: promptTheme || undefined,
      });
      showToast('Generating video from your prompt…');
      setPromptText('');
      await load();
    } catch (err) {
      showToast(err?.message || 'Could not generate video for that prompt', 'error');
    } finally {
      setPromptBusy(false);
    }
  };

  const handleDelete = async (id) => {
    try {
      await deleteMemoryVideo(id);
      setVideos((prev) => prev.filter((v) => v.id !== id));
      showToast('Memory video deleted');
    } catch (err) {
      showToast(err?.message || 'Delete failed', 'error');
    }
  };

  return (
    <div className="view">
      <div className="page-head">
        <div>
          <h1>Memories</h1>
          <p className="sub">
            Auto-curated highlight videos rendered from your favorites, trips, albums, and people.
          </p>
        </div>
        <div className="page-head__actions">
          <button type="button" className="btn btn--ghost" onClick={() => setCreateOpen(true)}>
            <Icon name="plus" size={16} /> Custom reel
          </button>
          <button
            type="button"
            className="btn btn--red"
            onClick={handleAutoGenerate}
            disabled={autoBusy || suggestions.length === 0}
          >
            <Icon name="sparkle" size={16} />
            {autoBusy ? 'Curating…' : 'Auto-generate memories'}
          </button>
        </div>
      </div>

      <form className="prompt-box" onSubmit={handleGeneratePrompt} aria-label="Generate video from prompt">
        <div className="prompt-box__head">
          <div>
            <p className="kicker">Prompt to Video</p>
            <h2>Describe a video to generate</h2>
          </div>
          <div className="chips">
            {[['', 'Auto style'], ['warm', 'Warm'], ['cinematic', 'Cinematic'], ['upbeat', 'Upbeat']].map(([id, label]) => (
              <button
                key={id || 'auto'}
                type="button"
                className="chip chip--soft"
                aria-pressed={promptTheme === id}
                onClick={() => setPromptTheme(id)}
              >
                {label}
              </button>
            ))}
          </div>
        </div>
        <div className="prompt-box__row">
          <input
            id="memory-prompt-input"
            className="input"
            type="text"
            placeholder="e.g. Warm celebration highlights with Maya, or Cinematic sunset reel…"
            value={promptText}
            onChange={(e) => setPromptText(e.target.value)}
          />
          <button
            type="submit"
            className="btn btn--red"
            disabled={!promptText.trim() || promptBusy}
          >
            <Icon name="video" size={16} />
            {promptBusy ? 'Generating…' : 'Generate from prompt'}
          </button>
        </div>
        <div className="prompt-box__hints">
          {promptHints.map((hint) => (
            <button
              key={hint}
              type="button"
              className="chip chip--soft"
              onClick={() => setPromptText(hint)}
            >
              {hint}
            </button>
          ))}
        </div>
      </form>

      {loading ? (
        <div className="album-grid" aria-hidden="true">
          {Array.from({ length: 3 }).map((_, i) => (
            <div key={i} className="album-card">
              <div className="album-cover skeleton" style={{ aspectRatio: '16 / 9' }} />
              <div className="album-body">
                <div className="skeleton" style={{ height: 16, width: '65%' }} />
                <div className="skeleton" style={{ height: 12, width: '40%', marginTop: 8 }} />
              </div>
            </div>
          ))}
        </div>
      ) : (
        <>
          <section className="section" aria-labelledby="videos-title">
            <div className="section-head">
              <div>
                <p className="kicker">01 — Generated Reels</p>
                <h2 id="videos-title">Your memory videos</h2>
              </div>
            </div>

            {videos.length === 0 ? (
              <EmptyState
                icon="video"
                title="No memory videos yet"
                description="Pick a curated suggestion below or click Auto-generate memories to render your first MP4 highlight reel."
                action={
                  suggestions.length > 0 ? (
                    <button type="button" className="btn btn--dark btn--sm" onClick={handleAutoGenerate} disabled={autoBusy}>
                      Auto-generate memories
                    </button>
                  ) : null
                }
              />
            ) : (
              <div className="memory-video-grid">
                {videos.map((mv) => {
                  const streamUrl = mv.status === 'completed' ? memoryVideoUrl(mv.id) : '';
                  const coverUrl = mv.cover_photo_id ? photoUrl(mv.cover_photo_id, 'thumb') : '';
                  return (
                    <article key={mv.id} className="memory-video-card">
                      <div className="memory-video-card__media">
                        {mv.status === 'completed' ? (
                          <video
                            controls
                            preload="metadata"
                            poster={coverUrl || undefined}
                            src={streamUrl}
                          />
                        ) : (
                          <div className="memory-video-card__placeholder">
                            {coverUrl ? <img src={coverUrl} alt="" /> : null}
                            <div className="memory-video-card__overlay">
                              {mv.status === 'failed' ? (
                                <span className="small">Render failed: {mv.error_message || 'worker error'}</span>
                              ) : (
                                <>
                                  <Icon name="loader" size={22} className="icon--spin" />
                                  <span className="small">Rendering MP4…</span>
                                </>
                              )}
                            </div>
                          </div>
                        )}
                      </div>
                      <div className="memory-video-card__body">
                        <div>
                          <h3>{mv.title}</h3>
                          <p className="small muted">
                            {mv.subtitle || `${mv.photo_ids?.length || 0} photos`}
                            {mv.duration_seconds ? ` · ${mv.duration_seconds.toFixed(1)}s` : ''}
                            {` · ${mv.theme}`}
                          </p>
                        </div>
                        <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
                          {mv.status === 'completed' ? (
                            <a
                              className="round-btn"
                              href={streamUrl}
                              download={`${mv.title.replace(/[^a-z0-9-_]+/gi, '_')}.mp4`}
                              aria-label="Download MP4"
                              title="Download MP4"
                            >
                              <Icon name="download" size={17} />
                            </a>
                          ) : null}
                          <button
                            type="button"
                            className="round-btn"
                            style={{ color: 'var(--red)' }}
                            onClick={() => handleDelete(mv.id)}
                            aria-label="Delete memory video"
                            title="Delete memory video"
                          >
                            <Icon name="trash" size={17} />
                          </button>
                        </div>
                      </div>
                    </article>
                  );
                })}
              </div>
            )}
          </section>

          <section className="section" aria-labelledby="suggestions-title">
            <div className="section-head">
              <div>
                <p className="kicker">02 — Curated From Your Library</p>
                <h2 id="suggestions-title">Suggested reels</h2>
              </div>
            </div>

            {suggestions.length === 0 ? (
              <p className="muted small">Upload or scan at least 2 photos to unlock auto-curated memory suggestions.</p>
            ) : (
              <div className="album-grid">
                {suggestions.map((sug) => (
                  <div key={sug.key} className="album-card" style={{ cursor: 'default' }}>
                    <div className="album-cover">
                      {sug.cover_photo_id ? (
                        <img src={photoUrl(sug.cover_photo_id, 'thumb')} alt={sug.title} loading="lazy" />
                      ) : null}
                      <span className="album-badge">{sug.default_theme}</span>
                      <span className="album-count">{sug.photo_count} photos</span>
                    </div>
                    <div className="album-body">
                      <div className="album-body__main">
                        <h3>{sug.title}</h3>
                        <p>{sug.subtitle}</p>
                      </div>
                      <button
                        type="button"
                        className="btn btn--dark btn--sm"
                        disabled={renderingKey === sug.key}
                        onClick={() => handleGenerateSuggestion(sug)}
                      >
                        {renderingKey === sug.key ? 'Starting…' : 'Generate'}
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </section>
        </>
      )}

      <Modal open={createOpen} onClose={() => !creating && setCreateOpen(false)} title="Create memory video">
        <form className="modal__body" onSubmit={handleCreateCustom} style={{ display: 'grid', gap: 14 }}>
          <div>
            <label className="label" htmlFor="mv-title">Title</label>
            <input
              id="mv-title"
              className="input"
              type="text"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="Summer Highlights (optional)"
            />
          </div>
          <div>
            <label className="label" htmlFor="mv-source">Source</label>
            <select
              id="mv-source"
              className="input"
              value={sourceType}
              onChange={(e) => {
                const next = e.target.value;
                setSourceType(next);
                if (next === 'album') setSourceId(albums[0]?.id || '');
                else if (next === 'person') setSourceId(people[0]?.id || '');
                else setSourceId('');
              }}
            >
              <option value="recent">Recent photos</option>
              <option value="favorites">Favorites</option>
              {albums.length > 0 ? <option value="album">Specific album</option> : null}
              {people.length > 0 ? <option value="person">Specific person</option> : null}
            </select>
          </div>

          {sourceType === 'album' ? (
            <div>
              <label className="label" htmlFor="mv-album">Album</label>
              <select id="mv-album" className="input" value={sourceId} onChange={(e) => setSourceId(e.target.value)}>
                {albums.map((a) => <option key={a.id} value={a.id}>{a.title}</option>)}
              </select>
            </div>
          ) : null}

          {sourceType === 'person' ? (
            <div>
              <label className="label" htmlFor="mv-person">Person</label>
              <select id="mv-person" className="input" value={sourceId} onChange={(e) => setSourceId(e.target.value)}>
                {people.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
              </select>
            </div>
          ) : null}

          <div>
            <span className="label">Theme</span>
            <div className="chips" style={{ marginTop: 6 }}>
              {THEMES.map((t) => (
                <button
                  key={t.id}
                  type="button"
                  className="chip chip--soft"
                  aria-pressed={theme === t.id}
                  onClick={() => {
                    setTheme(t.id);
                    setSecondsPerPhoto(t.id === 'upbeat' ? 2.0 : t.id === 'cinematic' ? 3.2 : 2.8);
                  }}
                >
                  {t.label}
                </button>
              ))}
            </div>
          </div>

          <div>
            <label className="label" htmlFor="mv-sec">Seconds per photo</label>
            <input
              id="mv-sec"
              className="input"
              type="number"
              step="0.2"
              min="1"
              max="8"
              value={secondsPerPhoto}
              onChange={(e) => setSecondsPerPhoto(e.target.value)}
            />
          </div>

          <div className="modal__foot">
            <button type="button" className="btn btn--ghost" onClick={() => setCreateOpen(false)} disabled={creating}>
              Cancel
            </button>
            <button type="submit" className="btn btn--red" disabled={creating}>
              {creating ? 'Queueing…' : 'Generate video'}
            </button>
          </div>
        </form>
      </Modal>
    </div>
  );
}
