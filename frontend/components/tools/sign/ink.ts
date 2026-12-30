// The strokes of a drawn signature, how they are painted and the picture made of them.

/** A point of a stroke, in widths of the pad, so it scales with it. */
export type Point = readonly [x: number, y: number];
export type Stroke = readonly Point[];

export interface Picture {
  url: string; // a PNG data URL
  width: number;
  height: number;
  span: number; // how much of the pad's width it covers
}

export interface Drawing {
  strokes: readonly Stroke[];
  picture: Picture | null;
}

export const NO_DRAWING: Drawing = { strokes: [], picture: null };

/** Height of the pad for each unit of width. */
export const PAD_RATIO = 0.45;

const LINE = 0.009; // in widths of the pad

const LONG_SIDE = 1200; // pixels of the picture
const MOST_SCALE = 2000; // pixels for the width of the pad, so that a tiny drawing isn't blown up

export function paint(ctx: CanvasRenderingContext2D, strokes: readonly Stroke[], scale: number, color: string) {
  ctx.strokeStyle = ctx.fillStyle = color;
  ctx.lineWidth = LINE * scale;
  ctx.lineCap = ctx.lineJoin = "round";
  for (const stroke of strokes) {
    const [first, ...rest] = stroke.map(([x, y]) => [x * scale, y * scale] as const);
    ctx.beginPath();
    if (rest.length === 0) {
      ctx.arc(first[0], first[1], LINE * scale * 0.75, 0, 2 * Math.PI); // a tap
      ctx.fill();
      continue;
    }
    ctx.moveTo(...first);
    // Curves through the middle of each pair of points, so corners come out round.
    rest.slice(0, -1).forEach(([x, y], i) => ctx.quadraticCurveTo(x, y, (x + rest[i + 1][0]) / 2, (y + rest[i + 1][1]) / 2));
    ctx.lineTo(...rest[rest.length - 1]);
    ctx.stroke();
  }
}

/** A transparent PNG of the strokes, trimmed to the ink. */
export function toPicture(strokes: readonly Stroke[], color: string): Picture | null {
  if (strokes.length === 0) return null;
  let left = Infinity;
  let top = Infinity;
  let right = -Infinity;
  let bottom = -Infinity;
  for (const stroke of strokes) {
    for (const [x, y] of stroke) {
      left = Math.min(left, x);
      top = Math.min(top, y);
      right = Math.max(right, x);
      bottom = Math.max(bottom, y);
    }
  }
  const margin = LINE * 1.5;
  const across = right - left + 2 * margin;
  const down = bottom - top + 2 * margin;
  const scale = Math.min(LONG_SIDE / Math.max(across, down), MOST_SCALE);
  const canvas = document.createElement("canvas");
  canvas.width = Math.ceil(across * scale);
  canvas.height = Math.ceil(down * scale);
  const ctx = canvas.getContext("2d");
  if (!ctx) return null;
  ctx.translate((margin - left) * scale, (margin - top) * scale);
  paint(ctx, strokes, scale, color);
  return { url: canvas.toDataURL("image/png"), width: canvas.width, height: canvas.height, span: Math.min(1, across) };
}
