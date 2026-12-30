// Where the signature goes, as the backend takes it: fractions of the page as
// it is shown, from its top left. The height follows the picture.

interface Size {
  width: number;
  height: number;
}

export interface Placement {
  x: number;
  y: number;
  width: number;
}

// Kept off the far edges, so that rounding never puts the stamp past them.
const EPSILON = 1e-6;
const SMALLEST = 0.05;

const between = (value: number, least: number, most: number) => Math.max(least, Math.min(value, most));

/** How tall the stamp is, as a fraction of the page, for each unit of its width. */
export const heightRatio = (page: Size, picture: Size) => (page.width * picture.height) / (page.height * picture.width);

/** The narrowest and widest the stamp can be and stay inside the page. */
export function widthRange(ratio: number) {
  const most = Math.min(1, 1 / ratio) * (1 - EPSILON); // relative: a very flat page leaves little
  return [Math.min(SMALLEST, most), most] as const;
}

export function clamp({ x, y, width }: Placement, ratio: number): Placement {
  const fits = between(width, ...widthRange(ratio));
  return {
    x: between(x, 0, 1 - EPSILON - fits),
    y: between(y, 0, 1 - EPSILON - fits * ratio),
    width: fits,
  };
}

/** Where it was put, or near the bottom right until it is moved. */
export function place(put: Placement | null, ratio: number): Placement {
  if (put) return clamp(put, ratio);
  const { width } = clamp({ x: 0, y: 0, width: 0.35 }, ratio);
  return clamp({ x: 0.94 - width, y: 0.95 - width * ratio, width }, ratio);
}
