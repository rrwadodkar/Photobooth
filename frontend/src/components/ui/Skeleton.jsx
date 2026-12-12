import React from 'react';

/** A single shimmering placeholder block. */
export function Skeleton({ className = '', width = '100%', height = 16, style, ...rest }) {
  return (
    <div
      className={`skeleton ${className}`.trim()}
      style={{ width, height, ...style }}
      aria-hidden="true"
      {...rest}
    />
  );
}

/** Stacked lines of placeholder text. */
export function SkeletonText({ lines = 1, className = '' }) {
  return (
    <div className={`skeleton-text ${className}`.trim()} aria-hidden="true">
      {Array.from({ length: lines }).map((_, index) => (
        <Skeleton
          key={index}
          height={14}
          style={{ marginBottom: index === lines - 1 ? 0 : 8, width: index === lines - 1 ? '72%' : '100%' }}
        />
      ))}
    </div>
  );
}

/** Card-shaped placeholder with a cover block and two text rows. */
export function SkeletonCard({ className = '' }) {
  return (
    <div className={`skeleton-card ${className}`.trim()} aria-hidden="true">
      <Skeleton height={150} style={{ borderRadius: 0 }} />
      <div style={{ padding: 14, display: 'grid', gap: 8 }}>
        <Skeleton height={14} width="60%" />
        <Skeleton height={12} />
      </div>
    </div>
  );
}

export default Skeleton;