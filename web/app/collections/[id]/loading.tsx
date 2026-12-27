export default function Loading() {
  return (
    <div aria-busy="true">
      <div className="h-8 w-64 animate-pulse rounded bg-current opacity-10" />
      <div className="mt-6 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {Array.from({ length: 8 }).map((_, i) => (
          <div key={i} className="card h-40 animate-pulse opacity-40" />
        ))}
      </div>
    </div>
  );
}
