"""Vision model manager supporting multiple local inference backends.

Supports Ollama, LM Studio, llama.cpp server, vLLM, LocalAI, and any
OpenAI-compatible vision endpoint (with automatic fallback chains).
"""
import json
import re
from typing import Optional

from core.providers import (
    BackendConfig,
    InferenceError,
    generate_vision,
    load_backends_from_env,
)

# Backwards-compatible alias for callers catching OllamaError.
OllamaError = InferenceError


def _generate(
    prompt: str,
    image_bytes: bytes,
    timeout: Optional[int] = None,
    provider: Optional[str] = None,
    model: Optional[str] = None,
    backends: Optional[list[BackendConfig]] = None,
    config: Optional[dict] = None,
) -> str:
    """Send an image + prompt to the configured inference backend(s)."""
    resolved = backends if backends is not None else load_backends_from_env()
    if timeout is not None:
        resolved = [
            BackendConfig(
                provider=b.provider,
                base_url=b.base_url,
                model=b.model,
                api_key=b.api_key,
                timeout=timeout,
                max_tokens=b.max_tokens,
            )
            for b in resolved
        ]
    text, _used = generate_vision(
        prompt,
        image_bytes,
        backends=resolved,
        provider_override=provider,
        model_override=model,
        config_override=config,
    )
    return text


class ModelManager:
    """Facade delegating scene and face analysis to pluggable local vision backends."""

    def __init__(self, backends: Optional[list[BackendConfig]] = None):
        self.backends = backends if backends is not None else load_backends_from_env()
        summary = ", ".join(b.label() for b in self.backends)
        print(f"Vision inference backends ready: {summary}", flush=True)

    def get_scene_description(
        self,
        image_bytes: bytes,
        provider: Optional[str] = None,
        model: Optional[str] = None,
        config: Optional[dict] = None,
    ) -> dict:
        """Describe the scene in the image and extract keyword tags."""
        prompt = (
            "First output a JSON block containing 3-5 short, broad key tags "
            "(1-2 words each; prefer reusable categories like celebration, tradition, wedding, "
            "family, group, portrait, traditional attire, performance, food, decor, indoor, outdoor, "
            "travel, nature, beach, sunset, city, pet, meme, screenshot, receipt, document; "
            "use meme/screenshot/receipt/document whenever the image is a meme, chat/app screenshot, "
            "receipt, scanned document, flyer, or text graphic; avoid near-duplicates or camera/lighting words), "
            "followed by a concise 1-2 sentence description of the scene. "
            'Example:\n```json\n{"tags": ["celebration", "family", "indoor"]}\n```\n'
            "A family celebrating indoors together."
        )
        text = _generate(prompt, image_bytes, provider=provider, model=model, backends=self.backends, config=config)

        tags = []
        description = text
        try:
            match = re.search(r'(?:```(?:json)?\s*)?(\{[^{}]*"tags"\s*:\s*\[.*?\]\s*[^{}]*\})(?:\s*```)?', text, re.DOTALL)
            if not match:
                match = re.search(r'(?:```(?:json)?\s*)?(\{.*"tags".*\})(?:\s*```)?', text, re.DOTALL)
            if match:
                tag_json = json.loads(match.group(1))
                parsed_tags = tag_json.get("tags", [])
                if isinstance(parsed_tags, list):
                    tags = [str(t).strip() for t in parsed_tags if str(t).strip()]
                description = (text[:match.start()] + text[match.end():]).strip()
            else:
                tag_line = re.search(r'(?im)^\s*(?:keywords|tags)\s*:\s*(.+)$', text)
                if tag_line:
                    tags = [t.strip(" \"'#.") for t in tag_line.group(1).split(",") if t.strip(" \"'#.")]
                    description = (text[:tag_line.start()] + text[tag_line.end():]).strip()
        except Exception as e:
            print(f"Warning: Failed to parse tags from vision response: {e}")

        return {"description": description or text, "tags": tags}

    def get_faces(
        self,
        image_bytes: bytes,
        provider: Optional[str] = None,
        model: Optional[str] = None,
        config: Optional[dict] = None,
    ) -> dict:
        """Describe the people/faces visible in the image."""
        prompt = (
            "Analyze the faces/people in this image. State how many distinct "
            "people are visible and describe each one generally (e.g. approximate "
            "age range, gender presentation, facial hair, glasses, expression). "
            "If no people are visible, say so explicitly. Do not invent "
            "coordinates or embeddings."
        )
        text = _generate(prompt, image_bytes, provider=provider, model=model, backends=self.backends, config=config)
        return {"description": text}
