export function PageSkeleton({ wide = false }: { wide?: boolean }) {
  return (
    <div aria-hidden className={wide ? "skeleton-page skeleton-page-wide" : "skeleton-page"}>
      <div className="skeleton skeleton-title" />
      <div className="skeleton skeleton-line" />
      <div className="skeleton-grid">
        {Array.from({ length: 8 }).map((_, i) => (
          <div key={i} className="skeleton skeleton-card" />
        ))}
      </div>
    </div>
  );
}

export function TableSkeleton() {
  return (
    <div aria-hidden className="skeleton-page">
      <div className="skeleton skeleton-title" />
      <div className="skeleton skeleton-line" />
      {Array.from({ length: 6 }).map((_, i) => (
        <div key={i} className="skeleton skeleton-row" />
      ))}
    </div>
  );
}
