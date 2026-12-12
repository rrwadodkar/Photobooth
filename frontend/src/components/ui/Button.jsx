import React, { forwardRef } from 'react';
import Icon from './Icon';

const VARIANT_CLASSES = {
  dark: 'btn--dark',
  red: 'btn--red',
  ghost: 'btn--ghost',
  light: 'btn--light',
  glass: 'btn--glass',
};

/**
 * Prototype-styled button.
 * variant: dark | red | ghost | light | glass (default: dark)
 * size: sm | md | lg (only `sm` is a distinct class in the prototype)
 * block: full width
 */
const Button = forwardRef(function Button(
  {
    variant = 'dark',
    size,
    block = false,
    loading = false,
    className = '',
    children,
    icon,
    iconClassName = '',
    type = 'button',
    disabled,
    ...rest
  },
  ref,
) {
  const classes = [
    'btn',
    VARIANT_CLASSES[variant] || '',
    variant === 'sm' ? 'btn--sm' : '',
    size === 'sm' ? 'btn--sm' : '',
    block ? 'btn--block' : '',
    className,
  ]
    .filter(Boolean)
    .join(' ');

  return (
    <button
      ref={ref}
      type={type}
      className={classes}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      {...rest}
    >
      {loading && <Icon name="loader" size={16} className={`icon--spin ${iconClassName}`.trim()} />}
      {icon && !loading && (
        <span className="btn__icon" aria-hidden="true">
          {icon}
        </span>
      )}
      {children}
    </button>
  );
});

export default Button;

export { Button };