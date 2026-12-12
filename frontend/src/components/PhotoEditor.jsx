import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import {
  applyAdjustmentsToCanvas,
  BLEND_MODES,
  compositeStudioScene,
  computeAutoEnhance,
  DEFAULT_ADJUSTMENTS,
  DEFAULT_TRANSFORM,
  drawHistogram,
  FILTER_PRESETS,
  renderTransformedBase,
} from './photoEditorEngine';
import { authPhotoUrl, saveEditedPhoto } from '../lib/api';
import { Icon } from './ui/Icon';
import { useToast } from './ui/Toast';

const PREVIEW_MAX_DIM = 1400;

const TOOLS = [
  { id: 'move', label: 'Move (V)', icon: '↗', key: 'v' },
  { id: 'crop', label: 'Crop & Transform (C)', icon: '⊞', key: 'c' },
  { id: 'brush', label: 'Brush (B)', icon: '✎', key: 'b' },
  { id: 'pixelate', label: 'Blur / Mosaic (J)', icon: '▒', key: 'j' },
  { id: 'eraser', label: 'Eraser (E)', icon: '⌫', key: 'e' },
  { id: 'text', label: 'Text (T)', icon: 'T', key: 't' },
  { id: 'shape', label: 'Shapes (U)', icon: '▢', key: 'u' },
  { id: 'eyedropper', label: 'Eyedropper (I)', icon: '💧', key: 'i' },
];

const ADJUST_GROUPS = [
  {
    title: 'Light',
    items: [
      { key: 'exposure', label: 'Exposure', min: -100, max: 100 },
      { key: 'brightness', label: 'Brightness', min: -100, max: 100 },
      { key: 'contrast', label: 'Contrast', min: -100, max: 100 },
      { key: 'highlights', label: 'Highlights', min: -100, max: 100 },
      { key: 'shadows', label: 'Shadows', min: -100, max: 100 },
    ],
  },
  {
    title: 'Color',
    items: [
      { key: 'saturation', label: 'Saturation', min: -100, max: 100 },
      { key: 'vibrance', label: 'Vibrance', min: -100, max: 100 },
      { key: 'temperature', label: 'Temperature', min: -100, max: 100 },
      { key: 'tint', label: 'Tint', min: -100, max: 100 },
      { key: 'hue', label: 'Hue Shift', min: -180, max: 180 },
    ],
  },
  {
    title: 'Detail & Effects',
    items: [
      { key: 'clarity', label: 'Clarity', min: -100, max: 100 },
      { key: 'sharpen', label: 'Sharpen', min: 0, max: 100 },
      { key: 'blur', label: 'Gaussian Blur', min: 0, max: 25 },
      { key: 'vignette', label: 'Vignette', min: 0, max: 100 },
      { key: 'grain', label: 'Film Grain', min: 0, max: 100 },
      { key: 'sepia', label: 'Sepia', min: 0, max: 100 },
    ],
  },
];

const COLOR_SWATCHES = ['#ff385c', '#ffffff', '#151311', '#f59e0b', '#10b981', '#3b82f6', '#a855f7'];

function cloneCanvas(src) {
  if (!src) return null;
  const copy = document.createElement('canvas');
  copy.width = src.width;
  copy.height = src.height;
  copy.getContext('2d').drawImage(src, 0, 0);
  return copy;
}

function makeLayerId() {
  return `layer-${Math.random().toString(36).slice(2, 10)}`;
}

function makePaintLayer(width, height, name = 'Paint Layer') {
  const c = document.createElement('canvas');
  c.width = Math.max(1, width);
  c.height = Math.max(1, height);
  return {
    id: makeLayerId(),
    name,
    type: 'paint',
    visible: true,
    opacity: 100,
    blendMode: 'source-over',
    canvas: c,
  };
}

function cloneLayers(list) {
  return (list || []).map((layer) => ({
    ...layer,
    canvas: layer.type === 'paint' ? cloneCanvas(layer.canvas) : undefined,
  }));
}

function snapshotState(label, transform, adjustments, layers) {
  return {
    id: makeLayerId(),
    label,
    transform: { ...transform, crop: { ...(transform.crop || DEFAULT_TRANSFORM.crop) } },
    adjustments: { ...adjustments },
    layers: cloneLayers(layers),
  };
}

/**
 * PhotoEditor — Non-destructive multi-layer Photoshop-style image studio.
 */
export default function PhotoEditor({ photo, onClose, onSaved }) {
  const { showToast } = useToast();
  const srcUrl = authPhotoUrl(photo);

  const [sourceImg, setSourceImg] = useState(null);
  const [imgError, setImgError] = useState('');
  const [tool, setTool] = useState('move');
  const [rightTab, setRightTab] = useState('adjust');

  const [transform, setTransform] = useState(DEFAULT_TRANSFORM);
  const [cropDraft, setCropDraft] = useState({ x: 0.08, y: 0.08, w: 0.84, h: 0.84 });
  const [cropAspect, setCropAspect] = useState('free');
  const [adjustments, setAdjustments] = useState(DEFAULT_ADJUSTMENTS);
  const [activePreset, setActivePreset] = useState('original');

  const [layers, setLayers] = useState([
    { id: 'bg', name: 'Background', type: 'image', visible: true, opacity: 100, blendMode: 'source-over' },
  ]);
  const [activeLayerId, setActiveLayerId] = useState('bg');

  const [history, setHistory] = useState([]);
  const [historyIdx, setHistoryIdx] = useState(-1);

  const [zoom, setZoom] = useState(1);
  const [compareMode, setCompareMode] = useState('off'); // 'off' | 'split' | 'full'
  const [splitX, setSplitX] = useState(0.5);

  const [brushColor, setBrushColor] = useState('#ff385c');
  const [brushSize, setBrushSize] = useState(18);
  const [brushOpacity, setBrushOpacity] = useState(100);
  const [shapeKind, setShapeKind] = useState('rect');
  const [shapeFilled, setShapeFilled] = useState(false);

  const [saving, setSaving] = useState(false);
  const [exportOpen, setExportOpen] = useState(false);
  const [exportFormat, setExportFormat] = useState('image/jpeg');
  const [exportQuality, setExportQuality] = useState(92);

  const displayCanvasRef = useRef(null);
  const histCanvasRef = useRef(null);
  const adjustedCanvasRef = useRef(null);
  const rawTransformedRef = useRef(null);
  const dragRef = useRef(null);
  const pendingHistoryTimerRef = useRef(null);

  // Load image into CORS-clean Image element
  useEffect(() => {
    if (!srcUrl) return undefined;
    let cancelled = false;
    setImgError('');
    const img = new Image();
    img.crossOrigin = 'anonymous';
    img.onload = () => {
      if (cancelled) return;
      setSourceImg(img);
      const initLayers = [
        { id: 'bg', name: 'Background', type: 'image', visible: true, opacity: 100, blendMode: 'source-over' },
      ];
      setLayers(initLayers);
      setActiveLayerId('bg');
      const snap = snapshotState('Opened original', DEFAULT_TRANSFORM, DEFAULT_ADJUSTMENTS, initLayers);
      setHistory([snap]);
      setHistoryIdx(0);
    };
    img.onerror = () => {
      if (!cancelled) setImgError('Could not load source image for editing.');
    };
    img.src = srcUrl;
    return () => {
      cancelled = true;
    };
  }, [srcUrl]);

  const commitHistory = useCallback(
    (label, nextTransform, nextAdj, nextLayers) => {
      const snap = snapshotState(label, nextTransform, nextAdj, nextLayers);
      setHistory((prev) => {
        const truncated = prev.slice(0, historyIdx + 1);
        const combined = [...truncated, snap].slice(-30);
        setHistoryIdx(combined.length - 1);
        return combined;
      });
    },
    [historyIdx],
  );

  const scheduleAdjustmentHistory = useCallback(
    (label, nextTransform, nextAdj, nextLayers) => {
      if (pendingHistoryTimerRef.current) clearTimeout(pendingHistoryTimerRef.current);
      pendingHistoryTimerRef.current = setTimeout(() => {
        commitHistory(label, nextTransform, nextAdj, nextLayers);
      }, 320);
    },
    [commitHistory],
  );

  const jumpToHistory = useCallback(
    (idx) => {
      if (idx < 0 || idx >= history.length) return;
      const snap = history[idx];
      setTransform({ ...snap.transform, crop: { ...snap.transform.crop } });
      setAdjustments({ ...snap.adjustments });
      setLayers(cloneLayers(snap.layers));
      setHistoryIdx(idx);
    },
    [history],
  );

  const canUndo = historyIdx > 0;
  const canRedo = historyIdx >= 0 && historyIdx < history.length - 1;

  // Compute base + adjusted preview canvas whenever sourceImg, transform, or adjustments change
  useEffect(() => {
    if (!sourceImg) return;
    const base = renderTransformedBase(sourceImg, transform, PREVIEW_MAX_DIM);
    rawTransformedRef.current = base;
    const adjusted = applyAdjustmentsToCanvas(base, adjustments);
    adjustedCanvasRef.current = adjusted;

    const target = displayCanvasRef.current;
    if (target) {
      compositeStudioScene(target, adjusted, layers, {
        mode: compareMode,
        splitX,
        originalCanvas: base,
      });
      drawHistogram(histCanvasRef.current, target);
    }
  }, [sourceImg, transform, adjustments, layers, compareMode, splitX]);

  // Repaint display canvas quickly on layer/compare updates without re-running heavy base adjustments
  const repaintDisplay = useCallback(
    (customLayers = layers) => {
      const adjusted = adjustedCanvasRef.current;
      const target = displayCanvasRef.current;
      if (!adjusted || !target) return;
      compositeStudioScene(target, adjusted, customLayers, {
        mode: compareMode,
        splitX,
        originalCanvas: rawTransformedRef.current,
      });
      drawHistogram(histCanvasRef.current, target);
    },
    [layers, compareMode, splitX],
  );

  // Keyboard shortcuts
  useEffect(() => {
    const onKeyDown = (e) => {
      const tag = e.target?.tagName?.toLowerCase();
      if (tag === 'input' || tag === 'textarea' || tag === 'select') return;
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'z') {
        e.preventDefault();
        if (e.shiftKey) {
          if (canRedo) jumpToHistory(historyIdx + 1);
        } else if (canUndo) {
          jumpToHistory(historyIdx - 1);
        }
        return;
      }
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'y') {
        e.preventDefault();
        if (canRedo) jumpToHistory(historyIdx + 1);
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose?.();
        return;
      }
      const matched = TOOLS.find((item) => item.key === e.key.toLowerCase());
      if (matched) setTool(matched.id);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [canUndo, canRedo, historyIdx, jumpToHistory, onClose]);

  const activeLayer = useMemo(
    () => layers.find((l) => l.id === activeLayerId) || layers[0],
    [layers, activeLayerId],
  );

  const ensurePaintLayer = useCallback(() => {
    if (activeLayer && activeLayer.type === 'paint' && activeLayer.canvas) {
      return { layer: activeLayer, list: layers };
    }
    const existing = layers.find((l) => l.type === 'paint' && l.visible);
    if (existing) {
      setActiveLayerId(existing.id);
      return { layer: existing, list: layers };
    }
    const base = adjustedCanvasRef.current || { width: 1200, height: 900 };
    const created = makePaintLayer(base.width, base.height, `Paint ${layers.length}`);
    const nextList = [...layers, created];
    setLayers(nextList);
    setActiveLayerId(created.id);
    return { layer: created, list: nextList };
  }, [activeLayer, layers]);

  const updateAdjustment = (key, val) => {
    const nextAdj = { ...adjustments, [key]: val };
    setAdjustments(nextAdj);
    setActivePreset('custom');
    scheduleAdjustmentHistory(`Adjust ${key}`, transform, nextAdj, layers);
  };

  const applyPreset = (preset) => {
    const nextAdj = { ...DEFAULT_ADJUSTMENTS, ...(preset.patch || {}) };
    setAdjustments(nextAdj);
    setActivePreset(preset.id);
    commitHistory(`Filter: ${preset.label}`, transform, nextAdj, layers);
  };

  const handleAutoEnhance = () => {
    if (!rawTransformedRef.current) return;
    const nextAdj = computeAutoEnhance(rawTransformedRef.current);
    setAdjustments(nextAdj);
    setActivePreset('custom');
    commitHistory('Auto Enhance', transform, nextAdj, layers);
  };

  const handleResetAdjustments = () => {
    setAdjustments(DEFAULT_ADJUSTMENTS);
    setActivePreset('original');
    commitHistory('Reset adjustments', transform, DEFAULT_ADJUSTMENTS, layers);
  };

  const rotateBy = (delta) => {
    const next = { ...transform, rotate90: (transform.rotate90 + delta + 360) % 360 };
    setTransform(next);
    commitHistory(`Rotate ${delta > 0 ? '+90°' : '-90°'}`, next, adjustments, layers);
  };

  const toggleFlip = (axis) => {
    const next = {
      ...transform,
      flipH: axis === 'h' ? !transform.flipH : transform.flipH,
      flipV: axis === 'v' ? !transform.flipV : transform.flipV,
    };
    setTransform(next);
    commitHistory(axis === 'h' ? 'Flip Horizontal' : 'Flip Vertical', next, adjustments, layers);
  };

  const applyCrop = () => {
    const cur = transform.crop || { x: 0, y: 0, w: 1, h: 1 };
    const nextCrop = {
      x: cur.x + cropDraft.x * cur.w,
      y: cur.y + cropDraft.y * cur.h,
      w: Math.max(0.05, cropDraft.w * cur.w),
      h: Math.max(0.05, cropDraft.h * cur.h),
    };
    const next = { ...transform, crop: nextCrop };
    setTransform(next);
    setCropDraft({ x: 0.08, y: 0.08, w: 0.84, h: 0.84 });
    setTool('move');
    commitHistory('Crop image', next, adjustments, layers);
  };

  const resetTransform = () => {
    setTransform(DEFAULT_TRANSFORM);
    setCropDraft({ x: 0.08, y: 0.08, w: 0.84, h: 0.84 });
    commitHistory('Reset transform', DEFAULT_TRANSFORM, adjustments, layers);
  };

  const addTextLayer = (x = 0.5, y = 0.5) => {
    const nl = {
      id: makeLayerId(),
      name: `Text ${layers.filter((l) => l.type === 'text').length + 1}`,
      type: 'text',
      visible: true,
      opacity: 100,
      blendMode: 'source-over',
      text: 'Double-tap text below',
      x,
      y,
      fontSize: 56,
      fontFamily: 'sans',
      bold: true,
      italic: false,
      color: '#ffffff',
      align: 'center',
    };
    const next = [...layers, nl];
    setLayers(next);
    setActiveLayerId(nl.id);
    setRightTab('layers');
    commitHistory('Add text layer', transform, adjustments, next);
  };

  const addPaintLayer = () => {
    const base = adjustedCanvasRef.current || { width: 1200, height: 900 };
    const nl = makePaintLayer(base.width, base.height, `Paint Layer ${layers.length}`);
    const next = [...layers, nl];
    setLayers(next);
    setActiveLayerId(nl.id);
    setRightTab('layers');
    commitHistory('Add paint layer', transform, adjustments, next);
  };

  const duplicateLayer = (id) => {
    const idx = layers.findIndex((l) => l.id === id);
    if (idx <= 0) return;
    const src = layers[idx];
    const dup = {
      ...src,
      id: makeLayerId(),
      name: `${src.name} copy`,
      canvas: src.type === 'paint' ? cloneCanvas(src.canvas) : undefined,
      x: typeof src.x === 'number' ? Math.min(0.95, src.x + 0.04) : undefined,
      y: typeof src.y === 'number' ? Math.min(0.95, src.y + 0.04) : undefined,
    };
    const next = [...layers.slice(0, idx + 1), dup, ...layers.slice(idx + 1)];
    setLayers(next);
    setActiveLayerId(dup.id);
    commitHistory(`Duplicate ${src.name}`, transform, adjustments, next);
  };

  const deleteLayer = (id) => {
    if (id === 'bg') return;
    const next = layers.filter((l) => l.id !== id);
    setLayers(next);
    if (activeLayerId === id) setActiveLayerId(next[next.length - 1]?.id || 'bg');
    commitHistory('Delete layer', transform, adjustments, next);
  };

  const moveLayer = (id, dir) => {
    const idx = layers.findIndex((l) => l.id === id);
    if (idx <= 0) return; // never reorder Background
    const target = idx + dir;
    if (target < 1 || target >= layers.length) return;
    const next = [...layers];
    const [removed] = next.splice(idx, 1);
    next.splice(target, 0, removed);
    setLayers(next);
    commitHistory('Reorder layer', transform, adjustments, next);
  };

  const updateLayerProp = (id, patch, label = null) => {
    const next = layers.map((l) => (l.id === id ? { ...l, ...patch } : l));
    setLayers(next);
    if (label) commitHistory(label, transform, adjustments, next);
  };

  // Pointer coordinates normalized 0..1 on displayCanvas
  const getNormPos = (e) => {
    const canvas = displayCanvasRef.current;
    if (!canvas) return { x: 0.5, y: 0.5, px: 0, py: 0 };
    const rect = canvas.getBoundingClientRect();
    const nx = Math.max(0, Math.min(1, (e.clientX - rect.left) / Math.max(1, rect.width)));
    const ny = Math.max(0, Math.min(1, (e.clientY - rect.top) / Math.max(1, rect.height)));
    return { x: nx, y: ny, px: nx * canvas.width, py: ny * canvas.height };
  };

  const applyBrushStroke = (layerCanvas, p1, p2, mode) => {
    if (!layerCanvas) return;
    const ctx = layerCanvas.getContext('2d');
    const scale = layerCanvas.width / 1000;
    const radius = Math.max(2, brushSize * scale);

    if (mode === 'pixelate') {
      const adjusted = adjustedCanvasRef.current;
      if (!adjusted) return;
      const actx = adjusted.getContext('2d');
      const block = Math.max(8, Math.round(radius * 0.7));
      const x0 = Math.max(0, Math.round(p2.px - radius));
      const y0 = Math.max(0, Math.round(p2.py - radius));
      const size = Math.round(radius * 2);
      for (let bx = x0; bx < x0 + size && bx < adjusted.width; bx += block) {
        for (let by = y0; by < y0 + size && by < adjusted.height; by += block) {
          if (Math.hypot(bx - p2.px, by - p2.py) <= radius) {
            const sx = Math.min(adjusted.width - 1, Math.max(0, bx + Math.floor(block / 2)));
            const sy = Math.min(adjusted.height - 1, Math.max(0, by + Math.floor(block / 2)));
            const pxData = actx.getImageData(sx, sy, 1, 1).data;
            ctx.fillStyle = `rgb(${pxData[0]},${pxData[1]},${pxData[2]})`;
            ctx.fillRect(bx, by, block, block);
          }
        }
      }
      return;
    }

    ctx.save();
    ctx.lineCap = 'round';
    ctx.lineJoin = 'round';
    ctx.lineWidth = radius;
    if (mode === 'eraser') {
      ctx.globalCompositeOperation = 'destination-out';
      ctx.strokeStyle = 'rgba(0,0,0,1)';
    } else {
      ctx.globalCompositeOperation = 'source-over';
      ctx.globalAlpha = Math.max(0.05, brushOpacity / 100);
      ctx.strokeStyle = brushColor;
    }
    ctx.beginPath();
    ctx.moveTo(p1.px, p1.py);
    ctx.lineTo(p2.px, p2.py);
    ctx.stroke();
    ctx.restore();
  };

  const handleCanvasPointerDown = (e) => {
    if (!displayCanvasRef.current) return;
    const pos = getNormPos(e);

    if (tool === 'eyedropper') {
      const ctx = displayCanvasRef.current.getContext('2d');
      const px = Math.min(displayCanvasRef.current.width - 1, Math.max(0, Math.round(pos.px)));
      const py = Math.min(displayCanvasRef.current.height - 1, Math.max(0, Math.round(pos.py)));
      const d = ctx.getImageData(px, py, 1, 1).data;
      const hex = `#${[d[0], d[1], d[2]].map((c) => c.toString(16).padStart(2, '0')).join('')}`;
      setBrushColor(hex);
      showToast(`Sampled color ${hex}`, 'info');
      return;
    }

    if (tool === 'text') {
      if (activeLayer?.type === 'text') {
        dragRef.current = { kind: 'move-layer', layerId: activeLayer.id, startPos: pos, origX: activeLayer.x, origY: activeLayer.y };
      } else {
        addTextLayer(pos.x, pos.y);
      }
      return;
    }

    if (tool === 'move') {
      if (activeLayer && (activeLayer.type === 'text' || activeLayer.type === 'shape')) {
        dragRef.current = {
          kind: 'move-layer',
          layerId: activeLayer.id,
          startPos: pos,
          origX: activeLayer.x,
          origY: activeLayer.y,
          origX1: activeLayer.x1,
          origY1: activeLayer.y1,
          origX2: activeLayer.x2,
          origY2: activeLayer.y2,
        };
      }
      return;
    }

    if (tool === 'brush' || tool === 'eraser' || tool === 'pixelate') {
      const { layer, list } = ensurePaintLayer();
      e.currentTarget.setPointerCapture?.(e.pointerId);
      applyBrushStroke(layer.canvas, pos, pos, tool);
      repaintDisplay(list);
      dragRef.current = { kind: 'paint', layer, list, lastPos: pos };
      return;
    }

    if (tool === 'shape') {
      const nl = {
        id: makeLayerId(),
        name: `${shapeKind[0].toUpperCase()}${shapeKind.slice(1)} ${layers.length}`,
        type: 'shape',
        visible: true,
        opacity: 100,
        blendMode: 'source-over',
        shape: shapeKind,
        x1: pos.x,
        y1: pos.y,
        x2: pos.x,
        y2: pos.y,
        color: brushColor,
        fillColor: `${brushColor}33`,
        filled: shapeFilled,
        strokeWidth: Math.max(2, Math.round(brushSize / 2)),
      };
      const next = [...layers, nl];
      setLayers(next);
      setActiveLayerId(nl.id);
      e.currentTarget.setPointerCapture?.(e.pointerId);
      dragRef.current = { kind: 'shape', layerId: nl.id, list: next };
    }
  };

  const handleCanvasPointerMove = (e) => {
    const drag = dragRef.current;
    if (!drag) return;
    const pos = getNormPos(e);

    if (drag.kind === 'paint') {
      applyBrushStroke(drag.layer.canvas, drag.lastPos, pos, tool);
      drag.lastPos = pos;
      repaintDisplay(drag.list);
    } else if (drag.kind === 'shape') {
      setLayers((prev) =>
        prev.map((l) => (l.id === drag.layerId ? { ...l, x2: pos.x, y2: pos.y } : l)),
      );
    } else if (drag.kind === 'move-layer') {
      const dx = pos.x - drag.startPos.x;
      const dy = pos.y - drag.startPos.y;
      setLayers((prev) =>
        prev.map((l) => {
          if (l.id !== drag.layerId) return l;
          if (l.type === 'text') {
            return { ...l, x: Math.max(0.02, Math.min(0.98, drag.origX + dx)), y: Math.max(0.02, Math.min(0.98, drag.origY + dy)) };
          }
          if (l.type === 'shape') {
            return {
              ...l,
              x1: drag.origX1 + dx,
              y1: drag.origY1 + dy,
              x2: drag.origX2 + dx,
              y2: drag.origY2 + dy,
            };
          }
          return l;
        }),
      );
    }
  };

  const handleCanvasPointerUp = () => {
    const drag = dragRef.current;
    if (!drag) return;
    dragRef.current = null;
    if (drag.kind === 'paint') {
      commitHistory(
        tool === 'eraser' ? 'Eraser stroke' : tool === 'pixelate' ? 'Mosaic blur stroke' : 'Brush stroke',
        transform,
        adjustments,
        drag.list,
      );
    } else if (drag.kind === 'shape') {
      commitHistory(`Draw ${shapeKind}`, transform, adjustments, layers);
    } else if (drag.kind === 'move-layer') {
      commitHistory('Move layer', transform, adjustments, layers);
    }
  };

  // Interactive crop drag handlers
  const startCropDrag = (e, edge) => {
    e.stopPropagation();
    e.preventDefault();
    const wrap = displayCanvasRef.current?.getBoundingClientRect();
    if (!wrap) return;
    const startX = e.clientX;
    const startY = e.clientY;
    const orig = { ...cropDraft };

    const onMove = (ev) => {
      const dx = (ev.clientX - startX) / Math.max(1, wrap.width);
      const dy = (ev.clientY - startY) / Math.max(1, wrap.height);
      const next = { ...orig };
      if (edge === 'move') {
        next.x = Math.max(0, Math.min(1 - orig.w, orig.x + dx));
        next.y = Math.max(0, Math.min(1 - orig.h, orig.y + dy));
      } else {
        if (edge.includes('w')) {
          const nx = Math.max(0, Math.min(orig.x + orig.w - 0.08, orig.x + dx));
          next.w = orig.w - (nx - orig.x);
          next.x = nx;
        }
        if (edge.includes('e')) {
          next.w = Math.max(0.08, Math.min(1 - orig.x, orig.w + dx));
        }
        if (edge.includes('n')) {
          const ny = Math.max(0, Math.min(orig.y + orig.h - 0.08, orig.y + dy));
          next.h = orig.h - (ny - orig.y);
          next.y = ny;
        }
        if (edge.includes('s')) {
          next.h = Math.max(0.08, Math.min(1 - orig.y, orig.h + dy));
        }
      }
      setCropDraft(next);
    };
    const onUp = () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
  };

  const selectCropAspect = (preset) => {
    setCropAspect(preset);
    if (preset === 'free' || !displayCanvasRef.current) return;
    const [rw, rh] = preset.split(':').map(Number);
    const canvasRatio = displayCanvasRef.current.width / Math.max(1, displayCanvasRef.current.height);
    const targetNormRatio = rw / rh / canvasRatio;
    let w = 0.84;
    let h = w / targetNormRatio;
    if (h > 0.84) {
      h = 0.84;
      w = h * targetNormRatio;
    }
    setCropDraft({ x: (1 - w) / 2, y: (1 - h) / 2, w, h });
  };

  // Full-resolution render for Save / Export
  const renderFinalBlob = useCallback(
    async (mime = 'image/jpeg', quality = 0.92) => {
      if (!sourceImg) throw new Error('Source image not loaded');
      const fullBase = renderTransformedBase(sourceImg, transform, 0);
      const fullAdj = applyAdjustmentsToCanvas(fullBase, adjustments);
      const finalCanvas = document.createElement('canvas');
      compositeStudioScene(finalCanvas, fullAdj, layers);
      return new Promise((resolve, reject) => {
        finalCanvas.toBlob(
          (blob) => (blob ? resolve(blob) : reject(new Error('Failed to encode edited image'))),
          mime,
          mime === 'image/png' ? undefined : quality,
        );
      });
    },
    [sourceImg, transform, adjustments, layers],
  );

  const handleSaveToLibrary = async (mode) => {
    if (!photo?.id || saving) return;
    setSaving(true);
    try {
      const mime = exportFormat || 'image/jpeg';
      const blob = await renderFinalBlob(mime, Math.max(0.4, Math.min(1, exportQuality / 100)));
      const saved = await saveEditedPhoto(photo.id, blob, { mode });
      showToast(
        mode === 'overwrite' ? 'Photo updated in library' : 'Saved edited copy to library',
        'success',
      );
      onSaved?.(saved, mode);
    } catch (err) {
      showToast(err?.message || 'Failed to save edited photo', 'error');
    } finally {
      setSaving(false);
    }
  };

  const handleDownloadExport = async () => {
    try {
      const mime = exportFormat || 'image/jpeg';
      const blob = await renderFinalBlob(mime, Math.max(0.4, Math.min(1, exportQuality / 100)));
      const ext = mime === 'image/png' ? 'png' : mime === 'image/webp' ? 'webp' : 'jpg';
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `${(photo?.title || 'edited-photo').replace(/[^\w-]+/g, '_')}.${ext}`;
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      setExportOpen(false);
    } catch (err) {
      showToast(err?.message || 'Export failed', 'error');
    }
  };

  const photoTitle = photo?.title || photo?.metadata?.title || 'Photo';

  return createPortal(
    <div className="studio" role="dialog" aria-modal="true" aria-label={`Photo Studio: ${photoTitle}`}>
      {/* Top Studio Bar */}
      <header className="studio__bar">
        <div className="studio__bar-left">
          <button type="button" className="round-btn" onClick={onClose} aria-label="Close studio" title="Back to viewer (Esc)">
            <Icon name="back" size={19} />
          </button>
          <div>
            <strong className="studio__title">Photo Studio</strong>
            <span className="studio__subtitle">{photoTitle}</span>
          </div>
        </div>

        <div className="studio__bar-center">
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            disabled={!canUndo}
            onClick={() => jumpToHistory(historyIdx - 1)}
            title="Undo (Ctrl+Z)"
          >
            ↶ Undo
          </button>
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            disabled={!canRedo}
            onClick={() => jumpToHistory(historyIdx + 1)}
            title="Redo (Ctrl+Y)"
          >
            ↷ Redo
          </button>
          <div className="studio__zoom-pill">
            <button type="button" onClick={() => setZoom((z) => Math.max(0.25, +(z - 0.15).toFixed(2)))} aria-label="Zoom out">−</button>
            <button type="button" onClick={() => setZoom(1)} title="Fit to viewport">{Math.round(zoom * 100)}%</button>
            <button type="button" onClick={() => setZoom((z) => Math.min(3, +(z + 0.15).toFixed(2)))} aria-label="Zoom in">+</button>
          </div>
          <button
            type="button"
            className={`btn btn--sm ${compareMode !== 'off' ? 'btn--dark' : 'btn--ghost'}`}
            onClick={() => setCompareMode((m) => (m === 'off' ? 'split' : m === 'split' ? 'full' : 'off'))}
            title="Toggle Before/After compare"
          >
            {compareMode === 'split' ? 'Split Compare' : compareMode === 'full' ? 'Viewing Original' : 'Compare'}
          </button>
          {compareMode === 'split' ? (
            <input
              type="range"
              min={0.05}
              max={0.95}
              step={0.01}
              value={splitX}
              onChange={(e) => setSplitX(Number(e.target.value))}
              aria-label="Before and after split line"
              style={{ width: 90 }}
            />
          ) : null}
        </div>

        <div className="studio__bar-right">
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            onClick={() => setExportOpen((o) => !o)}
          >
            <Icon name="download" size={15} />
            Export
          </button>
          <button
            id="studio-save-overwrite"
            type="button"
            className="btn btn--ghost btn--sm"
            disabled={saving || !sourceImg}
            onClick={() => handleSaveToLibrary('overwrite')}
            title="Replace this photo in place"
          >
            {saving ? 'Saving…' : 'Replace original'}
          </button>
          <button
            id="studio-save-copy"
            type="button"
            className="btn btn--red btn--sm"
            disabled={saving || !sourceImg}
            onClick={() => handleSaveToLibrary('copy')}
          >
            {saving ? 'Saving…' : 'Save edited copy'}
          </button>
        </div>
      </header>

      {/* Export popover */}
      {exportOpen ? (
        <div className="studio__export-pop">
          <div className="field">
            <label className="field__label" htmlFor="studio-export-format">Format</label>
            <select
              id="studio-export-format"
              className="input"
              value={exportFormat}
              onChange={(e) => setExportFormat(e.target.value)}
            >
              <option value="image/jpeg">JPEG (.jpg)</option>
              <option value="image/png">PNG Lossless (.png)</option>
              <option value="image/webp">WebP (.webp)</option>
            </select>
          </div>
          {exportFormat !== 'image/png' ? (
            <div className="field">
              <label className="field__label" htmlFor="studio-export-quality">
                Quality ({exportQuality}%)
              </label>
              <input
                id="studio-export-quality"
                type="range"
                min={50}
                max={100}
                value={exportQuality}
                onChange={(e) => setExportQuality(Number(e.target.value))}
              />
            </div>
          ) : null}
          <button type="button" className="btn btn--red btn--sm" onClick={handleDownloadExport}>
            Download file
          </button>
        </div>
      ) : null}

      <div className="studio__workspace">
        {/* Left Tool Rail */}
        <aside className="studio__tools" aria-label="Editor tools">
          {TOOLS.map((t) => (
            <button
              key={t.id}
              type="button"
              className={`studio__tool-btn${tool === t.id ? ' is-active' : ''}`}
              onClick={() => setTool(t.id)}
              title={t.label}
              aria-label={t.label}
              aria-pressed={tool === t.id}
              data-tool={t.id}
            >
              <span>{t.icon}</span>
            </button>
          ))}
        </aside>

        {/* Center Stage (Options bar + Canvas Viewport) */}
        <div className="studio__center">
          {/* Context Options Bar */}
          <div className="studio__options">
            {(tool === 'brush' || tool === 'eraser' || tool === 'pixelate') ? (
              <>
                <label className="studio__opt">
                  <span>Size ({brushSize}px)</span>
                  <input type="range" min={2} max={90} value={brushSize} onChange={(e) => setBrushSize(Number(e.target.value))} />
                </label>
                {tool === 'brush' ? (
                  <>
                    <label className="studio__opt">
                      <span>Opacity ({brushOpacity}%)</span>
                      <input type="range" min={10} max={100} value={brushOpacity} onChange={(e) => setBrushOpacity(Number(e.target.value))} />
                    </label>
                    <div className="studio__swatches">
                      <input type="color" value={brushColor} onChange={(e) => setBrushColor(e.target.value)} aria-label="Brush color" />
                      {COLOR_SWATCHES.map((sw) => (
                        <button
                          key={sw}
                          type="button"
                          className={`studio__swatch${brushColor === sw ? ' is-selected' : ''}`}
                          style={{ background: sw }}
                          onClick={() => setBrushColor(sw)}
                          aria-label={`Color ${sw}`}
                        />
                      ))}
                    </div>
                  </>
                ) : null}
              </>
            ) : null}

            {tool === 'crop' ? (
              <>
                <div className="chips" style={{ gap: 6 }}>
                  {['free', '1:1', '4:3', '16:9', '3:2'].map((ar) => (
                    <button
                      key={ar}
                      type="button"
                      className={`chip chip--soft${cropAspect === ar ? ' is-active' : ''}`}
                      aria-pressed={cropAspect === ar}
                      onClick={() => selectCropAspect(ar)}
                    >
                      {ar === 'free' ? 'Free' : ar}
                    </button>
                  ))}
                </div>
                <button type="button" className="btn btn--ghost btn--sm" onClick={() => rotateBy(-90)}>↺ 90°</button>
                <button type="button" className="btn btn--ghost btn--sm" onClick={() => rotateBy(90)}>↻ 90°</button>
                <button type="button" className="btn btn--ghost btn--sm" onClick={() => toggleFlip('h')}>Flip H</button>
                <button type="button" className="btn btn--ghost btn--sm" onClick={() => toggleFlip('v')}>Flip V</button>
                <label className="studio__opt">
                  <span>Straighten ({transform.straighten}°)</span>
                  <input
                    type="range"
                    min={-45}
                    max={45}
                    step={0.5}
                    value={transform.straighten}
                    onChange={(e) => setTransform((prev) => ({ ...prev, straighten: Number(e.target.value) }))}
                  />
                </label>
                <button id="studio-apply-crop" type="button" className="btn btn--red btn--sm" onClick={applyCrop}>Apply crop</button>
                <button type="button" className="btn btn--ghost btn--sm" onClick={resetTransform}>Reset</button>
              </>
            ) : null}

            {tool === 'text' ? (
              <>
                <button id="studio-add-text-btn" type="button" className="btn btn--red btn--sm" onClick={() => addTextLayer()}>
                  + Add text layer
                </button>
                {activeLayer?.type === 'text' ? (
                  <>
                    <input
                      id="studio-text-input"
                      type="text"
                      className="input studio__text-input"
                      value={activeLayer.text}
                      onChange={(e) => updateLayerProp(activeLayer.id, { text: e.target.value })}
                    />
                    <select
                      className="input studio__select-sm"
                      value={activeLayer.fontFamily || 'sans'}
                      onChange={(e) => updateLayerProp(activeLayer.id, { fontFamily: e.target.value }, 'Font change')}
                    >
                      <option value="sans">Sans</option>
                      <option value="serif">Serif</option>
                      <option value="mono">Mono</option>
                    </select>
                    <label className="studio__opt">
                      <span>Size</span>
                      <input
                        type="range"
                        min={20}
                        max={140}
                        value={activeLayer.fontSize || 56}
                        onChange={(e) => updateLayerProp(activeLayer.id, { fontSize: Number(e.target.value) })}
                      />
                    </label>
                    <button
                      type="button"
                      className={`btn btn--sm ${activeLayer.bold ? 'btn--dark' : 'btn--ghost'}`}
                      onClick={() => updateLayerProp(activeLayer.id, { bold: !activeLayer.bold }, 'Bold toggle')}
                    >
                      B
                    </button>
                    <button
                      type="button"
                      className={`btn btn--sm ${activeLayer.italic ? 'btn--dark' : 'btn--ghost'}`}
                      onClick={() => updateLayerProp(activeLayer.id, { italic: !activeLayer.italic }, 'Italic toggle')}
                    >
                      I
                    </button>
                    <input
                      type="color"
                      value={activeLayer.color || '#ffffff'}
                      onChange={(e) => updateLayerProp(activeLayer.id, { color: e.target.value })}
                      aria-label="Text color"
                    />
                  </>
                ) : (
                  <span className="studio__hint">Click anywhere on canvas or press + Add text layer</span>
                )}
              </>
            ) : null}

            {tool === 'shape' ? (
              <>
                {['rect', 'circle', 'line', 'arrow'].map((sk) => (
                  <button
                    key={sk}
                    type="button"
                    className={`chip chip--soft${shapeKind === sk ? ' is-active' : ''}`}
                    aria-pressed={shapeKind === sk}
                    onClick={() => setShapeKind(sk)}
                  >
                    {sk.charAt(0).toUpperCase() + sk.slice(1)}
                  </button>
                ))}
                <label className="studio__opt">
                  <input type="checkbox" checked={shapeFilled} onChange={(e) => setShapeFilled(e.target.checked)} />
                  <span>Fill</span>
                </label>
                <input type="color" value={brushColor} onChange={(e) => setBrushColor(e.target.value)} aria-label="Shape color" />
                <span className="studio__hint">Drag across the canvas to draw a shape layer</span>
              </>
            ) : null}

            {(tool === 'move' || tool === 'eyedropper') ? (
              <span className="studio__hint">
                {tool === 'eyedropper'
                  ? 'Click any pixel on the image to sample its color into your palette.'
                  : activeLayer?.type === 'text' || activeLayer?.type === 'shape'
                    ? `Dragging moves "${activeLayer.name}". Use Crop/Brush/Filters/Layers panels around the canvas.`
                    : 'Choose Brush, Text, Crop, Shapes, or adjust Light & Color sliders on the right.'}
              </span>
            ) : null}
          </div>

          {/* Canvas Viewport */}
          <div className="studio__viewport">
            {imgError ? (
              <div className="alert alert--error">{imgError}</div>
            ) : !sourceImg ? (
              <div className="studio__hint">Loading full-resolution image…</div>
            ) : (
              <div
                className="studio__canvas-wrap"
                style={{ transform: `scale(${zoom})`, transformOrigin: 'center center' }}
              >
                <canvas
                  ref={displayCanvasRef}
                  className="studio__canvas"
                  data-tool={tool}
                  onPointerDown={handleCanvasPointerDown}
                  onPointerMove={handleCanvasPointerMove}
                  onPointerUp={handleCanvasPointerUp}
                />

                {compareMode === 'split' ? (
                  <div className="studio__split-line" style={{ left: `${splitX * 100}%` }}>
                    <span className="studio__split-badge studio__split-badge--left">Before</span>
                    <span className="studio__split-badge studio__split-badge--right">After</span>
                  </div>
                ) : null}

                {tool === 'crop' ? (
                  <div
                    className="studio__crop-box"
                    style={{
                      left: `${cropDraft.x * 100}%`,
                      top: `${cropDraft.y * 100}%`,
                      width: `${cropDraft.w * 100}%`,
                      height: `${cropDraft.h * 100}%`,
                    }}
                    onPointerDown={(e) => startCropDrag(e, 'move')}
                  >
                    {['nw', 'ne', 'sw', 'se'].map((handle) => (
                      <span
                        key={handle}
                        className={`studio__crop-handle studio__crop-handle--${handle}`}
                        onPointerDown={(e) => startCropDrag(e, handle)}
                      />
                    ))}
                  </div>
                ) : null}
              </div>
            )}
          </div>
        </div>

        {/* Right Dock: Adjust / Filters / Layers / History */}
        <aside className="studio__dock">
          <div className="studio__tabs" role="tablist">
            {[
              { id: 'adjust', label: 'Adjust' },
              { id: 'filters', label: 'Filters' },
              { id: 'layers', label: `Layers (${layers.length})` },
              { id: 'history', label: 'History' },
            ].map((tab) => (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={rightTab === tab.id}
                className={`studio__tab${rightTab === tab.id ? ' is-active' : ''}`}
                onClick={() => setRightTab(tab.id)}
              >
                {tab.label}
              </button>
            ))}
          </div>

          <div className="studio__dock-body">
            {rightTab === 'adjust' ? (
              <>
                <div className="studio__histogram">
                  <canvas ref={histCanvasRef} width={260} height={66} />
                </div>
                <div className="studio__quick-actions">
                  <button id="studio-auto-enhance" type="button" className="btn btn--ghost btn--sm" onClick={handleAutoEnhance}>
                    ✦ Auto Enhance
                  </button>
                  <button type="button" className="btn btn--ghost btn--sm" onClick={handleResetAdjustments}>
                    Reset All
                  </button>
                </div>

                {ADJUST_GROUPS.map((grp) => (
                  <div key={grp.title} className="studio__adj-group">
                    <h4>{grp.title}</h4>
                    {grp.items.map((item) => (
                      <div key={item.key} className="studio__slider-row">
                        <div className="studio__slider-head">
                          <label htmlFor={`adj-${item.key}`}>{item.label}</label>
                          <span
                            className="studio__slider-val"
                            onDoubleClick={() => updateAdjustment(item.key, DEFAULT_ADJUSTMENTS[item.key])}
                            title="Double-click to reset"
                          >
                            {adjustments[item.key]}
                          </span>
                        </div>
                        <input
                          id={`adj-${item.key}`}
                          type="range"
                          min={item.min}
                          max={item.max}
                          value={adjustments[item.key]}
                          onChange={(e) => updateAdjustment(item.key, Number(e.target.value))}
                        />
                      </div>
                    ))}
                  </div>
                ))}
              </>
            ) : null}

            {rightTab === 'filters' ? (
              <div className="studio__presets-grid">
                {FILTER_PRESETS.map((preset) => (
                  <button
                    key={preset.id}
                    type="button"
                    className={`studio__preset-card${activePreset === preset.id ? ' is-active' : ''}`}
                    onClick={() => applyPreset(preset)}
                    data-preset={preset.id}
                  >
                    <span className="studio__preset-swatch" />
                    <strong>{preset.label}</strong>
                  </button>
                ))}
              </div>
            ) : null}

            {rightTab === 'layers' ? (
              <div className="studio__layers">
                <div className="studio__quick-actions">
                  <button type="button" className="btn btn--ghost btn--sm" onClick={addPaintLayer}>
                    + Paint Layer
                  </button>
                  <button type="button" className="btn btn--ghost btn--sm" onClick={() => addTextLayer()}>
                    + Text Layer
                  </button>
                </div>

                {activeLayer ? (
                  <div className="studio__layer-props">
                    <div className="field">
                      <label className="field__label" htmlFor="studio-layer-blend">Blend mode</label>
                      <select
                        id="studio-layer-blend"
                        className="input"
                        value={activeLayer.blendMode || 'source-over'}
                        disabled={activeLayer.id === 'bg'}
                        onChange={(e) => updateLayerProp(activeLayer.id, { blendMode: e.target.value }, 'Change blend mode')}
                      >
                        {BLEND_MODES.map((bm) => (
                          <option key={bm.id} value={bm.id}>{bm.label}</option>
                        ))}
                      </select>
                    </div>
                    <div className="studio__slider-row">
                      <div className="studio__slider-head">
                        <label htmlFor="studio-layer-opacity">Layer opacity</label>
                        <span>{activeLayer.opacity ?? 100}%</span>
                      </div>
                      <input
                        id="studio-layer-opacity"
                        type="range"
                        min={0}
                        max={100}
                        disabled={activeLayer.id === 'bg'}
                        value={activeLayer.opacity ?? 100}
                        onChange={(e) => updateLayerProp(activeLayer.id, { opacity: Number(e.target.value) })}
                      />
                    </div>
                  </div>
                ) : null}

                <div className="studio__layer-list">
                  {[...layers].reverse().map((layer) => (
                    <div
                      key={layer.id}
                      className={`studio__layer-item${layer.id === activeLayerId ? ' is-selected' : ''}`}
                      onClick={() => setActiveLayerId(layer.id)}
                    >
                      <button
                        type="button"
                        className="studio__layer-vis"
                        onClick={(ev) => {
                          ev.stopPropagation();
                          updateLayerProp(layer.id, { visible: !layer.visible }, `Toggle ${layer.name}`);
                        }}
                        aria-label={layer.visible ? 'Hide layer' : 'Show layer'}
                      >
                        {layer.visible ? '👁' : '◌'}
                      </button>
                      <div className="studio__layer-meta">
                        <strong>{layer.name}</strong>
                        <span>{layer.type} · {layer.opacity ?? 100}%</span>
                      </div>
                      {layer.id !== 'bg' ? (
                        <div className="studio__layer-actions" onClick={(ev) => ev.stopPropagation()}>
                          <button type="button" onClick={() => moveLayer(layer.id, 1)} title="Move up">↑</button>
                          <button type="button" onClick={() => moveLayer(layer.id, -1)} title="Move down">↓</button>
                          <button type="button" onClick={() => duplicateLayer(layer.id)} title="Duplicate">⧉</button>
                          <button type="button" onClick={() => deleteLayer(layer.id)} title="Delete">✕</button>
                        </div>
                      ) : null}
                    </div>
                  ))}
                </div>
              </div>
            ) : null}

            {rightTab === 'history' ? (
              <div className="studio__history-list">
                {history.map((item, idx) => (
                  <button
                    key={item.id}
                    type="button"
                    className={`studio__history-item${idx === historyIdx ? ' is-active' : ''}`}
                    onClick={() => jumpToHistory(idx)}
                  >
                    <span>{idx + 1}.</span>
                    <strong>{item.label}</strong>
                  </button>
                ))}
              </div>
            ) : null}
          </div>
        </aside>
      </div>
    </div>,
    document.body,
  );
}
