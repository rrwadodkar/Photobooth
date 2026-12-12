"""OpenCV YuNet (detect) + SFace (recognise) face pipeline.

Returns, for every detected face, a normalized box (x, y, w, h in 0..1 relative
to the image) plus a 128-d L2-normalized embedding. The API matches these
embeddings against per-person reference faces to auto-identify; embeddings are
also harvested from manual tags to grow the reference library over time.

Models live in ``models/`` next to the ``core`` package:
  - face_detection_yunet_2023mar.onnx      (detector)
  - face_recognition_sface_2021dec.onnx    (recogniser)

We run the SFace ONNX graph via cv2.dnn with an explicit 5-point similarity
alignment (the canonical OpenCV template), which gives the cleanest
same/different-person separation. We deliberately do not rely on
cv2.face.FaceRecognizerSFace because that class is not present in every
OpenCV build.
"""
import os
from typing import Any, Dict, List

import cv2
import numpy as np

_MODELS_DIR = os.getenv(
    "FACE_MODEL_DIR",
    os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "models"),
)
YUNET_PATH = os.path.join(_MODELS_DIR, "face_detection_yunet_2023mar.onnx")
SFACE_PATH = os.path.join(_MODELS_DIR, "face_recognition_sface_2021dec.onnx")

SCORE_THRESHOLD = 0.70
NMS_THRESHOLD = 0.3
TOP_K = 5000

# Canonical SFace 5-point template: image-left eye (subject right), image-right eye
# (subject left), nose, image-left mouth, image-right mouth — matching YuNet order.
_TEMPLATE = np.array(
    [
        [38.2946, 51.6963],
        [73.5318, 51.5014],
        [56.0252, 71.7366],
        [41.5493, 92.3655],
        [70.7299, 92.2041],
    ],
    dtype=np.float32,
)

_detector = None
_recogniser = None
_sf = None


def _load():
    global _detector, _recogniser, _sf
    if _detector is None:
        if not (os.path.exists(YUNET_PATH) and os.path.exists(SFACE_PATH)):
            raise RuntimeError(f"face models not found in {_MODELS_DIR}")
        _detector = cv2.FaceDetectorYN.create(
            YUNET_PATH, "", (320, 320), SCORE_THRESHOLD, NMS_THRESHOLD, TOP_K
        )
        _recogniser = cv2.dnn.readNetFromONNX(SFACE_PATH)
        if hasattr(cv2, "FaceRecognizerSF"):
            _sf = cv2.FaceRecognizerSF.create(SFACE_PATH, "")
    return _detector, _recogniser, _sf


def _landmarks(face: np.ndarray) -> np.ndarray:
    # YuNet order (rx,ry, lx,ly, nx,ny, rmx,rmy, lmx,lmy) already matches _TEMPLATE
    # image-left -> image-right order; keep exact order without swapping eyes.
    return face[4:14].reshape(5, 2).astype(np.float32)


MAX_DETECT_EDGE = 1600


def detect_faces(image_bytes: bytes) -> Dict[str, Any]:
    """Detect faces and embed them. Returns {"faces": [{box, emb}, ...]}."""
    detector, recogniser, sf = _load()
    arr = np.frombuffer(image_bytes, dtype=np.uint8)
    img = cv2.imdecode(arr, cv2.IMREAD_COLOR)
    if img is None:
        raise ValueError("could not decode image")

    h, w = img.shape[:2]
    max_dim = max(h, w)
    scale = 1.0
    det_img = img
    if max_dim > MAX_DETECT_EDGE:
        scale = MAX_DETECT_EDGE / float(max_dim)
        det_w = max(1, int(round(w * scale)))
        det_h = max(1, int(round(h * scale)))
        det_img = cv2.resize(img, (det_w, det_h), interpolation=cv2.INTER_AREA)
    else:
        det_w, det_h = w, h

    detector.setInputSize((det_w, det_h))
    _, faces = detector.detect(det_img)
    if faces is None:
        return {"faces": []}

    inv_scale = 1.0 / scale
    out: List[Dict[str, Any]] = []
    for face in faces:
        scaled_face = face.copy()
        scaled_face[:14] = scaled_face[:14] * inv_scale
        x, y, fw, fh = (float(v) for v in scaled_face[:4])
        if fw < 16 or fh < 16:
            continue
        box = [max(0.0, x / w), max(0.0, y / h), min(1.0, fw / w), min(1.0, fh / h)]

        if sf is not None:
            aligned = sf.alignCrop(img, scaled_face)
            feat = sf.feature(aligned).flatten().astype(np.float64)
        else:
            src = _landmarks(scaled_face)
            M, _ = cv2.estimateAffinePartial2D(src, _TEMPLATE, method=cv2.LMEDS)
            if M is None:
                x0, y0 = max(0, int(x)), max(0, int(y))
                x1, y1 = min(w, int(x + fw)), min(h, int(y + fh))
                crop = img[y0:y1, x0:x1]
                if crop.size == 0:
                    continue
                aligned = cv2.resize(crop, (112, 112))
            else:
                aligned = cv2.warpAffine(img, M, (112, 112))

            blob = cv2.dnn.blobFromImage(
                aligned, 1.0, (112, 112), (0, 0, 0), swapRB=True
            )
            recogniser.setInput(blob)
            feat = recogniser.forward().flatten().astype(np.float64)
        norm = float(np.linalg.norm(feat))
        if norm == 0:
            continue
        out.append({"box": box, "emb": (feat / norm).tolist()})

    return {"faces": out}
