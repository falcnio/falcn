export default function NotFound() {
  return (
    <div>
      <h1 className="text-2xl font-bold">Not found</h1>
      <p className="mt-2 opacity-80">
        This collection or item is not in the index. Slugs are case-sensitive and are never
        guessed.
      </p>
    </div>
  );
}
