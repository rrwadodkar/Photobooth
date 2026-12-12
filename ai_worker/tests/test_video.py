import base64
import unittest

import cv2
import numpy as np

from core.video import _iter_timeline_frames, _ken_burns_frame, render_memory_video
from tasks.worker import process_task


def _make_jpeg(bgr_color) -> bytes:
    img = np.full((240, 320, 3), bgr_color, dtype=np.uint8)
    ok, buf = cv2.imencode(".jpg", img)
    assert ok
    return buf.tobytes()


def _make_gradient_canvas(width: int = 320, height: int = 180) -> np.ndarray:
    xs = np.linspace(0, 255, width, dtype=np.float32)
    ys = np.linspace(0, 255, height, dtype=np.float32)
    xv, yv = np.meshgrid(xs, ys)
    canvas = np.stack([xv, yv, 255.0 - xv], axis=-1)
    return canvas.astype(np.uint8)


class MemoryVideoTests(unittest.TestCase):
    def test_ken_burns_subpixel_smoothness(self):
        canvas = _make_gradient_canvas(320, 180)
        # Adjacent small progress deltas must yield distinct smooth sub-pixel shifts
        # rather than plateauing on integer crop boundaries.
        f0 = _ken_burns_frame(canvas, 0.200, True, 0, 320, 180)
        f1 = _ken_burns_frame(canvas, 0.205, True, 0, 320, 180)
        f2 = _ken_burns_frame(canvas, 0.210, True, 0, 320, 180)

        diff_01 = float(np.mean(np.abs(f1.astype(np.float32) - f0.astype(np.float32))))
        diff_12 = float(np.mean(np.abs(f2.astype(np.float32) - f1.astype(np.float32))))
        self.assertGreater(diff_01, 0.01)
        self.assertGreater(diff_12, 0.01)
        self.assertLess(diff_01, 2.0)

    def test_crossfade_timeline_monotonic_and_bounded(self):
        c0 = np.full((180, 320, 3), (20, 20, 220), dtype=np.uint8)
        c1 = np.full((180, 320, 3), (220, 20, 20), dtype=np.uint8)
        frames = list(_iter_timeline_frames([c0, c1], frames_per_clip=30, trans_frames=10, fps=30, width=320, height=180, title="", subtitle=""))
        self.assertEqual(len(frames), 50)

        # During the crossfade (indices 20..29), blue channel ramps up monotonically.
        fade_blues = [float(frames[i][90, 160, 0]) for i in range(19, 31)]
        for prev, nxt in zip(fade_blues, fade_blues[1:]):
            self.assertLessEqual(prev, nxt)
        self.assertGreater(fade_blues[-1] - fade_blues[0], 150.0)

    def test_render_memory_video_and_worker_task(self):
        img1 = _make_jpeg((40, 120, 220))
        img2 = _make_jpeg((180, 90, 60))

        out = render_memory_video(
            images=[img1, img2],
            title="Summer Trip",
            subtitle="2 photos",
            theme="warm",
            seconds_per_photo=1.0,
            fps=12,
            width=640,
            height=360,
        )
        self.assertEqual(out["format"], "mp4")
        self.assertGreater(out["duration_seconds"], 1.0)
        mp4 = base64.b64decode(out["video_b64"])
        self.assertGreater(len(mp4), 1000)
        self.assertIn(b"ftyp", mp4[:32])

        task_res = process_task(
            "generate_video",
            images=[img1, img2],
            video_options={"title": "Test", "theme": "upbeat", "seconds_per_photo": 1.0},
        )
        self.assertEqual(task_res["status"], "completed")
        self.assertIn("video_b64", task_res["video"])
        self.assertEqual(task_res["video"]["width"], 1280)
        self.assertEqual(task_res["video"]["height"], 720)


if __name__ == "__main__":
    unittest.main()
