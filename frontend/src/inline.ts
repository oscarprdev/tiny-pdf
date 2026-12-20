// Word-like editing: a click on a line of text opens a small editor right on
// top of it, so you type, delete and move the caret in place. This file only
// deals with the DOM; app.tsx decides what a keystroke saves.
//
// The editor lives in <body>, outside the Qwik tree, so a page redraw (which
// follows every save) never removes it. It is placed from fractions of the
// page box, so it follows scrolling and resizing.

/** The line of text a click landed on. */
export interface Hit {
  page: number;
  run: number; // data-r, the PDF operator the text comes from
  text: string;
  edit: number; // data-e, the edit the line belongs to, 0 if none
  offset: number; // where in the text the click landed (UTF-16)
  // Box and font, as fractions of the page width/height, so they scale.
  fx: number;
  fy: number;
  fw: number;
  fh: number;
  font: number; // font size over page width
  family: string;
  bold: boolean;
  italic: boolean;
  color: string;
}

interface Handlers {
  input: (text: string) => void; // the text changed
  close: () => void; // the editor went away
}

// Saves started by an editor that has closed. The next click waits for them,
// so it reads the page as it is after the last change.
let pending: Promise<unknown> = Promise.resolve();
export const settled = () => pending;
export const track = (p: Promise<unknown>) => {
  pending = p.catch(() => undefined);
};

let closeCurrent: (() => void) | null = null;

/** Closes the editor, if one is open. */
export function closeEditor() {
  closeCurrent?.();
}

/** Where in `run` a click at (x, y) fell, or -1. */
function caretAt(run: Element, x: number, y: number): number {
  const d = document as Document & {
    caretPositionFromPoint?: (x: number, y: number) => { offsetNode: Node; offset: number } | null;
    caretRangeFromPoint?: (x: number, y: number) => Range | null;
  };
  let node: Node | null | undefined;
  let offset = 0;
  if (d.caretPositionFromPoint) {
    const p = d.caretPositionFromPoint(x, y);
    node = p?.offsetNode;
    offset = p?.offset ?? 0;
  } else if (d.caretRangeFromPoint) {
    const r = d.caretRangeFromPoint(x, y);
    node = r?.startContainer;
    offset = r?.startOffset ?? 0;
  }
  return node && node.nodeType === Node.TEXT_NODE && run.contains(node) ? offset : -1;
}

/** The editable line of text under a point of the screen, if any. */
export function hitRun(x: number, y: number): Hit | null {
  const run = document.elementFromPoint(x, y)?.closest<SVGTextElement>("text[data-r]");
  const page = run?.closest<HTMLElement>("[data-page]");
  if (!run || !page || !run.closest(".pages")) return null;
  const text = run.textContent ?? "";
  if (!text.trim() || run.getAttribute("fill-opacity") === "0") return null; // blank, or an invisible text layer

  const p = page.getBoundingClientRect();
  const r = run.getBoundingClientRect();
  if (!p.width || !p.height) return null;
  const ctm = run.getScreenCTM();
  const scale = ctm ? Math.hypot(ctm.a, ctm.b) : 1;
  const size = parseFloat(run.getAttribute("font-size") ?? "") || 12;
  const caret = caretAt(run, x, y);
  const fill = run.getAttribute("fill");
  return {
    page: Number(page.dataset.page),
    run: Number(run.getAttribute("data-r")),
    text,
    edit: Number(run.getAttribute("data-e") ?? 0),
    offset: caret < 0 ? text.length : caret,
    fx: (r.left - p.left) / p.width,
    fy: (r.top - p.top) / p.height,
    fw: r.width / p.width,
    fh: r.height / p.height,
    font: (size * scale) / p.width,
    family: run.getAttribute("font-family") ?? "sans-serif",
    bold: run.getAttribute("font-weight") === "bold",
    italic: run.getAttribute("font-style") === "italic",
    color: fill && fill !== "none" ? fill : "#000",
  };
}

/**
 * Opens the editor over `hit`, showing `text`. The caret goes where the
 * click was when `text` is still the line that was clicked.
 */
export function openEditor(hit: Hit, text: string, on: Handlers) {
  closeEditor();
  const page = document.querySelector<HTMLElement>(`.pages [data-page="${hit.page}"]`);
  const scroller = page?.closest<HTMLElement>(".pages");
  if (!page || !scroller) return;

  const box = document.createElement("div");
  box.className = "inline-editor";
  box.setAttribute("role", "textbox");
  box.setAttribute("aria-label", "Edit text");
  try {
    box.contentEditable = "plaintext-only";
  } catch {
    box.contentEditable = "true";
  }
  if (box.contentEditable !== "plaintext-only") box.contentEditable = "true";
  box.spellcheck = false;
  box.textContent = text;
  box.style.fontFamily = hit.family;
  box.style.fontWeight = hit.bold ? "bold" : "normal";
  box.style.fontStyle = hit.italic ? "italic" : "normal";
  box.style.color = hit.color;

  const place = () => {
    if (!page.isConnected) return finish();
    const p = page.getBoundingClientRect();
    box.style.left = `${p.left + hit.fx * p.width}px`;
    box.style.top = `${p.top + hit.fy * p.height}px`;
    box.style.minWidth = `${hit.fw * p.width}px`;
    box.style.height = `${hit.fh * p.height}px`;
    box.style.lineHeight = `${hit.fh * p.height}px`;
    box.style.fontSize = `${hit.font * p.width}px`;
  };

  let done = false;
  function finish() {
    if (done) return;
    done = true;
    closeCurrent = null;
    scroller!.removeEventListener("scroll", place);
    window.removeEventListener("resize", place);
    box.remove();
    on.close();
  }
  closeCurrent = finish;

  box.addEventListener("input", () => on.input(box.textContent ?? ""));
  box.addEventListener("keydown", (e) => {
    // One line per edit: Enter and Escape both finish it. Changes are saved already.
    if (e.key === "Enter" || e.key === "Escape") {
      e.preventDefault();
      finish();
    }
  });
  box.addEventListener("paste", (e) => {
    e.preventDefault();
    const pasted = (e.clipboardData?.getData("text/plain") ?? "").replace(/\s*\n\s*/g, " ");
    document.execCommand("insertText", false, pasted);
  });
  box.addEventListener("blur", finish);
  scroller.addEventListener("scroll", place, { passive: true });
  window.addEventListener("resize", place);

  place();
  document.body.append(box);
  box.focus({ preventScroll: true });

  const caret = text === hit.text ? Math.min(hit.offset, text.length) : text.length;
  const range = document.createRange();
  const node = box.firstChild;
  if (node) range.setStart(node, caret);
  else range.setStart(box, 0);
  range.collapse(true);
  const sel = window.getSelection();
  sel?.removeAllRanges();
  sel?.addRange(range);
}
