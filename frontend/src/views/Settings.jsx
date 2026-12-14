import { useEffect, useState } from 'react';
import {
  backfillMetadata,
  fetchAISettings,
  fetchLibrarySettings,
  scanLibrary,
  testAIConnection,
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
