import { useEffect, useId, useRef } from 'react';
import { createPortal } from 'react-dom';
import Icon from './Icon';

const FOCUSABLE = [
  'a[href]',
  'button:not([disabled])',
  'textarea:not([disabled])',
  'input:not([disabled])',
  'select:not([disabled])',
  '[tabindex]:not([tabindex="-1"])',
].join(',');

/**
 * Modal dialog rendered in a portal.
 * - Esc closes
 * - backdrop click closes
 * - Tab/Shift+Tab are trapped inside
 * - focus is restored to the trigger on close
 * - body scroll is locked while open
 */
export default function Modal({
  open,
  onClose,
  title,
  description,
  children,
  footer,
  className = '',
  showClose = true,
  closeLabel = 'Close',
  id,
}) {
  const generatedId = useId();
  const modalId = id || `photobooth-modal-${generatedId}`;
  const dialogRef = useRef(null);
  const previouslyFocused = useRef(null);
  const onCloseRef = useRef(onClose);

  useEffect(() => {
    onCloseRef.current = onClose;
  }, [onClose]);

  useEffect(() => {
    if (!open) return undefined;

    previouslyFocused.current = document.activeElement;
    const dialog = dialogRef.current;
    if (dialog) dialog.focus();

    const onKeyDown = (event) => {
      if (event.key === 'Escape') {
        event.stopPropagation();
        onCloseRef.current?.();
        return;
      }
      if (event.key !== 'Tab' || !dialog) return;

      const focusable = Array.from(dialog.querySelectorAll(FOCUSABLE)).filter(
        (element) => element.offsetParent !== null || element === document.activeElement,
      );
      if (focusable.length === 0) {
        event.preventDefault();
        dialog.focus();
        return;
      }

      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      const active = document.activeElement;

      if (event.shiftKey && (active === first || active === dialog)) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && active === last) {
        event.preventDefault();
        first.focus();
      }
    };

    document.addEventListener('keydown', onKeyDown, true);
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';

    return () => {
      document.removeEventListener('keydown', onKeyDown, true);
      document.body.style.overflow = previousOverflow;
      const target = previouslyFocused.current;
      if (target && typeof target.focus === 'function' && target !== document.body) {
        target.focus();
      }
    };
  }, [open]);

  if (!open) return null;

  return createPortal(
    <div
      className="modal-backdrop"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onCloseRef.current?.();
      }}
    >
      <div
        ref={dialogRef}
        id={modalId}
        className={`modal ${className}`.trim()}
        role="dialog"
        aria-modal="true"
        aria-labelledby={title ? `${modalId}-title` : undefined}
        tabIndex={-1}
      >
        {(title || showClose) && (
          <div className="modal__head">
            <div style={{ minWidth: 0 }}>
              {title && <h2 id={`${modalId}-title`}>{title}</h2>}
              {description && <p>{description}</p>}
            </div>
            {showClose && (
              <button
                type="button"
                className="modal__close"
                onClick={onCloseRef.current}
                aria-label={closeLabel}
              >
                <Icon name="close" size={18} />
              </button>
            )}
          </div>
        )}
        {children && <div className="modal__body">{children}</div>}
        {footer && <div className="modal__foot">{footer}</div>}
      </div>
    </div>,
    document.body,
  );
}

export { Modal };