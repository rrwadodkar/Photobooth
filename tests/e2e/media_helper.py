"""Media generation helpers for Playwright E2E tests.

Provides:
- Unique portrait JPEGs cloned from .testimg/*.jpg with an injected JPEG COM marker
  so every test run has distinct SHA-256 hashes while preserving crisp faces for
  YuNet+SFace detection and Memory Video rendering.
- Synthesized JPEGs containing valid little-endian EXIF APP1 segments (Camera
  Make/Model, DateTimeOriginal, and GPS Latitude/Longitude) for testing EXIF
  extraction, Timeline month grouping, Lightbox details, and Places map cards.
"""
from __future__ import annotations

import os
import struct
import uuid
from pathlib import Path
from typing import Tuple

import cv2
import numpy as np

ROOT_DIR = Path(__file__).resolve().parents[2]
TESTIMG_DIR = ROOT_DIR / ".testimg"


def clone_jpeg_with_tag(src_path: Path, dst_path: Path, tag: str | None = None) -> Path:
    """Copy a baseline JPEG injecting a tiny COM segment right after SOI (FF D8)."""
    data = src_path.read_bytes()
    if not data.startswith(b"\xff\xd8"):
        raise ValueError(f"{src_path} is not a valid JPEG")
    marker_text = (tag or uuid.uuid4().hex).encode("utf-8")
    com_seg = b"\xff\xfe" + struct.pack(">H", len(marker_text) + 2) + marker_text
    dst_path.parent.mkdir(parents=True, exist_ok=True)
    dst_path.write_bytes(b"\xff\xd8" + com_seg + data[2:])
    return dst_path


def build_exif_app1(
    *,
    make: str = "Leica Camera AG",
    model: str = "Q3",
    taken_at: str = "2025:06:15 14:30:00",
    lat: float | None = 48.8566,
    lng: float | None = 2.3522,
) -> bytes:
    """Build a valid JPEG APP1 (FF E1) segment matching Go exif.ExtractMetadata."""
    # Little-endian TIFF header ("II", 42, IFD0 offset = 8)
    tiff = bytearray(b"II*\x00\x08\x00\x00\x00")

    def pad_even(buf: bytearray) -> None:
        if len(buf) % 2 == 1:
            buf.append(0)

    def rational(val: float) -> Tuple[int, int]:
        num = int(round(abs(val) * 10000))
        return num, 10000

    def dms_rationals(deg_float: float):
        v = abs(deg_float)
        d = int(v)
        m_float = (v - d) * 60.0
        m = int(m_float)
        s = (m_float - m) * 60.0
        return (d, 1), (m, 1), rational(s)

    # IFD0 entries: Make (0x010F), Model (0x0110), ExifIFD (0x8769), GPSInfo (0x8825)
    ifd0_count = 4 if (lat is not None and lng is not None) else 3
    ifd0_offset = 8
    ifd0_size = 2 + ifd0_count * 12 + 4
    exif_ifd_offset = ifd0_offset + ifd0_size
    exif_count = 1  # DateTimeOriginal (0x9003)
    exif_ifd_size = 2 + exif_count * 12 + 4
    gps_ifd_offset = exif_ifd_offset + exif_ifd_size if ifd0_count == 4 else 0
    gps_count = 4 if ifd0_count == 4 else 0
    gps_ifd_size = (2 + gps_count * 12 + 4) if gps_count else 0

    data_cursor = ifd0_offset + ifd0_size + exif_ifd_size + gps_ifd_size
    extra_data = bytearray()

    def alloc_ascii(text: str) -> Tuple[int, int]:
        raw = text.encode("ascii") + b"\x00"
        count = len(raw)
        if count <= 4:
            val_bytes = raw.ljust(4, b"\x00")
            return count, struct.unpack("<I", val_bytes)[0]
        off = data_cursor + len(extra_data)
        extra_data.extend(raw)
        pad_even(extra_data)
        return count, off

    def alloc_rationals3(items) -> int:
        off = data_cursor + len(extra_data)
        for num, den in items:
            extra_data.extend(struct.pack("<II", num, den))
        return off

    def entry(tag: int, ftype: int, count: int, val_or_off: int) -> bytes:
        return struct.pack("<HHII", tag, ftype, count, val_or_off)

    make_cnt, make_val = alloc_ascii(make)
    model_cnt, model_val = alloc_ascii(model)
    dt_cnt, dt_val = alloc_ascii(taken_at)

    # IFD0
    tiff.extend(struct.pack("<H", ifd0_count))
    tiff.extend(entry(0x010F, 2, make_cnt, make_val))
    tiff.extend(entry(0x0110, 2, model_cnt, model_val))
    tiff.extend(entry(0x8769, 4, 1, exif_ifd_offset))
    if gps_ifd_offset:
        tiff.extend(entry(0x8825, 4, 1, gps_ifd_offset))
    tiff.extend(struct.pack("<I", 0))  # Next IFD0 = 0

    # Exif IFD
    tiff.extend(struct.pack("<H", exif_count))
    tiff.extend(entry(0x9003, 2, dt_cnt, dt_val))
    tiff.extend(struct.pack("<I", 0))

    # GPS IFD
    if gps_ifd_offset:
        lat_ref = b"N\x00\x00\x00" if lat >= 0 else b"S\x00\x00\x00"
        lng_ref = b"E\x00\x00\x00" if lng >= 0 else b"W\x00\x00\x00"
        lat_off = alloc_rationals3(dms_rationals(lat))
        lng_off = alloc_rationals3(dms_rationals(lng))
        tiff.extend(struct.pack("<H", gps_count))
        tiff.extend(entry(0x0001, 2, 2, struct.unpack("<I", lat_ref)[0]))
        tiff.extend(entry(0x0002, 5, 3, lat_off))
        tiff.extend(entry(0x0003, 2, 2, struct.unpack("<I", lng_ref)[0]))
        tiff.extend(entry(0x0004, 5, 3, lng_off))
        tiff.extend(struct.pack("<I", 0))

    tiff.extend(extra_data)
    payload = b"Exif\x00\x00" + bytes(tiff)
    return b"\xff\xe1" + struct.pack(">H", len(payload) + 2) + payload


def create_synthetic_gps_jpeg(
    dst_path: Path,
    *,
    color_bgr: Tuple[int, int, int] = (70, 140, 210),
    label: str = "Paris",
    lat: float = 48.8566,
    lng: float = 2.3522,
    taken_at: str = "2025:06:15 14:30:00",
    seed: str | None = None,
) -> Path:
    """Create a rich gradient JPEG with embedded EXIF GPS & DateTimeOriginal."""
    img = np.zeros((480, 640, 3), dtype=np.uint8)
    for y in range(480):
        alpha = y / 480.0
        img[y, :, 0] = int(color_bgr[0] * (1 - alpha * 0.4))
        img[y, :, 1] = int(color_bgr[1] * (0.6 + alpha * 0.4))
        img[y, :, 2] = int(color_bgr[2] * (0.7 + alpha * 0.3))
    cv2.putText(img, label, (40, 240), cv2.FONT_HERSHEY_SIMPLEX, 1.8, (255, 255, 255), 3, cv2.LINE_AA)
    cv2.putText(img, seed or uuid.uuid4().hex[:8], (42, 300), cv2.FONT_HERSHEY_SIMPLEX, 0.8, (235, 235, 235), 2, cv2.LINE_AA)

    ok, encoded = cv2.imencode(".jpg", img, [int(cv2.IMWRITE_JPEG_QUALITY), 90])
    if not ok:
        raise RuntimeError("cv2.imencode failed")
    jpg = encoded.tobytes()
    assert jpg.startswith(b"\xff\xd8")

    app1 = build_exif_app1(taken_at=taken_at, lat=lat, lng=lng)
    dst_path.parent.mkdir(parents=True, exist_ok=True)
    dst_path.write_bytes(b"\xff\xd8" + app1 + jpg[2:])
    return dst_path


def prepare_e2e_fixtures(work_dir: Path) -> dict[str, Path]:
    """Generate a deterministic-per-run set of test JPEGs in work_dir."""
    run_id = uuid.uuid4().hex[:8]
    out: dict[str, Path] = {}

    for key, src_name in [
        ("lena_1", "lena.jpg"),
        ("lena_2", "lena2.jpg"),
        ("messi_1", "messi.jpg"),
        ("messi_2", "messi2.jpg"),
        ("messi_3", "messi3.jpg"),
    ]:
        src = TESTIMG_DIR / src_name
        dst = work_dir / f"{run_id}_{key}.jpg"
        if src.exists():
            clone_jpeg_with_tag(src, dst, tag=f"{run_id}-{key}")
        else:
            create_synthetic_gps_jpeg(dst, label=key, seed=f"{run_id}-{key}")
        out[key] = dst

    # Exact duplicate of lena_1 for testing 409 SHA-256 deduplication in UI upload.
    dup_dst = work_dir / f"{run_id}_lena_dup.jpg"
    dup_dst.write_bytes(out["lena_1"].read_bytes())
    out["lena_dup"] = dup_dst

    # Photos with real EXIF GPS + DateTimeOriginal for Places & Timeline tests.
    out["gps_paris"] = create_synthetic_gps_jpeg(
        work_dir / f"{run_id}_paris.jpg",
        color_bgr=(180, 120, 60),
        label="Paris Sunset",
        lat=48.8566,
        lng=2.3522,
        taken_at="2025:06:15 14:30:00",
        seed=f"paris-{run_id}",
    )
    out["gps_tokyo"] = create_synthetic_gps_jpeg(
        work_dir / f"{run_id}_tokyo.jpg",
        color_bgr=(70, 90, 200),
        label="Tokyo Night",
        lat=35.6762,
        lng=139.6503,
        taken_at="2025:08:20 20:15:00",
        seed=f"tokyo-{run_id}",
    )
    return out
