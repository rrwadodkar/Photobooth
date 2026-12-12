import Icon from './Icon';

/**
 * Empty state. `icon` accepts an Icon name or a ready-made node.
 */
export default function EmptyState({
  icon = 'image',
  title = 'Nothing here yet',
  description,
  action,
  className = '',
}) {
  return (
    <div className={`empty ${className}`.trim()}>
      <div className="empty__icon" aria-hidden="true">
        {typeof icon === 'string' ? <Icon name={icon} size={30} /> : icon}
      </div>
      {title && <h3>{title}</h3>}
      {description && <p>{description}</p>}
      {action}
    </div>
  );
}

export { EmptyState };