import { useEffect, useState } from 'react';

function initialsFor(name) {
  const parts = (name || '').trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return '?';
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
  return `${parts[0][0]}${parts[parts.length - 1][0]}`.toUpperCase();
}

/**
 * Avatar with a real image when available and a deterministic initials
 * fallback (never a remote placeholder). `size` is applied in pixels.
 */
export default function Avatar({
  src,
  name = '',
  size = 36,
  className = '',
  alt,
  ...rest
}) {
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    setFailed(false);
  }, [src]);
  const showImage = Boolean(src) && !failed;
  const initials = initialsFor(name);

  if (showImage) {
    return (
      <img
        className={`avatar ${className}`.trim()}
        src={src}
        alt={alt || name}
        width={size}
        height={size}
        loading="lazy"
        onError={() => setFailed(true)}
        {...rest}
      />
    );
  }

  return (
    <span
      className={`avatar avatar--initials ${className}`.trim()}
      style={{ width: size, height: size, fontSize: Math.max(10, Math.round(size * 0.36)) }}
      aria-hidden="true"
    >
      {initials}
    </span>
  );
}

export { Avatar };