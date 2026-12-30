/** The pages of the new PDF, as they are being put in order. */

/** The most pages the backend takes, in the PDF and in the new one. */
export const MAX_PAGES = 500;

export interface Item {
  key: number; // tells the copies of a page apart
  page: number; // of the PDF, from 1
  rotate: number; // turned clockwise, in degrees, on top of the page's own
}

export const original = (count: number): Item[] => Array.from({ length: count }, (_, i) => ({ key: i, page: i + 1, rotate: 0 }));

export const isOriginal = (items: Item[], count: number) =>
  items.length === count && items.every((item, i) => item.page === i + 1 && item.rotate === 0);

export function move(items: Item[], from: number, to: number): Item[] {
  if (to < 0 || to >= items.length || from === to) return items;
  const next = [...items];
  next.splice(to, 0, ...next.splice(from, 1));
  return next;
}

/** What the backend is asked for. */
export const toRequest = (items: Item[]) => ({ pages: items.map(({ page, rotate }) => (rotate ? { page, rotate } : { page })) });
