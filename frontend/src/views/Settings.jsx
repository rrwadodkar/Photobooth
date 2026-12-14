import { useEffect, useState } from 'react';
import {
  backfillMetadata,
  fetchAISettings,
  fetchLibrarySettings,
  photoUrl,
  previewOrganize,
  runOrganize,
  scanDuplicates,
  scanLibrary,
  testAIConnection,
  trashDuplicates,
  updateAISettings,
  updateLibrarySettings,
} from '../lib/api';
import { Icon } from '../components/ui/Icon';
import { useToast } from '../components/ui/Toast';
import { useLibrary } from '../state/library';

const FALLBACK_PROVIDERS_LIST = [
  { id: 'ollama', label: 'Ollama', default_base_url: 'http://host.docker.internal:11434', default_model: 'llava:7b', description: 'Local Ollama server (/api/generate)' },
  { id: 'lmstudio', label: 'LM Studio', default_base_url: 'http://host.docker.internal:1234/v1', default_model: 'auto', description: 'LM Studio local OpenAI-compatible vision server' },
  { id: 'llamacpp', label: 'llama.cpp', default_base_url: 'http://host.docker.internal:8081/v1', default_model: 'auto', description: 'llama.cpp llama-server multimodal endpoint' },
  { id: 'vllm', label: 'vLLM', default_base_url: 'http://host.docker.internal:8000/v1', default_model: 'auto', description: 'vLLM OpenAI-compatible vision server' },
  { id: 'localai', label: 'LocalAI', default_base_url: 'http://host.docker.internal:8080/v1', default_model: 'auto', description: 'LocalAI OpenAI-compatible server' },
  { id: 'openai_compatible', label: 'Custom OpenAI-Compatible', default_base_url: 'http://host.docker.internal:1234/v1', default_model: 'auto', description: 'Any OpenAI /v1/chat/completions vision endpoint' },
  { id: 'auto', label: 'Auto (Try Local Backends)', default_base_url: '', default_model: 'auto', description: 'Automatically tries Ollama, LM Studio, and llama.cpp in order' },
];

/**
 * Settings — configure local vision inference backends (Ollama, LM Studio, llama.cpp, vLLM, LocalAI, OpenAI-compatible).
 */
export default function Settings() {
  const { showToast } = useToast();
  const lib = useLibrary();
  const [providers, setProviders] = useState(FALLBACK_PROVIDERS_LIST);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [probe, setProbe] = useState(null);
  const [error, setError] = useState('');

  const [provider, setProvider] = useState('ollama');
  const [baseUrl, setBaseUrl] = useState('http://host.docker.internal:11434');
  const [model, setModel] = useState('llava:7b');
  const [apiKey, setApiKey] = useState('');
  const [hasSavedKey, setHasSavedKey] = useState(false);
  const [clearKey, setClearKey] = useState(false);
  const [fallbacks, setFallbacks] = useState([]);
  const [timeoutSeconds, setTimeoutSeconds] = useState(180);
  const [maxTokens, setMaxTokens] = useState(256);
  const [maxTagsLimit, setMaxTagsLimit] = useState(25);
  const [tagPhotoLimit, setTagPhotoLimit] = useState(
    typeof lib.tagPhotoLimit === 'number' ? lib.tagPhotoLimit : 50,
  );

  const [libFolder, setLibFolder] = useState('');
  const [libResolved, setLibResolved] = useState('');
  const [libRoot, setLibRoot] = useState('');
  const [libOptions, setLibOptions] = useState([]);
  const [libSaving, setLibSaving] = useState(false);
  const [libError, setLibError] = useState('');
  const [metaSyncEnabled, setMetaSyncEnabled] = useState(() => {
    try {
      return localStorage.getItem('photobooth_metadata_sync_enabled') === 'true';
    } catch {
      return false;
    }
  });
  const [metaSyncBusy, setMetaSyncBusy] = useState(false);

  const [dupBusy, setDupBusy] = useState(false);
  const [dupCleaning, setDupCleaning] = useState(false);
  const [dupReport, setDupReport] = useState(null);

  const [orgMode, setOrgMode] = useState('place');
  const [orgSourceAlbumId, setOrgSourceAlbumId] = useState('');
  const [orgMoveFiles, setOrgMoveFiles] = useState(true);
  const [orgPruneEmpty, setOrgPruneEmpty] = useState(false);
  const [orgBusy, setOrgBusy] = useState(false);
  const [orgResult, setOrgResult] = useState(null);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    Promise.all([
      fetchAISettings(),
      fetchLibrarySettings().catch(() => null),
    ])
      .then(([data, libData]) => {
        if (cancelled) return;
        if (Array.isArray(data?.providers) && data.providers.length > 0) {
          setProviders(data.providers);
        }
        const s = data?.settings;
        if (s) {
          setProvider(s.provider || 'ollama');
          setBaseUrl(s.base_url || '');
          setModel(s.model || 'llava:7b');
          setHasSavedKey(Boolean(s.has_api_key));
          setFallbacks(Array.isArray(s.fallback_providers) ? s.fallback_providers : []);
          setTimeoutSeconds(s.timeout_seconds || 180);
          setMaxTokens(s.max_tokens || 256);
          if (typeof s.max_tags_limit === 'number') {
            setMaxTagsLimit(s.max_tags_limit);
          }
        }
        if (libData) {
          setLibFolder(libData.folder || '');
          setLibResolved(libData.resolved_path || '');
          setLibRoot(libData.library_root || '');
          setLibOptions(Array.isArray(libData.folders) ? libData.folders : []);
        }
      })
      .catch((err) => {
        if (!cancelled) setError(err?.message || 'Could not load AI settings.');
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => { cancelled = true; };
  }, []);

  const handleSaveLibraryFolder = async (e, andScan = false) => {
    e?.preventDefault?.();
    if (libSaving) return;
    setLibSaving(true);
    setLibError('');
    try {
      const saved = await updateLibrarySettings(libFolder);
      setLibFolder(saved.folder ?? libFolder);
      setLibResolved(saved.resolved_path || '');
      showToast('Library folder saved');
      if (andScan) {
        await scanLibrary(saved.folder ?? libFolder);
        showToast('Scan started for your folder');
      }
    } catch (err) {
      setLibError(err?.message || 'Could not save library folder.');
    } finally {
      setLibSaving(false);
    }
  };

  const handleSyncMetadata = async (mode = 'exif') => {
    if (metaSyncBusy) return;
    setMetaSyncBusy(true);
    try {
      const res = await backfillMetadata(mode === 'ai', mode);
      if (res?.status === 'started') {
        showToast('Metadata & AI tag sync started in the background');
      } else {
        showToast(`Synced metadata for ${res?.photos_processed ?? 0} photos`);
      }
      await lib.refresh?.();
    } catch (err) {
      showToast(err?.message || 'Metadata sync failed', 'error');
    } finally {
      setMetaSyncBusy(false);
    }
  };

  const handleToggleMetadataSync = async (checked) => {
    setMetaSyncEnabled(checked);
    try {
      localStorage.setItem('photobooth_metadata_sync_enabled', checked ? 'true' : 'false');
    } catch {
      /* storage unavailable */
    }
    if (checked) {
      showToast('Metadata sync enabled');
      await handleSyncMetadata('exif');
    } else {
      showToast('Metadata sync disabled');
    }
  };

  const handleScanDuplicates = async () => {
    if (dupBusy) return;
    setDupBusy(true);
    try {
      const report = await scanDuplicates();
      setDupReport(report);
      if (report.redundant_count === 0) {
        showToast(`Checked ${report.total_photos_scanned} items — no duplicates found`);
      } else {
        showToast(`Found ${report.redundant_count} duplicate(s) across ${report.duplicate_groups} group(s)`);
      }
    } catch (err) {
      showToast(err?.message || 'Duplicate check failed', 'error');
    } finally {
      setDupBusy(false);
    }
  };

  const handleTrashDuplicates = async (ids = []) => {
    if (dupCleaning) return;
    setDupCleaning(true);
    try {
      const res = await trashDuplicates(ids);
      showToast(`Moved ${res?.trashed ?? 0} duplicate(s) to Trash`);
      const next = await scanDuplicates();
      setDupReport(next);
      await lib.refresh?.();
    } catch (err) {
      showToast(err?.message || 'Could not clean duplicates', 'error');
    } finally {
      setDupCleaning(false);
    }
  };

  const handleOrganize = async (dryRun) => {
    if (orgBusy) return;
    setOrgBusy(true);
    try {
      const payload = {
        mode: orgMode,
        source_album_id: orgSourceAlbumId || null,
        move_files: orgMoveFiles,
        prune_empty_albums: orgPruneEmpty,
      };
      const res = dryRun ? await previewOrganize(payload) : await runOrganize(payload);
      setOrgResult(res);
      if (dryRun) {
        showToast(`Preview: ${res.albums_created} new album(s), ${res.photos_migrated} photo(s) to migrate`);
      } else {
        showToast(`Organized ${res.photos_migrated} photo(s) across ${res.albums?.length ?? 0} album(s)`);
        await lib.refresh?.();
      }
    } catch (err) {
      showToast(err?.message || 'Auto-organize failed', 'error');
    } finally {
      setOrgBusy(false);
    }
  };

  const selectProvider = (nextId) => {
    setProvider(nextId);
    setProbe(null);
    const info = providers.find((p) => p.id === nextId);
    if (info) {
      setBaseUrl(info.default_base_url || '');
      setModel(info.default_model || 'auto');
    }
    setFallbacks((prev) => prev.filter((id) => id !== nextId));
  };

  const toggleFallback = (id) => {
    setFallbacks((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    );
  };

  const swapLocalhost = (targetHost) => {
    if (!baseUrl) return;
    setBaseUrl(baseUrl.replace(/\/\/(host\.docker\.internal|localhost|127\.0\.0\.1)/i, `//${targetHost}`));
  };

  const handleTest = async () => {
    if (testing) return;
    setTesting(true);
    setProbe(null);
    setError('');
    try {
      const res = await testAIConnection({
        provider,
        base_url: baseUrl.trim(),
        api_key: apiKey.trim() || undefined,
      });
      setProbe(res);
      if (res.ok && res.models?.length > 0 && (!model || model === 'auto')) {
        setModel(res.models[0]);
      }
    } catch (err) {
      setProbe({ ok: false, provider, base_url: baseUrl, models: [], error: err?.message || 'Connection test failed' });
    } finally {
      setTesting(false);
    }
  };

  const handleSave = async (e) => {
    e.preventDefault();
    if (saving) return;
    setSaving(true);
    setError('');
    try {
      const parsedTagLimit = Math.max(0, Math.min(100, Number.isFinite(Number(maxTagsLimit)) ? Number(maxTagsLimit) : 25));
      const res = await updateAISettings({
        provider,
        base_url: baseUrl.trim(),
        model: model.trim() || 'auto',
        api_key: apiKey.trim() || undefined,
        clear_api_key: clearKey,
        fallback_providers: fallbacks,
        timeout_seconds: Number(timeoutSeconds) || 180,
        max_tokens: Number(maxTokens) || 256,
        max_tags_limit: parsedTagLimit,
      });
      if (res?.settings) {
        setHasSavedKey(Boolean(res.settings.has_api_key));
        setApiKey('');
        setClearKey(false);
        if (typeof res.settings.max_tags_limit === 'number') {
          setMaxTagsLimit(res.settings.max_tags_limit);
          lib.setMaxTagsLimit?.(res.settings.max_tags_limit);
        }
      }
      if (lib.setTagPhotoLimit) {
        const resolvedPhotos = lib.setTagPhotoLimit(tagPhotoLimit);
        setTagPhotoLimit(resolvedPhotos);
      }
      showToast('AI inference settings saved');
    } catch (err) {
      setError(err?.message || 'Could not save settings.');
    } finally {
      setSaving(false);
    }
  };

  const activeInfo = providers.find((p) => p.id === provider);

  return (
    <div className="view">
      <div className="page-head">
        <div>
          <h1>Settings</h1>
          <p className="sub">
            Choose which local vision inference server analyzes your photos (Ollama, LM Studio, llama.cpp, vLLM, LocalAI, or any OpenAI-compatible endpoint).
          </p>
        </div>
      </div>

      {error ? <div className="alert alert--error" role="alert" style={{ marginBottom: 18 }}>{error}</div> : null}

      {!loading ? (
        <form className="settings-card" onSubmit={(e) => handleSaveLibraryFolder(e, false)} style={{ marginBottom: 22 }}>
          <div className="settings-section">
            <p className="kicker">My Photo Folder</p>
            <p className="small muted" style={{ marginTop: 4 }}>
              Choose your personal subfolder inside the mounted library{libRoot ? ` (${libRoot})` : ''} to scan and browse.
            </p>
          </div>

          {libOptions.length > 0 ? (
            <div className="chips" style={{ flexWrap: 'wrap', marginBottom: 14 }} role="group" aria-label="Available library folders">
              {libOptions.map((opt) => {
                const selected = libFolder === opt.relative_path || libFolder === opt.path;
                return (
                  <button
                    key={opt.path}
                    type="button"
                    className="chip chip--soft"
                    aria-pressed={selected}
                    onClick={() => setLibFolder(opt.relative_path)}
                  >
                    {selected ? <Icon name="check" size={14} /> : <Icon name="folder" size={14} />}
                    {opt.name} ({opt.image_count})
                  </button>
                );
              })}
            </div>
          ) : null}

          <div className="field">
            <label className="label" htmlFor="library-folder-input">Folder path</label>
            <input
              id="library-folder-input"
              className="input"
              type="text"
              value={libFolder}
              onChange={(e) => setLibFolder(e.target.value)}
              placeholder={libRoot ? `Relative folder (e.g. Album P) or ${libRoot}/...` : '/path/to/your/photos'}
            />
            {libResolved ? (
              <span className="hint">Active scan folder: <code>{libResolved}</code></span>
            ) : null}
          </div>

          {libError ? <div className="alert alert--error" role="alert" style={{ marginTop: 12 }}>{libError}</div> : null}

          <div className="settings-actions">
            <button
              type="button"
              className="btn btn--ghost"
              onClick={(e) => handleSaveLibraryFolder(e, true)}
              disabled={libSaving}
            >
              <Icon name="sparkle" size={16} />
              Save & scan now
            </button>
            <button type="submit" className="btn btn--dark" disabled={libSaving}>
              {libSaving ? 'Saving…' : 'Save folder'}
            </button>
          </div>
        </form>
      ) : null}

      {!loading ? (
        <section className="settings-card" aria-label="Metadata sync" style={{ marginBottom: 22 }}>
          <div className="settings-section">
            <p className="kicker">Metadata & Places Sync</p>
            <p className="small muted" style={{ marginTop: 4 }}>
              Re-extract EXIF timestamps, camera info, and GPS locations into Places across your existing library.
            </p>
          </div>

          <label style={{ display: 'flex', alignItems: 'center', gap: 10, cursor: 'pointer', marginBottom: 16 }}>
            <input
              id="settings-metadata-sync-toggle"
              type="checkbox"
              checked={metaSyncEnabled}
              onChange={(e) => handleToggleMetadataSync(e.target.checked)}
              disabled={metaSyncBusy}
            />
            <span className="label" style={{ margin: 0 }}>Enable metadata sync</span>
          </label>

          <div className="settings-actions">
            <button
              type="button"
              className="btn btn--ghost"
              onClick={() => handleSyncMetadata('ai')}
              disabled={metaSyncBusy}
            >
              <Icon name="sparkle" size={16} />
              Retry pending AI tags
            </button>
            <button
              type="button"
              className="btn btn--dark"
              onClick={() => handleSyncMetadata('exif')}
              disabled={metaSyncBusy}
            >
              {metaSyncBusy ? 'Syncing…' : 'Sync metadata now'}
            </button>
          </div>
        </section>
      ) : null}

      {!loading ? (
        <section className="settings-card" aria-label="Duplicate check" style={{ marginBottom: 22 }}>
          <div className="settings-section">
            <p className="kicker">Duplicate Check</p>
            <p className="small muted" style={{ marginTop: 4 }}>
              Detect exact duplicate photos or videos across your library and safely move extra copies to Trash while keeping one original.
            </p>
          </div>

          <div className="settings-actions" style={{ justifyContent: 'flex-start', marginBottom: dupReport ? 14 : 0 }}>
            <button
              type="button"
              id="settings-duplicate-scan-btn"
              className="btn btn--dark"
              onClick={handleScanDuplicates}
              disabled={dupBusy || dupCleaning}
            >
              <Icon name="search" size={16} />
              {dupBusy ? 'Checking…' : 'Check for duplicates'}
            </button>
            {dupReport && dupReport.redundant_count > 0 ? (
              <button
                type="button"
                id="settings-duplicate-trash-btn"
                className="btn btn--red"
                onClick={() => handleTrashDuplicates([])}
                disabled={dupBusy || dupCleaning}
              >
                <Icon name="trash" size={16} />
                {dupCleaning ? 'Moving…' : `Move ${dupReport.redundant_count} duplicate${dupReport.redundant_count === 1 ? '' : 's'} to Trash`}
              </button>
            ) : null}
          </div>

          {dupReport ? (
            <div style={{ marginTop: 12 }}>
              <div className="alert alert--success" style={{ marginBottom: dupReport.groups?.length ? 12 : 0 }}>
                Scanned <strong>{dupReport.total_photos_scanned}</strong> items ·{' '}
                {dupReport.redundant_count === 0
                  ? '0 duplicate copies found.'
                  : `${dupReport.duplicate_groups} duplicate group(s) (${dupReport.redundant_count} redundant copy${dupReport.redundant_count === 1 ? '' : ' copies'}).`}
              </div>
              {dupReport.groups?.length > 0 ? (
                <div style={{ display: 'grid', gap: 10 }}>
                  {dupReport.groups.slice(0, 12).map((grp) => (
                    <div
                      key={grp.file_hash}
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        gap: 12,
                        padding: 10,
                        borderRadius: 12,
                        border: '1px solid var(--border)',
                        flexWrap: 'wrap',
                      }}
                    >
                      <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
                        <img
                          src={photoUrl(grp.keep.photo_id, 'thumb')}
                          alt={grp.keep.filename}
                          style={{ width: 44, height: 44, borderRadius: 8, objectFit: 'cover', flexShrink: 0 }}
                        />
                        <div className="small">
                          <div>
                            <strong>Keep:</strong> {grp.keep.album_title || 'Library'} / <code>{grp.keep.filename}</code>
                          </div>
                          <div className="muted">
                            <strong>Duplicates ({grp.duplicates.length}):</strong>{' '}
                            {grp.duplicates.map((d) => `${d.album_title || 'Library'} / ${d.filename}`).join(', ')}
                          </div>
                        </div>
                      </div>
                      <button
                        type="button"
                        className="btn btn--ghost btn--sm"
                        style={{ color: 'var(--red)' }}
                        disabled={dupCleaning}
                        onClick={() => handleTrashDuplicates(grp.duplicates.map((d) => d.photo_id))}
                      >
                        Trash {grp.duplicates.length}
                      </button>
                    </div>
                  ))}
                  {dupReport.groups.length > 12 ? (
                    <p className="hint">Showing first 12 of {dupReport.groups.length} duplicate groups.</p>
                  ) : null}
                </div>
              ) : null}
            </div>
          ) : null}
        </section>
      ) : null}

      {!loading ? (
        <section className="settings-card" aria-label="Auto-organize albums" style={{ marginBottom: 22 }}>
          <div className="settings-section">
            <p className="kicker">Auto-Organize Albums</p>
            <p className="small muted" style={{ marginTop: 4 }}>
              Automatically create new albums grouped by Place or Timeline (Months) and migrate matching photos into them.
            </p>
          </div>

          <div className="chips" style={{ flexWrap: 'wrap', marginBottom: 14 }} role="group" aria-label="Organize grouping mode">
            {[
              { id: 'place', label: 'By Place' },
              { id: 'month', label: 'Timeline (Months)' },
              { id: 'place_month', label: 'Place & Month' },
            ].map((opt) => (
              <button
                key={opt.id}
                type="button"
                className="chip chip--soft"
                aria-pressed={orgMode === opt.id}
                onClick={() => {
                  setOrgMode(opt.id);
                  setOrgResult(null);
                }}
              >
                {orgMode === opt.id ? <Icon name="check" size={14} /> : null}
                {opt.label}
              </button>
            ))}
          </div>

          <div className="field" style={{ marginBottom: 12 }}>
            <label className="label" htmlFor="organize-source-album">Source album scope</label>
            <select
              id="organize-source-album"
              className="input"
              style={{ maxWidth: 320 }}
              value={orgSourceAlbumId}
              onChange={(e) => {
                setOrgSourceAlbumId(e.target.value);
                setOrgResult(null);
              }}
            >
              <option value="">All library albums</option>
              {(lib.albums || []).map((alb) => (
                <option key={alb.id} value={alb.id}>{alb.title}</option>
              ))}
            </select>
          </div>

          <div style={{ display: 'grid', gap: 8, marginBottom: 16 }}>
            <label style={{ display: 'flex', alignItems: 'center', gap: 10, cursor: 'pointer' }}>
              <input
                type="checkbox"
                checked={orgMoveFiles}
                onChange={(e) => setOrgMoveFiles(e.target.checked)}
                disabled={orgBusy}
              />
              <span className="small">Move uploaded storage files into the new album folders on disk</span>
            </label>
            <label style={{ display: 'flex', alignItems: 'center', gap: 10, cursor: 'pointer' }}>
              <input
                type="checkbox"
                checked={orgPruneEmpty}
                onChange={(e) => setOrgPruneEmpty(e.target.checked)}
                disabled={orgBusy}
              />
              <span className="small">Remove empty source albums after all photos migrate</span>
            </label>
          </div>

          <div className="settings-actions">
            <button
              type="button"
              id="settings-organize-preview-btn"
              className="btn btn--ghost"
              onClick={() => handleOrganize(true)}
              disabled={orgBusy}
            >
              {orgBusy ? 'Working…' : 'Preview albums'}
            </button>
            <button
              type="button"
              id="settings-organize-run-btn"
              className="btn btn--dark"
              onClick={() => handleOrganize(false)}
              disabled={orgBusy}
            >
              <Icon name="sparkle" size={16} />
              {orgBusy ? 'Organizing…' : 'Auto-organize now'}
            </button>
          </div>

          {orgResult ? (
            <div style={{ marginTop: 14 }}>
              <div className="alert alert--success">
                {orgResult.dry_run ? 'Preview: ' : 'Completed: '}
                <strong>{orgResult.albums_created}</strong> new album(s){orgResult.dry_run ? ' to create' : ' created'} ·{' '}
                <strong>{orgResult.photos_migrated}</strong> photo(s){orgResult.dry_run ? ' ready to migrate' : ' migrated'}
                {orgResult.files_moved > 0 ? ` · ${orgResult.files_moved} disk file(s) ${orgResult.dry_run ? 'to move' : 'moved'}` : ''}
                {orgResult.skipped > 0 ? ` · ${orgResult.skipped} skipped` : ''}
              </div>
              {orgResult.albums?.length > 0 ? (
                <div className="chips" style={{ flexWrap: 'wrap', marginTop: 10 }}>
                  {orgResult.albums.slice(0, 20).map((a) => (
                    <span key={a.title} className="chip chip--soft">
                      {a.created ? '+ New: ' : ''}{a.title} ({a.migrated_count})
                    </span>
                  ))}
                  {orgResult.albums.length > 20 ? (
                    <span className="hint">+{orgResult.albums.length - 20} more albums</span>
                  ) : null}
                </div>
              ) : null}
            </div>
          ) : null}
        </section>
      ) : null}

      {loading ? (
        <div className="settings-card">
          <div className="skeleton" style={{ height: 22, width: 220, marginBottom: 14 }} />
          <div className="skeleton" style={{ height: 42, width: '100%', marginBottom: 12 }} />
          <div className="skeleton" style={{ height: 42, width: '100%' }} />
        </div>
      ) : (
        <form className="settings-card" onSubmit={handleSave}>
          <div className="settings-section">
            <p className="kicker">Inference Provider</p>
            <div className="provider-grid" role="radiogroup" aria-label="Inference provider">
              {providers.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  className={`provider-tile${provider === item.id ? ' is-selected' : ''}`}
                  onClick={() => selectProvider(item.id)}
                  aria-pressed={provider === item.id}
                >
                  <strong>{item.label}</strong>
                  <span>{item.description}</span>
                </button>
              ))}
            </div>
          </div>

          <div className="settings-grid">
            {provider !== 'auto' ? (
              <div className="field">
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
                  <label className="label" htmlFor="ai-base-url">Base URL</label>
                  <div style={{ display: 'flex', gap: 8 }}>
                    <button type="button" className="text-link small" onClick={() => swapLocalhost('host.docker.internal')}>
                      Docker host
                    </button>
                    <button type="button" className="text-link small" onClick={() => swapLocalhost('localhost')}>
                      localhost
                    </button>
                  </div>
                </div>
                <input
                  id="ai-base-url"
                  className="input"
                  type="url"
                  value={baseUrl}
                  onChange={(e) => setBaseUrl(e.target.value)}
                  placeholder={activeInfo?.default_base_url || 'http://host.docker.internal:11434'}
                  required
                />
                <span className="hint">Use <code>host.docker.internal</code> when API/worker runs inside Docker, or <code>localhost</code> for local runs.</span>
              </div>
            ) : null}

            <div className="field">
              <label className="label" htmlFor="ai-model">Vision Model</label>
              <input
                id="ai-model"
                className="input"
                type="text"
                value={model}
                onChange={(e) => setModel(e.target.value)}
                placeholder={activeInfo?.default_model || 'llava:7b'}
              />
              <span className="hint">
                {provider === 'ollama'
                  ? 'E.g. llava:7b, llama3.2-vision, qwen2.5vl.'
                  : 'Use "auto" to auto-pick the loaded model from /v1/models, or enter an exact model ID.'}
              </span>
            </div>
          </div>

          {probe ? (
            <div className={`alert ${probe.ok ? 'alert--success' : 'alert--error'}`} role="status">
              <div style={{ flex: 1 }}>
                {probe.ok ? (
                  <>
                    <strong>Connected</strong> to {probe.provider} ({probe.base_url})
                    {probe.models?.length > 0 ? (
                      <div className="tag-row" style={{ marginTop: 8 }}>
                        {probe.models.slice(0, 12).map((m) => (
                          <button
                            key={m}
                            type="button"
                            className={`tag${model === m ? '' : ' tag--unknown'}`}
                            onClick={() => setModel(m)}
                            title="Use this model"
                          >
                            {m}
                          </button>
                        ))}
                      </div>
                    ) : (
                      <span className="small muted" style={{ display: 'block', marginTop: 4 }}>
                        Server reachable, no models reported yet.
                      </span>
                    )}
                  </>
                ) : (
                  <>Connection failed: {probe.error || 'Server unreachable'}</>
                )}
              </div>
            </div>
          ) : null}

          <div className="settings-grid">
            <div className="field">
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <label className="label" htmlFor="ai-api-key">API Key (optional)</label>
                {hasSavedKey && !clearKey ? (
                  <button
                    type="button"
                    className="text-link small"
                    onClick={() => { setClearKey(true); setApiKey(''); }}
                  >
                    Clear saved key
                  </button>
                ) : null}
              </div>
              <input
                id="ai-api-key"
                className="input"
                type="password"
                value={apiKey}
                onChange={(e) => { setApiKey(e.target.value); setClearKey(false); }}
                placeholder={hasSavedKey && !clearKey ? '•••••••• (saved key kept)' : 'Optional Bearer token'}
                autoComplete="off"
              />
            </div>

            <div className="settings-grid-inline">
              <div className="field">
                <label className="label" htmlFor="ai-timeout">Timeout (s)</label>
                <input
                  id="ai-timeout"
                  className="input"
                  type="number"
                  min={10}
                  max={600}
                  value={timeoutSeconds}
                  onChange={(e) => setTimeoutSeconds(e.target.value)}
                />
              </div>
              <div className="field">
                <label className="label" htmlFor="ai-tokens">Max tokens</label>
                <input
                  id="ai-tokens"
                  className="input"
                  type="number"
                  min={32}
                  max={4096}
                  value={maxTokens}
                  onChange={(e) => setMaxTokens(e.target.value)}
                />
              </div>
            </div>
          </div>

          <div className="settings-section range-field">
            <div className="range-field__head">
              <label className="label" htmlFor="ai-max-tags-limit">Tags shown in Tags view</label>
              <span className="chip chip--soft" aria-live="polite">
                {Number(maxTagsLimit) === 0 ? '0 (hidden)' : `${maxTagsLimit} ${Number(maxTagsLimit) === 1 ? 'tag' : 'tags'}`}
              </span>
            </div>
            <input
              id="ai-max-tags-limit"
              className="range-slider"
              type="range"
              min={0}
              max={100}
              step={1}
              value={maxTagsLimit}
              onChange={(e) => setMaxTagsLimit(Number(e.target.value))}
            />
            <div className="range-field__scale">
              <span>0</span>
              <span className="hint">Limits the Tags gallery to the top N most frequent key tags (0–100).</span>
              <span>100</span>
            </div>
          </div>

          <div className="settings-section">
            <div className="range-field__head">
              <label className="label" htmlFor="settings-tag-photo-limit"># of photos in each tag</label>
              <span className="chip chip--soft" aria-live="polite">
                {tagPhotoLimit === '' ? 50 : tagPhotoLimit} {Number(tagPhotoLimit) === 1 ? 'photo' : 'photos'}
              </span>
            </div>
            <input
              id="settings-tag-photo-limit"
              className="input"
              type="number"
              min={1}
              max={5000}
              step={1}
              style={{ maxWidth: 160 }}
              value={tagPhotoLimit}
              onChange={(e) => {
                const raw = e.target.value;
                const parsed = parseInt(raw, 10);
                if (Number.isNaN(parsed)) {
                  setTagPhotoLimit('');
                  return;
                }
                const resolved = lib.setTagPhotoLimit ? lib.setTagPhotoLimit(parsed) : parsed;
                setTagPhotoLimit(resolved);
              }}
              onBlur={() => {
                const resolved = lib.setTagPhotoLimit ? lib.setTagPhotoLimit(tagPhotoLimit) : 50;
                setTagPhotoLimit(resolved);
              }}
            />
            <span className="hint">Default: 50 photos shown when opening any tag (you can still click “Show all” inside a tag).</span>
          </div>

          {provider !== 'auto' ? (
            <div className="settings-section">
              <p className="label">Fallback providers (used automatically if primary is offline)</p>
              <div className="chips" style={{ flexWrap: 'wrap', marginTop: 8 }}>
                {providers
                  .filter((p) => p.id !== 'auto' && p.id !== provider)
                  .map((p) => {
                    const active = fallbacks.includes(p.id);
                    return (
                      <button
                        key={p.id}
                        type="button"
                        className="chip chip--soft"
                        aria-pressed={active}
                        onClick={() => toggleFallback(p.id)}
                      >
                        {active ? <Icon name="check" size={14} /> : null}
                        {p.label}
                      </button>
                    );
                  })}
              </div>
            </div>
          ) : null}

          <div className="settings-actions">
            <button
              type="button"
              className="btn btn--ghost"
              onClick={handleTest}
              disabled={testing}
            >
              <Icon name="sparkle" size={16} />
              {testing ? 'Testing…' : 'Test connection'}
            </button>
            <button
              type="submit"
              className="btn btn--red"
              disabled={saving}
            >
              {saving ? 'Saving…' : 'Save settings'}
            </button>
          </div>
        </form>
      )}
    </div>
  );
}
