// UI strings for the v0 web slice (plan §19.1 localization EN/RU/UZ+).
// Locale routing arrives with the full page set; every string lives
// here so pages never hardcode copy. Untranslated keys fall back to EN
// explicitly — missing data is shown as unavailable, never invented.
export type Locale = "en" | "ru" | "uz";

const en = {
  tagline: "Explore collectible gifts. Find a collection, choose its attributes, and compare saved listings.",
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
  noItems: "No items match these filters. Try removing a filter or browse another collection.",
  unavailable: "Data is unavailable right now. Please try again shortly.",
  selectCollection: "Select a collection to browse its items.",
  totalGap: "Gap",
  known: "Known",
  ratio: "Coverage",
  asOf: "As of",
  playAnimation: "Play animation",
  stopAnimation: "Stop animation",
  loadMore: "Load more",
  loading: "Loading…",
  footer: "Falcn · Explore collectible gifts. Listing prices reflect saved observations and may have changed.",
  search: "Search",
  searchPlaceholder: "Collection name or item slug, e.g. ChillFlame-28811",
  openItem: "Open item",
  previewNotice: "Preview · Collected listings may be out of date. Confirm price and availability on the marketplace.",
  withListings: "With sampled listings",
  noCollections: "No collections match your search.",
  noSampledListings: "No sampled listings yet",
  sampledListings: "Sampled listings",
  moreCollections: "More collections",
  loadFailed: "Couldn't load more items. Try again using the button below.",
  history: "Recorded activity",
  noHistory: "No activity has been recorded for this item yet.",
  historyUnavailable: "Activity is unavailable right now.",
  lastChecked: "Item last checked",
  notDisclosed: "Not disclosed",
  observedFloor: "Lowest observed price",
  usernames: "Usernames",
  numbers: "+888 Numbers",
  usernamePlaceholder: "Lookup exact username, e.g. katrinakaif",
  numberPlaceholder: "Lookup exact +888 number, e.g. 88800001314",
  forSale: "For sale",
  owned: "Owned",
  auction: "Auction",
  price: "Price",
  updated: "Updated",
  nextPage: "Next page",
  noNames: "No entries found for this filter yet.",
  nameNotFound: "Not found in indexed on-chain records.",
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
  usernames: "Юзернеймы",
  numbers: "Номера +888",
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
  usernames: "Username'lar",
  numbers: "+888 Raqamlar",
};

const dicts: Record<Locale, Partial<Dictionary>> = { en, ru, uz };

export function getDictionary(locale: Locale = "en"): Dictionary {
  return { ...en, ...dicts[locale] };
}
