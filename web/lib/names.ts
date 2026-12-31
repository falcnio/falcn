type Named = { id: string; title?: string | null; slug_prefix?: string | null };

// Some collections have no stored title. Their observed Telegram slug prefix
// spells the name ("ScaredCat"), so split it for display; nothing is stored.
export function collectionName(collection: Named): string {
  return collection.title || collection.slug_prefix?.replace(/([a-z])([A-Z])/g, "$1 $2") || collection.id;
}

// Catalog entries with neither a title nor an observed gift have no name to show.
export function isNamed(collection: Named): boolean {
  return Boolean(collection.title || collection.slug_prefix);
}
