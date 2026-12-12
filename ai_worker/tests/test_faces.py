"""Tests for YuNet + SFace face detection and alignment."""
import unittest
from pathlib import Path

import numpy as np

from core import faces

_TESTIMG = Path(__file__).resolve().parents[2] / ".testimg"


class FaceEmbeddingTests(unittest.TestCase):
    def test_landmarks_preserve_image_left_right_order(self) -> None:
        row = np.array([0, 0, 100, 100, 30, 40, 70, 40, 50, 60, 35, 80, 65, 80, 0.99], dtype=np.float32)
        pts = faces._landmarks(row)
        self.assertEqual(pts.shape, (5, 2))
        # Eye 0 must stay on the left (x=30) matching mouth 0 (x=35)
        self.assertLess(pts[0, 0], pts[1, 0])
        self.assertLess(pts[3, 0], pts[4, 0])

    @unittest.skipUnless((_TESTIMG / "lena.jpg").exists() and (_TESTIMG / "messi.jpg").exists(), "test portraits missing")
    def test_sface_separates_different_people_and_matches_same_person(self) -> None:
        lena = faces.detect_faces((_TESTIMG / "lena.jpg").read_bytes())["faces"]
        messi = faces.detect_faces((_TESTIMG / "messi.jpg").read_bytes())["faces"]
        messi_scaled = faces.detect_faces((_TESTIMG / "messi_scaled.jpg").read_bytes())["faces"]

        self.assertGreaterEqual(len(lena), 1)
        self.assertGreaterEqual(len(messi), 1)
        self.assertGreaterEqual(len(messi_scaled), 1)

        e_lena = np.array(lena[0]["emb"], dtype=np.float64)
        e_messi = np.array(messi[0]["emb"], dtype=np.float64)
        e_messi_s = np.array(messi_scaled[0]["emb"], dtype=np.float64)

        same_dist = float(np.linalg.norm(e_messi - e_messi_s))
        diff_dist = float(np.linalg.norm(e_lena - e_messi))

        self.assertLess(same_dist, 0.65)
        self.assertGreater(diff_dist, 1.05)


if __name__ == "__main__":
    unittest.main()
