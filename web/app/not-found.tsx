import Link from "next/link";

export const metadata = { title: "Page not found" };

export default function NotFound() {
  return (
    <main id="main-content" className="public-content marketing-width fade-up py-10 text-center">
      <p className="not-found-code grad-text">404</p>
      <h1 className="mt-2 text-2xl font-bold">Not found</h1>
      <p className="mx-auto mt-2 max-w-md opacity-80">
        This collection, item or name is not in the index. Slugs are case-sensitive and are never
        guessed.
      </p>
      <div className="mt-6 flex flex-wrap justify-center gap-3">
        <Link href="/collections" className="button button-primary">Browse collections</Link>
        <Link href="/search" className="button">Search gifts</Link>
        <Link href="/lookup" className="button button-ghost">Look up by slug</Link>
      </div>
    </main>
  );
}
