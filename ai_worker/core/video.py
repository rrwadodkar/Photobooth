"""Memory highlight video renderer using OpenCV + ffmpeg.

Generates smooth 720p H.264 MP4 reels with Ken Burns pan/zoom motion,
blurred-backdrop aspect fitting for portrait/landscape photos, crossfade
transitions, theme color grading, and title overlays.
"""
from __future__ import annotations

import base64
import os
import shutil
import subprocess
import tempfile
from typing import Any, Iterator, List, Optional

import cv2
import numpy as np


THEME_CONFIG = {
    "warm": {"seconds_per_photo": 2.8, "warmth": (1.06, 1.01, 0.94)},
    "cinematic": {"seconds_per_photo": 3.2, "warmth": (0.96, 0.99, 1.05)},
    "upbeat": {"seconds_per_photo": 2.0, "warmth": (1.02, 1.02, 1.02)},
}


def _ease_smoothstep(t: float) -> float:
    t = max(0.0, min(1.0, float(t)))
    return t * t * (3.0 - 2.0 * t)


def _ease_motion(t: float) -> float:
    """Blend linear velocity with smoothstep so Ken Burns glides gently without freezing."""
    t = max(0.0, min(1.0, float(t)))
    return 0.35 * t + 0.65 * _ease_smoothstep(t)


def _prepare_canvas(img: np.ndarray, width: int, height: int) -> np.ndarray:
    """Fit img onto a (height, width) BGR canvas with a blurred ambient backdrop."""
    ih, iw = img.shape[:2]
    if ih <= 0 or iw <= 0:
        return np.zeros((height, width, 3), dtype=np.uint8)

    # 1. Cover-crop + heavy blur for ambient backdrop.
    cover_scale = max(width / iw, height / ih)
    cw, ch = max(width, int(round(iw * cover_scale))), max(height, int(round(ih * cover_scale)))
    bg_interp = cv2.INTER_AREA if cover_scale <= 1.0 else cv2.INTER_CUBIC
    bg_resized = cv2.resize(img, (cw, ch), interpolation=bg_interp)
    x0 = (cw - width) // 2
    y0 = (ch - height) // 2
    bg = bg_resized[y0 : y0 + height, x0 : x0 + width]
    bg = cv2.GaussianBlur(bg, (51, 51), 0)
    bg = (bg.astype(np.float32) * 0.45).astype(np.uint8)

    # 2. Contain-fit sharp foreground image.
    fit_scale = min(width / iw, height / ih)
    fw, fh = max(1, int(round(iw * fit_scale))), max(1, int(round(ih * fit_scale)))
    fg_interp = cv2.INTER_AREA if fit_scale <= 1.0 else cv2.INTER_CUBIC
    fg = cv2.resize(img, (fw, fh), interpolation=fg_interp)

    fx = (width - fw) // 2
    fy = (height - fh) // 2
    bg[fy : fy + fh, fx : fx + fw] = fg
    return bg


def _apply_theme(frame: np.ndarray, theme: str) -> np.ndarray:
    cfg = THEME_CONFIG.get(theme, THEME_CONFIG["warm"])
    b_mul, g_mul, r_mul = cfg["warmth"]
    if b_mul == 1.0 and g_mul == 1.0 and r_mul == 1.0:
        return frame
    out = frame.astype(np.float32)
    out[:, :, 0] *= b_mul
    out[:, :, 1] *= g_mul
    out[:, :, 2] *= r_mul
    return np.clip(out, 0, 255).astype(np.uint8)


def _ken_burns_frame(canvas: np.ndarray, progress: float, zoom_in: bool, pan_dir: int, width: int, height: int) -> np.ndarray:
    """Render one sub-pixel smooth Ken Burns frame from a pre-composited canvas."""
    eased = _ease_motion(progress)
    scale = (1.0 + 0.08 * eased) if zoom_in else (1.08 - 0.08 * eased)
    crop_w = width / scale
    crop_h = height / scale
    max_dx = max(0.0, width - crop_w)
    max_dy = max(0.0, height - crop_h)
    if pan_dir % 2 == 0:
        x0 = max_dx * eased
        y0 = max_dy * 0.5
    else:
        x0 = max_dx * (1.0 - eased)
        y0 = max_dy * eased * 0.6

    cx = x0 + crop_w * 0.5
    cy = y0 + crop_h * 0.5
    mat = np.array(
        [
            [scale, 0.0, width * 0.5 - cx * scale],
            [0.0, scale, height * 0.5 - cy * scale],
        ],
        dtype=np.float32,
    )
    return cv2.warpAffine(
        canvas,
        mat,
        (width, height),
        flags=cv2.INTER_CUBIC,
        borderMode=cv2.BORDER_REFLECT_101,
    )


def _draw_title_overlay(frame: np.ndarray, title: str, subtitle: str, alpha: float) -> np.ndarray:
    if alpha <= 0.02 or not title:
        return frame
    overlay = frame.copy()
    h, w = frame.shape[:2]
    cv2.rectangle(overlay, (0, h - 140), (w, h), (18, 16, 14), -1)
    blended = cv2.addWeighted(overlay, 0.55 * alpha, frame, 1.0 - 0.55 * alpha, 0)
    color = (248, 246, 242)
    sub_color = (210, 205, 198)
    cv2.putText(blended, title[:48], (44, h - 68), cv2.FONT_HERSHEY_SIMPLEX, 1.15, color, 2, cv2.LINE_AA)
    if subtitle:
        cv2.putText(blended, subtitle[:72], (44, h - 32), cv2.FONT_HERSHEY_SIMPLEX, 0.62, sub_color, 1, cv2.LINE_AA)
    return blended


def _render_clip_frame(
    canvas: np.ndarray,
    frame_idx: int,
    frames_per_clip: int,
    clip_idx: int,
    fps: int,
    width: int,
    height: int,
    title: str,
    subtitle: str,
) -> np.ndarray:
    p = frame_idx / max(1, frames_per_clip - 1)
    fr = _ken_burns_frame(canvas, p, clip_idx % 2 == 0, clip_idx, width, height)
    if clip_idx == 0 and title:
        fade_in_frames = max(1, int(round(fps * 0.45)))
        fade_out_frames = max(1, int(round(fps * 0.55)))
        fade = _ease_smoothstep(frame_idx / fade_in_frames)
        if frame_idx > frames_per_clip - fade_out_frames:
            fade = min(fade, _ease_smoothstep((frames_per_clip - frame_idx) / fade_out_frames))
        fr = _draw_title_overlay(fr, title, subtitle, fade)
    return fr


def _iter_timeline_frames(
    canvases: List[np.ndarray],
    frames_per_clip: int,
    trans_frames: int,
    fps: int,
    width: int,
    height: int,
    title: str,
    subtitle: str,
) -> Iterator[np.ndarray]:
    """Stream video frames clip-by-clip with smoothstep crossfades to keep memory bounded."""
    num_clips = len(canvases)
    prev_tail: List[np.ndarray] = []

    for idx, canvas in enumerate(canvases):
        is_last = idx == num_clips - 1
        head_end = trans_frames if (idx > 0 and trans_frames > 0) else 0
        tail_start = frames_per_clip if is_last or trans_frames == 0 else frames_per_clip - trans_frames
        new_tail: List[np.ndarray] = []

        for f in range(frames_per_clip):
            fr = _render_clip_frame(canvas, f, frames_per_clip, idx, fps, width, height, title, subtitle)
            if f < head_end:
                alpha = _ease_smoothstep((f + 1) / (trans_frames + 1))
                yield cv2.addWeighted(prev_tail[f], 1.0 - alpha, fr, alpha, 0)
            elif f >= tail_start:
                new_tail.append(fr)
            else:
                yield fr

        prev_tail = new_tail


def render_memory_video(
    images: List[bytes],
    title: str = "",
    subtitle: str = "",
    theme: str = "warm",
    seconds_per_photo: Optional[float] = None,
    fps: int = 30,
    width: int = 1280,
    height: int = 720,
) -> dict[str, Any]:
    """Render a smooth MP4 memory video from raw image bytes and return base64 + stats."""
    canvases: List[np.ndarray] = []
    for raw in images:
        if not raw:
            continue
        arr = np.frombuffer(raw, dtype=np.uint8)
        img = cv2.imdecode(arr, cv2.IMREAD_COLOR)
        if img is None:
            continue
        canvas = _prepare_canvas(img, width, height)
        canvas = _apply_theme(canvas, theme)
        canvases.append(canvas)

    if not canvases:
        raise ValueError("no valid images provided for memory video")

    theme_cfg = THEME_CONFIG.get(theme, THEME_CONFIG["warm"])
    sec = float(seconds_per_photo) if seconds_per_photo and seconds_per_photo > 0.5 else theme_cfg["seconds_per_photo"]
    frames_per_clip = max(int(round(sec * fps)), fps)
    trans_frames = min(int(round(0.75 * fps)), frames_per_clip // 3) if len(canvases) > 1 else 0

    frames = _iter_timeline_frames(canvases, frames_per_clip, trans_frames, fps, width, height, title, subtitle)
    frame_count = 0

    with tempfile.NamedTemporaryFile(suffix=".mp4", delete=False) as tmp:
        out_path = tmp.name

    try:
        ffmpeg_bin = shutil.which("ffmpeg")
        if ffmpeg_bin:
            cmd = [
                ffmpeg_bin,
                "-y",
                "-f", "rawvideo",
                "-vcodec", "rawvideo",
                "-pix_fmt", "bgr24",
                "-s", f"{width}x{height}",
                "-r", str(fps),
                "-i", "-",
                "-c:v", "libx264",
                "-preset", "fast",
                "-crf", "20",
                "-r", str(fps),
                "-g", str(fps * 2),
                "-pix_fmt", "yuv420p",
                "-movflags", "+faststart",
                out_path,
            ]
            with subprocess.Popen(cmd, stdin=subprocess.PIPE, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE) as proc:
                assert proc.stdin is not None
                for fr in frames:
                    proc.stdin.write(fr.tobytes())
                    frame_count += 1
                proc.stdin.close()
                _err = proc.stderr.read() if proc.stderr else b""
                rc = proc.wait()
                if rc != 0:
                    raise RuntimeError(f"ffmpeg failed ({rc}): {_err.decode('utf-8', 'ignore')[:300]}")
        else:
            fourcc = cv2.VideoWriter_fourcc(*"mp4v")
            writer = cv2.VideoWriter(out_path, fourcc, float(fps), (width, height))
            if not writer.isOpened():
                raise RuntimeError("failed to initialize OpenCV VideoWriter")
            for fr in frames:
                writer.write(fr)
                frame_count += 1
            writer.release()

        with open(out_path, "rb") as vf:
            video_bytes = vf.read()
    finally:
        if os.path.exists(out_path):
            os.remove(out_path)

    return {
        "video_b64": base64.b64encode(video_bytes).decode("utf-8"),
        "duration_seconds": round(frame_count / float(fps), 2),
        "frame_count": frame_count,
        "width": width,
        "height": height,
        "format": "mp4",
    }
