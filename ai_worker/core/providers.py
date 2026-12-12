"""Pluggable local & OpenAI-compatible vision inference backends.

Supports:
  - Ollama (native `/api/generate` or OpenAI-compatible `/v1/chat/completions`)
  - LM Studio (`/v1/chat/completions`, default http://host.docker.internal:1234/v1)
  - llama.cpp server (`/v1/chat/completions`, default http://host.docker.internal:8081/v1)
  - vLLM / LocalAI / Jan / KoboldCpp / any OpenAI-compatible vision endpoint
  - Multi-backend fallback (`INFERENCE_FALLBACK_PROVIDERS` or `INFERENCE_ENDPOINTS`)
  - `INFERENCE_PROVIDER=auto` probing configured local servers
"""
from __future__ import annotations

import base64
import ipaddress
import json
import os
import socket
from dataclasses import dataclass
from typing import Any, List, Optional
from urllib.parse import urlparse

import cv2
import numpy as np
import requests


_BLOCKED_INFRA_HOSTS = {"vault", "redis", "db", "postgres", "migrate", "api", "frontend"}


def _is_blocked_ip(ip_str: str) -> bool:
    try:
        ip = ipaddress.ip_address(ip_str)
    except ValueError:
        return True
    if ip.is_unspecified or ip.is_link_local or ip.is_multicast:
        return True
    if str(ip).lower() == "fd00:ec2::254":
        return True
    return False


def _validate_inference_url(raw_url: str) -> None:
    parsed = urlparse((raw_url or "").strip())
    if parsed.scheme not in ("http", "https"):
        raise InferenceError("Inference base_url must use http:// or https://")
    if parsed.username or parsed.password:
        raise InferenceError("Inference base_url must not embed credentials")
    host = (parsed.hostname or "").strip().rstrip(".").lower()
    if not host:
        raise InferenceError("Inference base_url host cannot be empty")
    if host in _BLOCKED_INFRA_HOSTS:
        raise InferenceError(f"Inference base_url host '{host}' is restricted")
    try:
        ipaddress.ip_address(host)
        if _is_blocked_ip(host):
            raise InferenceError(f"Inference base_url IP '{host}' is restricted")
        return
    except ValueError:
        pass
    try:
        infos = socket.getaddrinfo(host, None)
        for info in infos:
            if _is_blocked_ip(info[4][0]):
                raise InferenceError(f"Inference base_url resolved to restricted IP '{info[4][0]}'")
    except socket.gaierror:
        pass


class InferenceError(Exception):
    """Raised when one or more inference backends fail to produce a response."""


DEFAULT_BASE_URLS = {
    "ollama": "http://host.docker.internal:11434",
    "lmstudio": "http://host.docker.internal:1234/v1",
    "llamacpp": "http://host.docker.internal:8081/v1",
    "vllm": "http://host.docker.internal:8000/v1",
    "localai": "http://host.docker.internal:8080/v1",
    "openai": "http://host.docker.internal:1234/v1",
    "openai_compatible": "http://host.docker.internal:1234/v1",
}

PROVIDER_ALIASES = {
    "ollama": "ollama",
    "lmstudio": "lmstudio",
    "lm_studio": "lmstudio",
    "lm-studio": "lmstudio",
    "llamacpp": "llamacpp",
    "llama_cpp": "llamacpp",
    "llama-cpp": "llamacpp",
    "llama.cpp": "llamacpp",
    "llama-server": "llamacpp",
    "vllm": "vllm",
    "localai": "localai",
    "jan": "openai_compatible",
    "koboldcpp": "openai_compatible",
    "openai": "openai_compatible",
    "openai_compatible": "openai_compatible",
    "openai-compatible": "openai_compatible",
    "custom": "openai_compatible",
    "auto": "auto",
}


def normalize_provider(name: str) -> str:
    key = (name or "ollama").strip().lower()
    return PROVIDER_ALIASES.get(key, "openai_compatible")


def sniff_mime(image_bytes: bytes) -> str:
    if image_bytes.startswith(b"\xff\xd8\xff"):
        return "image/jpeg"
    if image_bytes.startswith(b"\x89PNG\r\n\x1a\n"):
        return "image/png"
    if image_bytes.startswith(b"RIFF") and image_bytes[8:12] == b"WEBP":
        return "image/webp"
    if image_bytes.startswith(b"GIF8"):
        return "image/gif"
    return "image/jpeg"


def _openai_chat_url(base_url: str) -> str:
    clean = base_url.rstrip("/")
    if clean.endswith("/chat/completions"):
        return clean
    if clean.endswith("/v1"):
        return f"{clean}/chat/completions"
    return f"{clean}/v1/chat/completions"


def _openai_models_url(base_url: str) -> str:
    clean = base_url.rstrip("/")
    if clean.endswith("/chat/completions"):
        clean = clean[: -len("/chat/completions")]
    if clean.endswith("/v1"):
        return f"{clean}/models"
    return f"{clean}/v1/models"


@dataclass
class BackendConfig:
    provider: str
    base_url: str
    model: str
    api_key: str = ""
    timeout: int = 180
    max_tokens: int = 256

    def label(self) -> str:
        return f"{self.provider}:{self.model} @ {self.base_url}"


def _resolve_openai_model(base_url: str, api_key: str, timeout: int) -> str:
    """Query `/v1/models` when model is 'auto' so LM Studio / llama.cpp work out of the box."""
    _validate_inference_url(base_url)
    headers = {}
    if api_key:
        headers["Authorization"] = f"Bearer {api_key}"
    try:
        resp = requests.get(
            _openai_models_url(base_url),
            headers=headers,
            timeout=min(timeout, 10),
            allow_redirects=False,
        )
        resp.raise_for_status()
        data = resp.json()
        items = data.get("data") or []
        if isinstance(items, list) and items:
            first = items[0]
            if isinstance(first, dict) and first.get("id"):
                return str(first["id"])
    except Exception:
        pass
    return "default"


def _build_backend(
    provider: str,
    base_url: Optional[str] = None,
    model: Optional[str] = None,
    api_key: Optional[str] = None,
    timeout: Optional[int] = None,
    max_tokens: Optional[int] = None,
) -> BackendConfig:
    norm = normalize_provider(provider)
    env_timeout = int(os.getenv("INFERENCE_TIMEOUT", os.getenv("OLLAMA_TIMEOUT", "180")))
    env_tokens = int(os.getenv("INFERENCE_MAX_TOKENS", "256"))

    if norm == "ollama":
        resolved_url = (base_url or os.getenv("INFERENCE_BASE_URL") or os.getenv("OLLAMA_HOST") or DEFAULT_BASE_URLS["ollama"]).rstrip("/")
        resolved_model = model or os.getenv("INFERENCE_MODEL") or os.getenv("OLLAMA_MODEL") or "llava:7b"
    elif norm == "lmstudio":
        resolved_url = (base_url or os.getenv("LMSTUDIO_HOST") or os.getenv("INFERENCE_BASE_URL") or DEFAULT_BASE_URLS["lmstudio"]).rstrip("/")
        resolved_model = model or os.getenv("LMSTUDIO_MODEL") or os.getenv("INFERENCE_MODEL") or "auto"
    elif norm == "llamacpp":
        resolved_url = (base_url or os.getenv("LLAMACPP_HOST") or os.getenv("INFERENCE_BASE_URL") or DEFAULT_BASE_URLS["llamacpp"]).rstrip("/")
        resolved_model = model or os.getenv("LLAMACPP_MODEL") or os.getenv("INFERENCE_MODEL") or "auto"
    else:
        resolved_url = (
            base_url
            or os.getenv("INFERENCE_BASE_URL")
            or os.getenv("OPENAI_BASE_URL")
            or DEFAULT_BASE_URLS.get(norm, DEFAULT_BASE_URLS["openai_compatible"])
        ).rstrip("/")
        resolved_model = model or os.getenv("INFERENCE_MODEL") or os.getenv("OPENAI_MODEL") or "auto"

    resolved_key = api_key if api_key is not None else os.getenv("INFERENCE_API_KEY", os.getenv("OPENAI_API_KEY", ""))
    return BackendConfig(
        provider=norm,
        base_url=resolved_url,
        model=resolved_model,
        api_key=resolved_key,
        timeout=timeout or env_timeout,
        max_tokens=max_tokens or env_tokens,
    )


def load_backends_from_env() -> List[BackendConfig]:
    """Build ordered list of primary + fallback inference backends from environment variables."""
    raw_endpoints = os.getenv("INFERENCE_ENDPOINTS", "").strip()
    if raw_endpoints:
        try:
            parsed = json.loads(raw_endpoints)
            if isinstance(parsed, list):
                out: List[BackendConfig] = []
                for item in parsed:
                    if not isinstance(item, dict):
                        continue
                    out.append(
                        _build_backend(
                            provider=str(item.get("provider", "openai_compatible")),
                            base_url=item.get("base_url"),
                            model=item.get("model"),
                            api_key=item.get("api_key"),
                            timeout=item.get("timeout"),
                            max_tokens=item.get("max_tokens"),
                        )
                    )
                if out:
                    return out
        except ValueError as exc:
            print(f"Warning: invalid INFERENCE_ENDPOINTS JSON ({exc}); falling back to env vars")

    primary_raw = os.getenv("INFERENCE_PROVIDER", "ollama")
    primary = normalize_provider(primary_raw)

    if primary == "auto":
        candidates: List[BackendConfig] = []
        if os.getenv("OLLAMA_HOST") or not (os.getenv("LMSTUDIO_HOST") or os.getenv("LLAMACPP_HOST") or os.getenv("INFERENCE_BASE_URL") or os.getenv("OPENAI_BASE_URL")):
            candidates.append(_build_backend("ollama"))
        if os.getenv("LMSTUDIO_HOST"):
            candidates.append(_build_backend("lmstudio"))
        if os.getenv("LLAMACPP_HOST"):
            candidates.append(_build_backend("llamacpp"))
        if os.getenv("INFERENCE_BASE_URL") or os.getenv("OPENAI_BASE_URL"):
            candidates.append(_build_backend("openai_compatible"))
        # If only auto was set without explicit hosts, try standard local defaults.
        if len(candidates) <= 1 and not os.getenv("OLLAMA_HOST"):
            candidates.extend([_build_backend("lmstudio"), _build_backend("llamacpp")])
        return candidates

    backends = [_build_backend(primary)]
    fallbacks_raw = os.getenv("INFERENCE_FALLBACK_PROVIDERS", "").strip()
    if fallbacks_raw:
        for part in fallbacks_raw.split(","):
            p = normalize_provider(part)
            if p and p != "auto" and p != primary:
                backends.append(_build_backend(p))
    return backends


def _shrink_image_for_vision(image_bytes: bytes, max_edge: int = 1024) -> bytes:
    """Downscale huge camera photos before vision inference; pass through small/test bytes untouched."""
    if len(image_bytes) < 250_000:
        return image_bytes
    try:
        arr = np.frombuffer(image_bytes, dtype=np.uint8)
        img = cv2.imdecode(arr, cv2.IMREAD_COLOR)
        if img is None:
            return image_bytes
        h, w = img.shape[:2]
        if max(h, w) <= max_edge:
            return image_bytes
        scale = max_edge / float(max(h, w))
        resized = cv2.resize(img, (max(1, int(round(w * scale))), max(1, int(round(h * scale)))), interpolation=cv2.INTER_AREA)
        ok, enc = cv2.imencode(".jpg", resized, [cv2.IMWRITE_JPEG_QUALITY, 85])
        return enc.tobytes() if ok else image_bytes
    except Exception:
        return image_bytes


def _call_ollama(cfg: BackendConfig, prompt: str, image_bytes: bytes) -> str:
    _validate_inference_url(cfg.base_url)
    b64 = base64.b64encode(_shrink_image_for_vision(image_bytes)).decode("utf-8")
    payload = {
        "model": cfg.model,
        "prompt": prompt,
        "images": [b64],
        "stream": False,
        "options": {"num_predict": cfg.max_tokens},
    }
    try:
        resp = requests.post(
            f"{cfg.base_url}/api/generate",
            json=payload,
            timeout=cfg.timeout,
            allow_redirects=False,
        )
        resp.raise_for_status()
        data = resp.json()
    except requests.RequestException as exc:
        raise InferenceError(f"Ollama request failed ({cfg.base_url}): {exc}") from exc
    except ValueError as exc:
        raise InferenceError(f"Ollama returned invalid JSON: {exc}") from exc

    text = (data.get("response") or "").strip()
    if not text:
        raise InferenceError("Ollama returned an empty response")
    return text


def _extract_openai_text(data: dict[str, Any]) -> str:
    choices = data.get("choices") or []
    if not choices or not isinstance(choices, list):
        return ""
    msg = choices[0].get("message") if isinstance(choices[0], dict) else None
    if not isinstance(msg, dict):
        return ""
    content = msg.get("content")
    if isinstance(content, str):
        return content.strip()
    if isinstance(content, list):
        parts = []
        for item in content:
            if isinstance(item, dict) and item.get("type") == "text" and item.get("text"):
                parts.append(str(item["text"]))
        return "\n".join(parts).strip()
    return ""


def _call_openai_compatible(cfg: BackendConfig, prompt: str, image_bytes: bytes) -> str:
    scaled = _shrink_image_for_vision(image_bytes)
    mime = sniff_mime(scaled)
    b64 = base64.b64encode(scaled).decode("utf-8")
    model = cfg.model
    if not model or model == "auto":
        model = _resolve_openai_model(cfg.base_url, cfg.api_key, cfg.timeout)

    headers = {"Content-Type": "application/json"}
    if cfg.api_key:
        headers["Authorization"] = f"Bearer {cfg.api_key}"

    extra_headers_raw = os.getenv("INFERENCE_EXTRA_HEADERS", "").strip()
    if extra_headers_raw:
        try:
            extra = json.loads(extra_headers_raw)
            if isinstance(extra, dict):
                for k, v in extra.items():
                    headers[str(k)] = str(v)
        except ValueError:
            pass

    payload = {
        "model": model,
        "messages": [
            {
                "role": "user",
                "content": [
                    {"type": "text", "text": prompt},
                    {"type": "image_url", "image_url": {"url": f"data:{mime};base64,{b64}"}},
                ],
            }
        ],
        "max_tokens": cfg.max_tokens,
        "stream": False,
    }

    _validate_inference_url(cfg.base_url)
    url = _openai_chat_url(cfg.base_url)
    try:
        resp = requests.post(
            url,
            headers=headers,
            json=payload,
            timeout=cfg.timeout,
            allow_redirects=False,
        )
        resp.raise_for_status()
        data = resp.json()
    except requests.RequestException as exc:
        raise InferenceError(f"{cfg.provider} request failed ({url}): {exc}") from exc
    except ValueError as exc:
        raise InferenceError(f"{cfg.provider} returned invalid JSON: {exc}") from exc

    text = _extract_openai_text(data)
    if not text:
        raise InferenceError(f"{cfg.provider} returned an empty response")
    return text


def build_backends_from_dict(cfg: dict[str, Any]) -> List[BackendConfig]:
    """Construct primary + fallback BackendConfig entries from a per-job config dict."""
    raw_provider = str(cfg.get("provider") or "ollama")
    primary = normalize_provider(raw_provider)
    timeout = cfg.get("timeout_seconds") or cfg.get("timeout")
    max_tokens = cfg.get("max_tokens")
    api_key = cfg.get("api_key")
    base_url = cfg.get("base_url") or None
    model = cfg.get("model") or None

    if primary == "auto":
        targets = [
            _build_backend("ollama", model=model, timeout=timeout, max_tokens=max_tokens, api_key=api_key),
            _build_backend("lmstudio", model=model, timeout=timeout, max_tokens=max_tokens, api_key=api_key),
            _build_backend("llamacpp", model=model, timeout=timeout, max_tokens=max_tokens, api_key=api_key),
        ]
        if base_url:
            targets.insert(0, _build_backend("openai_compatible", base_url=base_url, model=model, api_key=api_key, timeout=timeout, max_tokens=max_tokens))
        return targets

    targets = [
        _build_backend(
            primary,
            base_url=base_url,
            model=model,
            api_key=api_key,
            timeout=timeout,
            max_tokens=max_tokens,
        )
    ]
    fallbacks = cfg.get("fallback_providers") or []
    if isinstance(fallbacks, list):
        for part in fallbacks:
            p = normalize_provider(str(part))
            if p and p != "auto" and p != primary:
                targets.append(_build_backend(p, timeout=timeout, max_tokens=max_tokens, api_key=api_key))
    return targets


def generate_vision(
    prompt: str,
    image_bytes: bytes,
    backends: Optional[List[BackendConfig]] = None,
    provider_override: Optional[str] = None,
    model_override: Optional[str] = None,
    config_override: Optional[dict[str, Any]] = None,
) -> tuple[str, str]:
    """Run a vision prompt across configured backends with automatic fallback.

    Returns (generated_text, backend_label).
    """
    if isinstance(config_override, dict) and config_override:
        targets = build_backends_from_dict(config_override)
    elif provider_override:
        targets = [_build_backend(provider_override, model=model_override)]
    else:
        targets = list(backends) if backends is not None else load_backends_from_env()
        if model_override:
            targets = [
                BackendConfig(
                    provider=b.provider,
                    base_url=b.base_url,
                    model=model_override,
                    api_key=b.api_key,
                    timeout=b.timeout,
                    max_tokens=b.max_tokens,
                )
                for b in targets
            ]

    errors: List[str] = []
    for cfg in targets:
        try:
            if cfg.provider == "ollama" and not cfg.base_url.rstrip("/").endswith("/v1"):
                text = _call_ollama(cfg, prompt, image_bytes)
            else:
                text = _call_openai_compatible(cfg, prompt, image_bytes)
            return text, cfg.label()
        except InferenceError as exc:
            errors.append(str(exc))

    raise InferenceError("All vision inference backends failed: " + " | ".join(errors))
