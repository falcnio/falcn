// UI strings for the v0 web slice (plan §19.1 localization EN/RU/UZ+).
// Locale routing arrives with the full page set; every string lives
// here so pages never hardcode copy. Untranslated keys fall back to EN
// explicitly — missing data is shown as unavailable, never invented.
export type Locale = "en" | "ru" | "uz";

const en = {
  tagline: "Telegram collectible gifts, usernames and +888 numbers — API-first data.",
  collections: "Collections",
  items: "Items",
  coverage: "Coverage",
  issued: "Issued",
  listed: "Listed",
  floors: "Floors",
  collection: "Collection",
  item: "Item",
  owner: "Owner",
  attributes: "Attributes",
  attributesModel: "Model",
  attributesPattern: "Pattern",
  attributesBackdrop: "Backdrop",
  rarity: "Rarity",
  listings: "Listings",
  noListings: "No active listings.",
  state: "State",
  nftAddress: "NFT address",
  filters: "Filters",
  clearFilters: "Clear filters",
  all: "All",
  onlyListed: "Listed only",
  noItems: "No items match — or none projected yet.",
  unavailable: "Data is unavailable right now. The API reports its freshness on every response; nothing here is silently stale.",
  selectCollection: "Select a collection to browse its items.",
  totalGap: "Gap",
  known: "Known",
  ratio: "Coverage",
  asOf: "As of",
  playAnimation: "Play animation",
  stopAnimation: "Stop animation",
  loadMore: "Load more",
  loading: "Loading…",
  footer: "Lochin — every field carries provenance and freshness. Media is hotlinked until rights clear.",
} as const;

export type Dictionary = { [K in keyof typeof en]: string };

// ru/uz dictionaries are intentionally partial in this slice: keys not
// present fall back to EN (see `t`). They grow page by page.
const ru: Partial<Dictionary> = {
  collections: "Коллекции",
  items: "Предметы",
  coverage: "Покрытие",
  issued: "Выпущено",
  listed: "Выставлено",
  floors: "Флоры",
  filters: "Фильтры",
  clearFilters: "Сбросить фильтры",
};

const uz: Partial<Dictionary> = {
  collections: "Kolleksiyalar",
  items: "Buyumlar",
  coverage: "Qamrov",
  issued: "Chiqarilgan",
  listed: "Ro'yxatda",
  floors: "Floorlar",
  filters: "Filtrlar",
  clearFilters: "Filtrlarni tozalash",
};

const dicts: Record<Locale, Partial<Dictionary>> = { en, ru, uz };

export function getDictionary(locale: Locale = "en"): Dictionary {
  return { ...en, ...dicts[locale] };
}
