import { useRef, useState } from 'react';
import Icon from './Icon';

/**
 * Accessible drag-and-drop file picker.
 * Calls `onFiles(files)` with the selected image files. Click, Enter/Space,
 * and drag-and-drop all work; the native file input is hidden but kept alive
 * so the same picker can be reopened.
 */
export default function Dropzone({
  onFiles,
  accept = 'image/*,video/*,.mkv,.avi,.mov,.3gp',
  multiple = true,
  maxFiles,
  disabled = false,
  className = '',
  label = 'Drop photos or videos here',
  hint = 'or browse from your computer',
  onExceeded,
  children,
}) {
  const inputRef = useRef(null);
  const [isOver, setIsOver] = useState(false);

  const openPicker = () => {
    if (!disabled) inputRef.current?.click();
  };

  const emit = (fileList) => {
    const files = Array.from(fileList || []);
    if (files.length === 0) return;

    const accepted = accept === 'image/*'
      ? files.filter((file) => file.type.startsWith('image/'))
      : files;
    const selected = maxFiles ? accepted.slice(0, maxFiles) : accepted;

    if (maxFiles && accepted.length > maxFiles) {
      onExceeded?.(accepted.slice(maxFiles));
    }
    if (selected.length > 0) onFiles?.(selected);
  };

  return (
    <div
      className={`dropzone ${isOver ? 'is-over' : ''} ${disabled ? 'is-disabled' : ''} ${className}`.trim()}
      role="button"
      tabIndex={disabled ? -1 : 0}
      aria-label={label}
      aria-disabled={disabled || undefined}
      onClick={openPicker}
      onKeyDown={(event) => {
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault();
          openPicker();
        }
      }}
      onDragOver={(event) => {
        event.preventDefault();
        if (!disabled) setIsOver(true);
      }}
      onDragEnter={(event) => {
        event.preventDefault();
        if (!disabled) setIsOver(true);
      }}
      onDragLeave={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) setIsOver(false);
      }}
      onDrop={(event) => {
        event.preventDefault();
        setIsOver(false);
        emit(event.dataTransfer?.files);
      }}
    >
      <input
        ref={inputRef}
        type="file"
        accept={accept}
        multiple={multiple}
        hidden
        disabled={disabled}
        onChange={(event) => {
          emit(event.target.files);
          event.target.value = '';
        }}
      />

      {children || (
        <>
          <div className="dropzone__icon">
            <Icon name="image" size={24} />
          </div>
          <h3>{label}</h3>
          <p>{hint}</p>
          <span className="btn btn--dark btn--sm" aria-hidden="true">
            Choose photos
          </span>
          <span className="sr-only">Choose photos from your device</span>
        </>
      )}
    </div>
  );
}

export { Dropzone };