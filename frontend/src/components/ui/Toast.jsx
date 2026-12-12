import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import Icon from './Icon';

const ToastContext = createContext(null);

/**
 * Toast provider. `showToast(message, { tone, duration })` pushes a toast into
 * a portal-managed stack. Returns the toast id.
 */
export function ToastProvider({ children, duration = 2600 }) {
  const [toasts, setToasts] = useState([]);
  const counter = useRef(0);
  const timers = useRef(new Map());

  const dismiss = useCallback((id) => {
    setToasts((previous) => previous.filter((toast) => toast.id !== id));
    const timer = timers.current.get(id);
    if (timer) {
      clearTimeout(timer);
      timers.current.delete(id);
    }
  }, []);

  const showToast = useCallback(
    (message, options = {}) => {
      const id = ++counter.current;
      const tone = options.tone || 'success';
      const timeout = options.duration ?? duration;

      setToasts((previous) => [...previous, { id, message, tone }]);

      if (timeout !== 0 && timeout != null) {
        const timer = setTimeout(() => dismiss(id), timeout);
        timers.current.set(id, timer);
      }

      return id;
    },
    [dismiss, duration],
  );

  useEffect(() => {
    const activeTimers = timers.current;
    return () => {
      activeTimers.forEach((timer) => clearTimeout(timer));
      activeTimers.clear();
    };
  }, []);

  const value = useMemo(() => ({ showToast, toast: showToast, dismiss }), [showToast, dismiss]);

  return (
    <ToastContext.Provider value={value}>
      {children}
      {createPortal(
        <div className="toast-stack" aria-live="polite" aria-atomic="false">
          {toasts.map((toast) => (
            <div key={toast.id} className={`toast toast--show toast--${toast.tone}`} role="status">
              <Icon name={toast.tone === 'error' ? 'close' : 'check'} size={17} />
              <span>{toast.message}</span>
              <button
                type="button"
                className="toast__close"
                onClick={() => dismiss(toast.id)}
                aria-label="Dismiss notification"
              >
                <Icon name="close" size={14} />
              </button>
            </div>
          ))}
        </div>,
        document.body,
      )}
    </ToastContext.Provider>
  );
}

export function useToast() {
  const context = useContext(ToastContext);
  if (!context) {
    throw new Error('useToast must be used within a ToastProvider');
  }
  return context;
}

/** Standalone single toast (no provider required). */
export function Toast({ message = '', onClose, tone = 'success', show = true }) {
  if (!show) return null;
  return (
    <div className={`toast toast--show toast--${tone}`} role="status">
      <Icon name={tone === 'error' ? 'close' : 'check'} size={17} />
      <span>{message}</span>
      {onClose && (
        <button type="button" className="toast__close" onClick={onClose} aria-label="Dismiss notification">
          <Icon name="close" size={14} />
        </button>
      )}
    </div>
  );
}

export default ToastProvider;