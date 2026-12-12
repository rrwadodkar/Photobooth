from typing import Any, List, Optional

from core.models import ModelManager

_model_manager: ModelManager | None = None


def _get_model_manager() -> ModelManager:
    global _model_manager
    if _model_manager is None:
        _model_manager = ModelManager()
    return _model_manager


def process_task(
    task_type: str,
    image_bytes: bytes = b"",
    provider: Optional[str] = None,
    model: Optional[str] = None,
    config: Optional[dict[str, Any]] = None,
    images: Optional[List[bytes]] = None,
    video_options: Optional[dict[str, Any]] = None,
) -> dict[str, Any]:
    """Process a single AI or media task."""
    try:
        if task_type == "detect_faces":
            from core.faces import detect_faces as _detect

            return {"status": "completed", **_detect(image_bytes)}

        if task_type == "generate_video":
            from core.video import render_memory_video

            opts = video_options or {}
            res = render_memory_video(
                images=images or ([image_bytes] if image_bytes else []),
                title=str(opts.get("title") or ""),
                subtitle=str(opts.get("subtitle") or ""),
                theme=str(opts.get("theme") or "warm"),
                seconds_per_photo=opts.get("seconds_per_photo"),
            )
            return {"status": "completed", "video": res}

        model_mgr = _get_model_manager()
        if task_type == "scene":
            result = model_mgr.get_scene_description(image_bytes, provider=provider, model=model, config=config)
            return {"status": "completed", "scene": result}
        if task_type == "faces":
            result = model_mgr.get_faces(image_bytes, provider=provider, model=model, config=config)
            return {"status": "completed", "faces": result}
        return {
            "status": "error",
            "message": f"Unknown task_type: {task_type!r}",
        }
    except Exception as exc:
        return {"status": "error", "message": str(exc)}
