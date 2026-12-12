import React from 'react';

const PATHS = {
  home: (
    <>
      <path d="M3.5 10.6 12 3.5l8.5 7.1V21H3.5v-10.4Z" />
      <path d="M9.5 21v-6.5h5V21" />
    </>
  ),
  albums: (
    <>
      <path d="M12 3.5 3.5 7.8 12 12l8.5-4.2L12 3.5Z" />
      <path d="M3.5 12.2 12 16.5l8.5-4.3" />
      <path d="M3.5 16.6 12 20.9l8.5-4.3" />
    </>
  ),
  people: (
    <>
      <circle cx="9" cy="8.2" r="3.3" />
      <path d="M3.4 19.2c.6-3.3 3-5.2 5.6-5.2s5 1.9 5.6 5.2" />
      <path d="M16.4 5.7a3.1 3.1 0 0 1 0 5.9" />
      <path d="M17.4 14.3c2.4.7 4 2.6 4.5 5.2" />
    </>
  ),
  timeline: (
    <>
      <path d="M4 12h16" />
      <circle cx="8" cy="12" r="1.9" fill="currentColor" stroke="none" />
      <circle cx="16" cy="12" r="1.9" fill="currentColor" stroke="none" />
      <path d="M12 9.2v5.6" />
    </>
  ),
  map: (
    <>
      <path d="M3.5 7.6 8.2 4h7.6l4.7 3.6v12.2L16.2 19l-8 3.4v-13.8Z" />
      <path d="M8.2 4v13.4M16.2 7.6v13.4" />
    </>
  ),
  search: (
    <>
      <circle cx="10.8" cy="10.8" r="6.2" />
      <path d="m16 16 4.2 4.2" />
    </>
  ),
  plus: <path d="M12 5v14M5 12h14" />,
  upload: (
    <>
      <path d="M12 16V4" />
      <path d="m7 9 5-5 5 5" />
      <path d="M5 16v4h14v-4" />
    </>
  ),
  folder: (
    <>
      <path d="M3.5 7.2a2 2 0 0 1 2-2h3.7l2 2.5h7.6a2 2 0 0 1 2 2V17a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2V7.2Z" />
    </>
  ),
  heart: (
    <path d="M12 20s-7.2-4.5-7.2-9.2A4.3 4.3 0 0 1 12 7.2a4.3 4.3 0 0 1 7.2 3.6C19.2 15.5 12 20 12 20Z" />
  ),
  heartFill: (
    <path
      d="M12 20.2s-7.4-4.6-7.4-9.4A4.4 4.4 0 0 1 12 7.1a4.4 4.4 0 0 1 7.4 3.7c0 4.8-7.4 9.4-7.4 9.4Z"
      fill="currentColor"
      stroke="none"
    />
  ),
  share: (
    <>
      <circle cx="18" cy="5.5" r="2.6" />
      <circle cx="6" cy="12" r="2.6" />
      <circle cx="18" cy="18.5" r="2.6" />
      <path d="m8.3 10.8 7.4-4.2M8.3 13.2l7.4 4.2" />
    </>
  ),
  download: (
    <>
      <path d="M12 4v11" />
      <path d="m7.5 10.5 4.5 4.5 4.5-4.5" />
      <path d="M5 19h14" />
    </>
  ),
  close: <path d="m6 6 12 12M18 6 6 18" />,
  trash: (
    <>
      <path d="M4 7h16" />
      <path d="M9.5 7V5h5v2" />
      <path d="m6.5 7 .7 12h9.6l.7-12" />
      <path d="M10 11v5.5M14 11v5.5" />
    </>
  ),
  arrow: (
    <>
      <path d="M5 12h14" />
      <path d="m13 6 6 6-6 6" />
    </>
  ),
  back: (
    <>
      <path d="M19 12H5" />
      <path d="m11 6-6 6 6 6" />
    </>
  ),
  sparkle: (
    <path d="M12 3.5l1.7 5.1 5.1 1.7-5.1 1.7L12 17.1l-1.7-5.1L5.2 10.3l5.1-1.7L12 3.5Z" />
  ),
  pin: (
    <>
      <path d="M12 21s6.5-6.1 6.5-11a6.5 6.5 0 1 0-13 0c0 4.9 6.5 11 6.5 11Z" />
      <circle cx="12" cy="10" r="2.4" />
    </>
  ),
  users: (
    <>
      <circle cx="9" cy="8.5" r="3.2" />
      <path d="M3.2 19.2c.6-3.3 3-5.3 5.8-5.3s5.2 2 5.8 5.3" />
      <path d="M16.4 5.8a3.1 3.1 0 0 1 0 5.8" />
      <path d="M17.6 14.6c2.3.7 3.8 2.6 4.3 5.1" />
    </>
  ),
  check: <path d="m5 12.5 4.3 4.3L19 7" />,
  image: (
    <>
      <rect x="3.5" y="4.5" width="17" height="15" rx="2" />
      <circle cx="9" cy="10" r="1.6" />
      <path d="m4.5 17 4.2-4 3 3 2.6-2.4 4.2 3.9" />
    </>
  ),
  bell: (
    <>
      <path d="M6 17h12" />
      <path d="M9.5 17a2.5 2.5 0 0 1 5 0" />
      <path d="M10 20h4" />
    </>
  ),
  calendar: (
    <>
      <rect x="4" y="5.5" width="16" height="15" rx="2" />
      <path d="M8 3.5v4M16 3.5v4M4 10.5h16" />
    </>
  ),
  more: (
    <>
      <circle cx="5" cy="12" r="1.4" fill="currentColor" stroke="none" />
      <circle cx="12" cy="12" r="1.4" fill="currentColor" stroke="none" />
      <circle cx="19" cy="12" r="1.4" fill="currentColor" stroke="none" />
    </>
  ),
  // A spinning arc; the icon class adds the rotation.
  loader: <path d="M21 12a9 9 0 1 1-6.6-8.6" />,
  settings: (
    <>
      <circle cx="12" cy="12" r="3" />
      <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.6.85 1 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z" />
    </>
  ),
  video: (
    <>
      <rect x="3" y="5.5" width="14" height="13" rx="2" />
      <path d="m17 10 4-2.5v9L17 14" />
    </>
  ),
  tag: (
    <>
      <path d="M20.59 13.41 13.42 20.58a2 2 0 0 1-2.83 0L3 13V4h9l8.59 8.59a2 2 0 0 1 0 2.82Z" />
      <circle cx="7.5" cy="7.5" r="1.4" fill="currentColor" stroke="none" />
    </>
  ),
};

export default function Icon({ name, size = 20, className = '', style, ...rest }) {
  const paths = PATHS[name];
  if (!paths) return null;

  return (
    <svg
      className={`icon ${className}`.trim()}
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      style={style}
      {...rest}
    >
      {paths}
    </svg>
  );
}

export { PATHS as ICONS, Icon };