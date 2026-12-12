/**
 * Pure canvas rendering, image adjustments, filter presets, histogram,
 * and multi-layer compositing engine for Photobooth Studio.
 */

export const DEFAULT_ADJUSTMENTS = {
  exposure: 0,
  brightness: 0,
  contrast: 0,
  highlights: 0,
  shadows: 0,
  saturation: 0,
  vibrance: 0,
  temperature: 0,
  tint: 0,
  hue: 0,
  sharpen: 0,
  clarity: 0,
  blur: 0,
  vignette: 0,
  grain: 0,
  sepia: 0,
  invert: 0,
};

export const DEFAULT_TRANSFORM = {
  rotate90: 0, // 0, 90, 180, 270
  straighten: 0, // -45 .. 45 deg
  flipH: false,
  flipV: false,
  crop: { x: 0, y: 0, w: 1, h: 1 },
};

export const BLEND_MODES = [
  { id: 'source-over', label: 'Normal' },
  { id: 'multiply', label: 'Multiply' },
  { id: 'screen', label: 'Screen' },
  { id: 'overlay', label: 'Overlay' },
  { id: 'soft-light', label: 'Soft Light' },
  { id: 'darken', label: 'Darken' },
  { id: 'lighten', label: 'Lighten' },
  { id: 'color-dodge', label: 'Color Dodge' },
];

export const FILTER_PRESETS = [
  { id: 'original', label: 'Original', patch: {} },
  {
    id: 'vivid',
    label: 'Vivid',
    patch: { contrast: 14, saturation: 24, vibrance: 32, clarity: 16 },
  },
  {
    id: 'warm_amber',
    label: 'Warm Amber',
    patch: { temperature: 36, warmth: 36, brightness: 6, contrast: 10, saturation: 14 },
  },
  {
    id: 'cool_teal',
    label: 'Cool Teal',
    patch: { temperature: -34, tint: -10, contrast: 12, clarity: 14, shadows: 14 },
  },
  {
    id: 'bw_noir',
    label: 'B&W Noir',
    patch: { saturation: -100, contrast: 32, clarity: 24, vignette: 28, shadows: -12 },
  },
  {
    id: 'selenium',
    label: 'Silver Selenium',
    patch: { saturation: -100, contrast: 20, exposure: 6, tint: -8, highlights: 14 },
  },
  {
    id: 'sepia_vintage',
    label: 'Sepia Vintage',
    patch: { sepia: 72, contrast: 10, brightness: 4, temperature: 18, vignette: 24, grain: 18 },
  },
  {
    id: 'matte_film',
    label: 'Matte Film',
    patch: { contrast: -14, shadows: 24, highlights: -16, saturation: -12, grain: 20 },
  },
  {
    id: 'kodak_gold',
    label: 'Kodak Gold',
    patch: { temperature: 24, vibrance: 26, shadows: 14, contrast: 12, grain: 14 },
  },
  {
    id: 'dramatic_fade',
    label: 'Dramatic Fade',
    patch: { clarity: 34, contrast: 22, saturation: -24, highlights: -22, vignette: 34 },
  },
  {
    id: 'crisp_hdr',
    label: 'Crisp HDR',
    patch: { clarity: 42, sharpen: 35, shadows: 28, highlights: -24, vibrance: 18 },
  },
  {
    id: 'high_key',
    label: 'High Key',
    patch: { exposure: 22, brightness: 14, highlights: 16, shadows: 24, saturation: -8 },
  },
];

function clampByte(n) {
  return n < 0 ? 0 : n > 255 ? 255 : n | 0;
}

/**
 * Computes source dimensions after applying 90-degree rotation steps.
 */
export function getOrientedDimensions(imgWidth, imgHeight, rotate90 = 0) {
  const rot = ((rotate90 % 360) + 360) % 360;
  if (rot === 90 || rot === 270) {
    return { width: imgHeight, height: imgWidth };
  }
  return { width: imgWidth, height: imgHeight };
}

/**
 * Renders sourceImg with transform (rotate, flip, straighten, crop) into an offscreen canvas.
 */
export function renderTransformedBase(sourceImg, transform, maxDim = 0) {
  const t = { ...DEFAULT_TRANSFORM, ...(transform || {}) };
  const crop = t.crop || { x: 0, y: 0, w: 1, h: 1 };
  const srcW = sourceImg.naturalWidth || sourceImg.width;
  const srcH = sourceImg.naturalHeight || sourceImg.height;
  const oriented = getOrientedDimensions(srcW, srcH, t.rotate90);

  // First draw rotated + flipped + straightened full frame
  let scale = 1;
  if (maxDim > 0) {
    const largest = Math.max(oriented.width * crop.w, oriented.height * crop.h);
    if (largest > maxDim) {
      scale = maxDim / largest;
    }
  }

  const workW = Math.max(1, Math.round(oriented.width * scale));
  const workH = Math.max(1, Math.round(oriented.height * scale));
  const workCanvas = document.createElement('canvas');
  workCanvas.width = workW;
  workCanvas.height = workH;
  const wctx = workCanvas.getContext('2d', { willReadFrequently: true });

  wctx.save();
  wctx.translate(workW / 2, workH / 2);
  if (t.flipH || t.flipV) {
    wctx.scale(t.flipH ? -1 : 1, t.flipV ? -1 : 1);
  }
  const rad90 = ((t.rotate90 || 0) * Math.PI) / 180;
  const radStraight = ((t.straighten || 0) * Math.PI) / 180;
  wctx.rotate(rad90 + radStraight);

  if (Math.abs(t.straighten || 0) > 0.05) {
    // Auto zoom slightly when straightening to avoid black border triangles
    const a = Math.abs(radStraight);
    const zoomFix = Math.cos(a) + Math.sin(a) * Math.max(workW / workH, workH / workW);
    wctx.scale(zoomFix, zoomFix);
  }

  const drawW = srcW * scale;
  const drawH = srcH * scale;
  wctx.drawImage(sourceImg, -drawW / 2, -drawH / 2, drawW, drawH);
  wctx.restore();

  // Extract crop rectangle
  const cx = Math.max(0, Math.min(workW - 1, Math.round(crop.x * workW)));
  const cy = Math.max(0, Math.min(workH - 1, Math.round(crop.y * workH)));
  const cw = Math.max(2, Math.min(workW - cx, Math.round(crop.w * workW)));
  const ch = Math.max(2, Math.min(workH - cy, Math.round(crop.h * workH)));

  if (cx === 0 && cy === 0 && cw === workW && ch === workH) {
    return workCanvas;
  }

  const cropped = document.createElement('canvas');
  cropped.width = cw;
  cropped.height = ch;
  const cctx = cropped.getContext('2d', { willReadFrequently: true });
  cctx.drawImage(workCanvas, cx, cy, cw, ch, 0, 0, cw, ch);
  return cropped;
}

/**
 * Applies Photoshop-style adjustments (Exposure, Brightness, Contrast, Highlights,
 * Shadows, Saturation, Vibrance, Temperature, Tint, Hue, Clarity, Sharpen, Blur,
 * Vignette, Grain, Sepia, Invert) onto a newly created canvas.
 */
export function applyAdjustmentsToCanvas(baseCanvas, rawAdj) {
  const adj = { ...DEFAULT_ADJUSTMENTS, ...(rawAdj || {}) };
  const w = baseCanvas.width;
  const h = baseCanvas.height;
  const out = document.createElement('canvas');
  out.width = w;
  out.height = h;
  const ctx = out.getContext('2d', { willReadFrequently: true });

  // Fast native CSS filter pass for global brightness/contrast/sat/hue/sepia/blur/invert
  const expBright = Math.pow(2, adj.exposure / 65);
  const brightPct = Math.max(10, Math.round((100 + adj.brightness) * expBright));
  const contrastPct = Math.max(10, 100 + adj.contrast);
  const satPct = Math.max(0, 100 + adj.saturation);
  const parts = [
    `brightness(${brightPct}%)`,
    `contrast(${contrastPct}%)`,
    `saturate(${satPct}%)`,
  ];
  if (adj.hue) parts.push(`hue-rotate(${adj.hue}deg)`);
  if (adj.sepia > 0) parts.push(`sepia(${adj.sepia}%)`);
  if (adj.blur > 0) parts.push(`blur(${(adj.blur * 0.6).toFixed(1)}px)`);
  if (adj.invert > 0) parts.push(`invert(100%)`);

  ctx.filter = parts.join(' ');
  ctx.drawImage(baseCanvas, 0, 0, w, h);
  ctx.filter = 'none';

  const needsPixelPass =
    adj.highlights !== 0 ||
    adj.shadows !== 0 ||
    adj.vibrance !== 0 ||
    adj.temperature !== 0 ||
    adj.tint !== 0 ||
    adj.clarity !== 0 ||
    adj.grain > 0;

  if (needsPixelPass) {
    const imgData = ctx.getImageData(0, 0, w, h);
    const data = imgData.data;

    // Optional unsharp-like local clarity buffer if clarity != 0 or sharpen > 0
    let srcCopy = null;
    if (adj.clarity !== 0) {
      srcCopy = new Uint8ClampedArray(data);
    }

    const tempShift = adj.temperature * 0.55;
    const tintShift = adj.tint * 0.45;
    const vibFactor = adj.vibrance / 100;
    const shadowAmt = adj.shadows * 0.65;
    const highAmt = adj.highlights * 0.65;
    const grainAmp = adj.grain * 0.45;

    for (let i = 0; i < data.length; i += 4) {
      let r = data[i];
      let g = data[i + 1];
      let b = data[i + 2];

      // Temperature & Tint white balance
      if (tempShift !== 0 || tintShift !== 0) {
        r += tempShift;
        b -= tempShift;
        g -= tintShift;
        r += tintShift * 0.4;
        b += tintShift * 0.4;
      }

      // Highlights & Shadows tonal recovery
      if (shadowAmt !== 0 || highAmt !== 0) {
        const luma = (0.299 * r + 0.587 * g + 0.114 * b) / 255;
        if (shadowAmt !== 0) {
          const sMask = Math.pow(Math.max(0, 1 - luma * 1.45), 1.6);
          const delta = shadowAmt * sMask;
          r += delta;
          g += delta;
          b += delta;
        }
        if (highAmt !== 0) {
          const hMask = Math.pow(Math.max(0, (luma - 0.35) / 0.65), 1.5);
          const delta = highAmt * hMask;
          r += delta;
          g += delta;
          b += delta;
        }
      }

      // Vibrance (boost muted colors without clipping saturated skin tones)
      if (vibFactor !== 0) {
        const maxC = Math.max(r, g, b);
        const minC = Math.min(r, g, b);
        const avg = (r + g + b) / 3;
        const satNorm = maxC > 0 ? (maxC - minC) / 255 : 0;
        const amt = vibFactor * (1 - satNorm) * 1.1;
        r += (r - avg) * amt;
        g += (g - avg) * amt;
        b += (b - avg) * amt;
      }

      // Clarity (midtone punch)
      if (srcCopy && adj.clarity !== 0) {
        const luma = (0.299 * r + 0.587 * g + 0.114 * b) / 255;
        const midMask = 1 - Math.abs(luma - 0.5) * 2;
        const factor = 1 + (adj.clarity / 160) * midMask;
        r = 128 + (r - 128) * factor;
        g = 128 + (g - 128) * factor;
        b = 128 + (b - 128) * factor;
      }

      // Film grain
      if (grainAmp > 0) {
        const n = (Math.random() - 0.5) * grainAmp;
        r += n;
        g += n;
        b += n;
      }

      data[i] = clampByte(r);
      data[i + 1] = clampByte(g);
      data[i + 2] = clampByte(b);
    }
    ctx.putImageData(imgData, 0, 0);
  }

  // Sharpen convolution pass (fast 3x3 unsharp kernel)
  if (adj.sharpen > 0 && w > 4 && h > 4) {
    applySharpenPass(ctx, w, h, adj.sharpen / 100);
  }

  // Vignette radial overlay
  if (adj.vignette > 0) {
    const cx = w / 2;
    const cy = h / 2;
    const maxR = Math.hypot(cx, cy);
    const grad = ctx.createRadialGradient(cx, cy, maxR * 0.35, cx, cy, maxR * 1.02);
    const alpha = Math.min(0.88, (adj.vignette / 100) * 0.78);
    grad.addColorStop(0, 'rgba(0,0,0,0)');
    grad.addColorStop(0.65, `rgba(0,0,0,${(alpha * 0.28).toFixed(3)})`);
    grad.addColorStop(1, `rgba(0,0,0,${alpha.toFixed(3)})`);
    ctx.fillStyle = grad;
    ctx.fillRect(0, 0, w, h);
  }

  return out;
}

function applySharpenPass(ctx, w, h, amount) {
  const imgData = ctx.getImageData(0, 0, w, h);
  const src = new Uint8ClampedArray(imgData.data);
  const dst = imgData.data;
  const strength = Math.min(1.8, amount * 1.35);

  for (let y = 1; y < h - 1; y++) {
    for (let x = 1; x < w - 1; x++) {
      const idx = (y * w + x) * 4;
      const up = idx - w * 4;
      const dn = idx + w * 4;
      const lf = idx - 4;
      const rt = idx + 4;
      for (let c = 0; c < 3; c++) {
        const blur4 = (src[up + c] + src[dn + c] + src[lf + c] + src[rt + c]) * 0.25;
        dst[idx + c] = clampByte(src[idx + c] + (src[idx + c] - blur4) * strength);
      }
    }
  }
  ctx.putImageData(imgData, 0, 0);
}

/**
 * Draws a vector/raster layer stack onto targetCanvas over baseCanvas.
 */
export function compositeStudioScene(targetCanvas, baseCanvas, layers, compareState = null) {
  const w = baseCanvas.width;
  const h = baseCanvas.height;
  if (targetCanvas.width !== w) targetCanvas.width = w;
  if (targetCanvas.height !== h) targetCanvas.height = h;
  const ctx = targetCanvas.getContext('2d');
  ctx.clearRect(0, 0, w, h);

  // If holding "compare original" without split
  if (compareState?.mode === 'full' && compareState.originalCanvas) {
    ctx.drawImage(compareState.originalCanvas, 0, 0, w, h);
    return;
  }

  ctx.drawImage(baseCanvas, 0, 0, w, h);

  for (const layer of layers) {
    if (!layer || !layer.visible || layer.type === 'image') continue;
    ctx.save();
    ctx.globalAlpha = Math.max(0, Math.min(1, (layer.opacity ?? 100) / 100));
    ctx.globalCompositeOperation = layer.blendMode || 'source-over';

    if (layer.type === 'paint' && layer.canvas) {
      ctx.drawImage(layer.canvas, 0, 0, w, h);
    } else if (layer.type === 'shape') {
      drawShapeLayer(ctx, layer, w, h);
    } else if (layer.type === 'text') {
      drawTextLayer(ctx, layer, w, h);
    }
    ctx.restore();
  }

  // Split compare wipe on left side
  if (compareState?.mode === 'split' && compareState.originalCanvas) {
    const splitPx = Math.max(0, Math.min(w, Math.round((compareState.splitX ?? 0.5) * w)));
    ctx.save();
    ctx.beginPath();
    ctx.rect(0, 0, splitPx, h);
    ctx.clip();
    ctx.drawImage(compareState.originalCanvas, 0, 0, w, h);
    ctx.restore();
  }
}

function drawShapeLayer(ctx, layer, w, h) {
  const x1 = (layer.x1 ?? 0.25) * w;
  const y1 = (layer.y1 ?? 0.25) * h;
  const x2 = (layer.x2 ?? 0.75) * w;
  const y2 = (layer.y2 ?? 0.75) * h;
  const rx = Math.min(x1, x2);
  const ry = Math.min(y1, y2);
  const rw = Math.abs(x2 - x1);
  const rh = Math.abs(y2 - y1);

  const scaleStroke = Math.max(1, (layer.strokeWidth || 4) * (w / 1000));
  ctx.lineWidth = scaleStroke;
  ctx.strokeStyle = layer.color || '#ff385c';
  ctx.fillStyle = layer.fillColor || 'rgba(255, 56, 92, 0.2)';
  ctx.lineCap = 'round';
  ctx.lineJoin = 'round';

  if (layer.shape === 'rect') {
    if (layer.filled) ctx.fillRect(rx, ry, rw, rh);
    ctx.strokeRect(rx, ry, rw, rh);
  } else if (layer.shape === 'circle') {
    ctx.beginPath();
    ctx.ellipse(rx + rw / 2, ry + rh / 2, Math.max(1, rw / 2), Math.max(1, rh / 2), 0, 0, Math.PI * 2);
    if (layer.filled) ctx.fill();
    ctx.stroke();
  } else if (layer.shape === 'line' || layer.shape === 'arrow') {
    ctx.beginPath();
    ctx.moveTo(x1, y1);
    ctx.lineTo(x2, y2);
    ctx.stroke();
    if (layer.shape === 'arrow') {
      const angle = Math.atan2(y2 - y1, x2 - x1);
      const headLen = Math.max(14, scaleStroke * 3.8);
      ctx.beginPath();
      ctx.moveTo(x2, y2);
      ctx.lineTo(x2 - headLen * Math.cos(angle - Math.PI / 6), y2 - headLen * Math.sin(angle - Math.PI / 6));
      ctx.moveTo(x2, y2);
      ctx.lineTo(x2 - headLen * Math.cos(angle + Math.PI / 6), y2 - headLen * Math.sin(angle + Math.PI / 6));
      ctx.stroke();
    }
  }
}

function drawTextLayer(ctx, layer, w, h) {
  const fontSize = Math.max(12, Math.round(((layer.fontSize || 48) / 1000) * w));
  const weight = layer.bold ? '700' : '500';
  const style = layer.italic ? 'italic ' : '';
  const family =
    layer.fontFamily === 'serif'
      ? 'Georgia, "Fraunces", serif'
      : layer.fontFamily === 'mono'
        ? '"JetBrains Mono", monospace'
        : '"Plus Jakarta Sans", system-ui, sans-serif';
  ctx.font = `${style}${weight} ${fontSize}px ${family}`;
  ctx.textAlign = layer.align || 'center';
  ctx.textBaseline = 'middle';

  const px = (layer.x ?? 0.5) * w;
  const py = (layer.y ?? 0.5) * h;
  const lines = String(layer.text || 'Text').split('\n');
  const lineH = fontSize * 1.2;
  const startY = py - ((lines.length - 1) * lineH) / 2;

  if (layer.shadow !== false) {
    ctx.shadowColor = 'rgba(0,0,0,0.45)';
    ctx.shadowBlur = Math.max(2, fontSize * 0.14);
    ctx.shadowOffsetY = Math.max(1, fontSize * 0.05);
  }
  ctx.fillStyle = layer.color || '#ffffff';
  lines.forEach((ln, idx) => {
    ctx.fillText(ln, px, startY + idx * lineH);
  });
}

/**
 * Computes auto-enhance adjustment suggestions by sampling luminance percentiles.
 */
export function computeAutoEnhance(baseCanvas) {
  const w = Math.min(256, baseCanvas.width);
  const h = Math.min(256, baseCanvas.height);
  const probe = document.createElement('canvas');
  probe.width = w;
  probe.height = h;
  const pctx = probe.getContext('2d');
  pctx.drawImage(baseCanvas, 0, 0, w, h);
  const data = pctx.getImageData(0, 0, w, h).data;

  let sumLuma = 0;
  let sumSat = 0;
  const count = data.length / 4;
  for (let i = 0; i < data.length; i += 4) {
    const r = data[i];
    const g = data[i + 1];
    const b = data[i + 2];
    const luma = (0.299 * r + 0.587 * g + 0.114 * b) / 255;
    sumLuma += luma;
    const maxC = Math.max(r, g, b);
    const minC = Math.min(r, g, b);
    sumSat += maxC > 0 ? (maxC - minC) / maxC : 0;
  }
  const avgLuma = sumLuma / Math.max(1, count);
  const avgSat = sumSat / Math.max(1, count);
  const exposure = Math.round(Math.max(-24, Math.min(28, (0.48 - avgLuma) * 55)));
  const vibrance = avgSat < 0.35 ? 24 : 12;

  return {
    ...DEFAULT_ADJUSTMENTS,
    exposure,
    contrast: 14,
    highlights: -12,
    shadows: 16,
    vibrance,
    clarity: 12,
    sharpen: 15,
  };
}

/**
 * Draws an RGB + Luma histogram onto a small preview canvas.
 */
export function drawHistogram(histCanvas, sourceCanvas) {
  if (!histCanvas || !sourceCanvas) return;
  const w = histCanvas.width;
  const h = histCanvas.height;
  const ctx = histCanvas.getContext('2d');
  ctx.clearRect(0, 0, w, h);

  const sample = document.createElement('canvas');
  const sw = Math.min(180, sourceCanvas.width);
  const sh = Math.min(180, sourceCanvas.height);
  sample.width = sw;
  sample.height = sh;
  const sctx = sample.getContext('2d');
  sctx.drawImage(sourceCanvas, 0, 0, sw, sh);
  const data = sctx.getImageData(0, 0, sw, sh).data;

  const bins = 64;
  const rBins = new Uint32Array(bins);
  const gBins = new Uint32Array(bins);
  const bBins = new Uint32Array(bins);
  for (let i = 0; i < data.length; i += 4) {
    rBins[(data[i] >> 2) & 63]++;
    gBins[(data[i + 1] >> 2) & 63]++;
    bBins[(data[i + 2] >> 2) & 63]++;
  }
  let maxVal = 1;
  for (let i = 1; i < bins - 1; i++) {
    if (rBins[i] > maxVal) maxVal = rBins[i];
    if (gBins[i] > maxVal) maxVal = gBins[i];
    if (bBins[i] > maxVal) maxVal = bBins[i];
  }

  const drawChannel = (arr, fill) => {
    ctx.beginPath();
    ctx.moveTo(0, h);
    for (let i = 0; i < bins; i++) {
      const x = (i / (bins - 1)) * w;
      const y = h - Math.min(1, arr[i] / maxVal) * (h - 4);
      ctx.lineTo(x, y);
    }
    ctx.lineTo(w, h);
    ctx.closePath();
    ctx.fillStyle = fill;
    ctx.fill();
  };

  ctx.globalCompositeOperation = 'screen';
  drawChannel(rBins, 'rgba(255, 86, 108, 0.55)');
  drawChannel(gBins, 'rgba(78, 224, 152, 0.55)');
  drawChannel(bBins, 'rgba(92, 168, 255, 0.55)');
  ctx.globalCompositeOperation = 'source-over';
}
