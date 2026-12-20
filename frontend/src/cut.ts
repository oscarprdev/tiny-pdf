// Cutting a piece out of a page and moving it. Drag over the area to cut,
// then drag the piece to where it should go: while you drag, the piece is a
// picture of that area over a white patch where it was. Letting go sends it
// to app.tsx, which saves it. This file only deals with the DOM.
//
// Everything lives in <body>, outside the Qwik tree, and is placed from
// fractions of the page box, so it follows scrolling and resizing.

/** A piece of a page and how far it moved, as fractions of the page as shown. */
export interface Piece {
  page: number;
  x: number;
  y: number;
  w: number;
  h: number;
  dx: number;
  dy: number;
}

interface Handlers {
  commit: (piece: Piece) => Promise<unknown>; // saves the move; the page is redrawn when it resolves
  end: () => void; // cutting is over (done, cancelled or interrupted)
}

const MIN = 10; // smallest piece, in screen pixels

let stop: (() => void) | null = null;

/** Leaves cutting, if it is on. */
export function endCut() {
  stop?.();
}

const clamp = (v: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, v));

export function beginCut(on: Handlers) {
  endCut();
  const scroller = document.querySelector<HTMLElement>(".pages");
  if (!scroller) return on.end();

  let page: HTMLElement | null = null;
  let sel = { x: 0, y: 0, w: 0, h: 0 }; // the piece, as fractions of the page
  let delta = { x: 0, y: 0 }; // how far it was dragged
  let box: HTMLElement | null = null; // the area being picked
  let hole: HTMLElement | null = null; // white, where the piece was
  let piece: HTMLElement | null = null; // the picture being dragged
  let busy = false; // the move is being saved

  const clear = () => {
    box?.remove();
    hole?.remove();
    piece?.remove();
    box = hole = piece = null;
    page = null;
    delta = { x: 0, y: 0 };
  };

  const div = (name: string) => {
    const el = document.createElement("div");
    el.className = name;
    document.body.append(el);
    return el;
  };

  const at = (el: HTMLElement, p: DOMRect, x: number, y: number) => {
    el.style.left = `${p.left + x * p.width}px`;
    el.style.top = `${p.top + y * p.height}px`;
    el.style.width = `${sel.w * p.width}px`;
    el.style.height = `${sel.h * p.height}px`;
  };

  const place = () => {
    if (!page?.isConnected) return;
    const p = page.getBoundingClientRect();
    if (box) at(box, p, sel.x, sel.y);
    if (hole) at(hole, p, sel.x, sel.y);
    if (piece) {
      at(piece, p, sel.x + delta.x, sel.y + delta.y);
      const picture = piece.firstElementChild as HTMLElement;
      picture.style.width = `${p.width}px`;
      picture.style.height = `${p.height}px`;
      picture.style.left = `${-sel.x * p.width}px`;
      picture.style.top = `${-sel.y * p.height}px`;
    }
  };

  /** Drag out the area to cut. */
  const pick = (target: HTMLElement, e: PointerEvent) => {
    clear();
    page = target;
    const p = page.getBoundingClientRect();
    const fx = (clientX: number) => clamp((clientX - p.left) / p.width, 0, 1);
    const fy = (clientY: number) => clamp((clientY - p.top) / p.height, 0, 1);
    const [ax, ay] = [fx(e.clientX), fy(e.clientY)];
    box = div("cut-box");
    sel = { x: ax, y: ay, w: 0, h: 0 };
    place();
    const move = (m: PointerEvent) => {
      const [bx, by] = [fx(m.clientX), fy(m.clientY)];
      sel = { x: Math.min(ax, bx), y: Math.min(ay, by), w: Math.abs(bx - ax), h: Math.abs(by - ay) };
      place();
    };
    const up = () => {
      document.removeEventListener("pointermove", move);
      document.removeEventListener("pointerup", up);
      if (sel.w * p.width < MIN || sel.h * p.height < MIN) return clear(); // a click, not a drag
      lift();
    };
    document.addEventListener("pointermove", move);
    document.addEventListener("pointerup", up);
  };

  /** The area is picked: it becomes a piece that can be dragged away. */
  const lift = () => {
    if (!page) return;
    const picture = page.querySelector("svg")?.cloneNode(true) as SVGElement | undefined;
    if (!picture) return clear();
    box?.remove();
    box = null;
    hole = div("cut-hole");
    piece = div("cut-piece");
    picture.style.cssText = "position:absolute;display:block;max-width:none";
    piece.append(picture);
    place();
  };

  /** Drag the piece. Letting go somewhere else than where it was saves the move. */
  const drag = (e: PointerEvent) => {
    if (!page) return;
    const target = page;
    const p = target.getBoundingClientRect();
    const [x0, y0] = [e.clientX, e.clientY];
    const start = { ...delta };
    const move = (m: PointerEvent) => {
      delta = {
        x: clamp(start.x + (m.clientX - x0) / p.width, -sel.x, 1 - sel.x - sel.w),
        y: clamp(start.y + (m.clientY - y0) / p.height, -sel.y, 1 - sel.y - sel.h),
      };
      place();
    };
    const up = () => {
      document.removeEventListener("pointermove", move);
      document.removeEventListener("pointerup", up);
      if (Math.abs(delta.x * p.width) < 3 && Math.abs(delta.y * p.height) < 3) return; // not moved: drag again, or pick another area
      busy = true;
      const done: Piece = { page: Number(target.dataset.page), ...sel, dx: delta.x, dy: delta.y };
      on.commit(done)
        .catch(() => undefined)
        .finally(() => stop?.());
    };
    document.addEventListener("pointermove", move);
    document.addEventListener("pointerup", up);
  };

  const down = (e: PointerEvent) => {
    if (e.button !== 0 || busy) return;
    const target = e.target as Element | null;
    if (piece && target && piece.contains(target)) {
      e.preventDefault();
      return drag(e);
    }
    const over = target?.closest("[data-page]") as HTMLElement | null | undefined;
    if (!over || !over.closest(".pages")) return; // buttons and the rest of the screen work as usual
    e.preventDefault();
    e.stopPropagation();
    pick(over, e);
  };

  const key = (e: KeyboardEvent) => {
    if (e.key === "Escape" && !busy) stop?.();
  };

  document.addEventListener("pointerdown", down, true);
  document.addEventListener("keydown", key);
  scroller.addEventListener("scroll", place, { passive: true });
  window.addEventListener("resize", place);

  stop = () => {
    stop = null;
    document.removeEventListener("pointerdown", down, true);
    document.removeEventListener("keydown", key);
    scroller.removeEventListener("scroll", place);
    window.removeEventListener("resize", place);
    clear();
    on.end();
  };
}
