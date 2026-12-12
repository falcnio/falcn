export default function Loading() {
  return (
    <div aria-busy="true" className="grid items-start gap-6 lg:grid-cols-[380px_1fr]">
      <div className="card aspect-square animate-pulse opacity-40" />
      <div className="space-y-4">
        <div className="card h-32 animate-pulse opacity-40" />
        <div className="card h-32 animate-pulse opacity-40" />
      </div>
    </div>
  );
}
