// Word-like editing: a click on a line of text, or on a form field, opens a
// small editor right on top of it, so you type, delete and move the caret in
// place. This file only deals with the DOM; app.tsx decides what is saved.
//
// The editors live in <body>, outside the Qwik tree, so a page redraw (which
// follows every save) never removes them. They are placed from fractions of
// the page box, so they follow scrolling and resizing. Only one is open at a
// time.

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

/** A fillable form field under a point of the screen, as the backend described it on its rectangle. */
export interface FieldHit {
  page: number;
  name: string;
  type: "text" | "checkbox" | "radio" | "choice";
  value: string;
  state: string; // what this button widget turns on
  options: string[];
  multiline: boolean;
  password: boolean;
  max: number; // 0 for no limit
  align: number; // 0 left, 1 center, 2 right
  // Box, as fractions of the page width/height, so it scales.
  fx: number;
  fy: number;
  fw: number;
  fh: number;
  font: number; // font size over page width, 0 when the PDF leaves it to the viewer
  unit: number; // one PDF unit over page width
}

/** The form field under a point of the screen, if any. */
export function hitField(x: number, y: number): FieldHit | null {
  const spot = document.elementFromPoint(x, y)?.closest<SVGRectElement>("rect.ff");
  const page = spot?.closest<HTMLElement>("[data-page]");
  if (!spot || !page || !spot.closest(".pages")) return null;
  const p = page.getBoundingClientRect();
  const r = spot.getBoundingClientRect();
  if (!p.width || !p.height) return null;
  const ctm = spot.getScreenCTM();
  const unit = (ctm ? Math.hypot(ctm.a, ctm.b) : 1) / p.width;
  const attr = (name: string) => spot.getAttribute(`data-${name}`) ?? "";
  let options: string[] = [];
  try {
    options = JSON.parse(attr("o") || "[]");
  } catch {
    // a list that cannot be read is an empty list
  }
  const type = attr("t") as FieldHit["type"];
  return {
    page: Number(page.dataset.page),
    name: attr("f"),
    type,
    value: attr("v"),
    state: attr("s"),
    options,
    multiline: attr("ml") === "1",
    password: attr("pw") === "1",
    max: Number(attr("max")) || 0,
    align: Number(attr("q")) || 0,
    fx: (r.left - p.left) / p.width,
    fy: (r.top - p.top) / p.height,
    fw: r.width / p.width,
    fh: r.height / p.height,
    font: (Number(attr("fs")) || 0) * unit,
    unit,
  };
}

interface FieldHandlers {
  commit: (value: string) => void; // the value changed and should be saved
  close: () => void; // the editor went away
}

/**
 * Opens the editor of a text or list field over it: a box to type in, or a
 * list to choose from. Enter and leaving the field keep the value, Escape
 * drops it. Buttons (checkboxes, radios) need no editor.
 */
export function openFieldEditor(hit: FieldHit, on: FieldHandlers) {
  closeEditor();
  const page = document.querySelector<HTMLElement>(`.pages [data-page="${hit.page}"]`);
  const scroller = page?.closest<HTMLElement>(".pages");
  if (!page || !scroller) return;

  const control = document.createElement(hit.type === "choice" ? "select" : hit.multiline ? "textarea" : "input");
  control.className = "field-editor";
  control.setAttribute("aria-label", hit.name);
  if (control instanceof HTMLSelectElement) {
    const choices = hit.options.includes(hit.value) ? hit.options : [hit.value, ...hit.options];
    for (const text of choices) control.append(new Option(text, text));
    control.value = hit.value;
  } else {
    if (control instanceof HTMLInputElement && hit.password) control.type = "password";
    if (hit.max) control.maxLength = hit.max;
    control.spellcheck = false;
    control.value = hit.value;
  }
  control.style.textAlign = ["left", "center", "right"][hit.align] ?? "left";

  const place = () => {
    if (!page.isConnected) return finish(true);
    const p = page.getBoundingClientRect();
    const height = hit.fh * p.height;
    let font = hit.font * p.width || (hit.multiline ? 10 : 12) * hit.unit * p.width;
    if (!hit.multiline) font = Math.min(font, height * 0.8);
    control.style.left = `${p.left + hit.fx * p.width}px`;
    control.style.top = `${p.top + hit.fy * p.height}px`;
    control.style.width = `${hit.fw * p.width}px`;
    control.style.height = `${height}px`;
    control.style.fontSize = `${font}px`;
  };

  let done = false;
  function finish(keep: boolean) {
    if (done) return;
    done = true;
    closeCurrent = null;
    scroller!.removeEventListener("scroll", place);
    window.removeEventListener("resize", place);
    const value = control.value;
    control.remove();
    if (keep && value !== hit.value) on.commit(value);
    on.close();
  }
  closeCurrent = () => finish(true);

  control.addEventListener("keydown", (event: Event) => {
    const e = event as KeyboardEvent;
    if (e.key === "Escape") {
      e.preventDefault();
      finish(false);
    } else if (e.key === "Enter" && (!hit.multiline || e.metaKey || e.ctrlKey)) {
      e.preventDefault();
      finish(true);
    }
  });
  control.addEventListener("blur", () => finish(true));
  if (control instanceof HTMLSelectElement) control.addEventListener("change", () => finish(true));
  scroller.addEventListener("scroll", place, { passive: true });
  window.addEventListener("resize", place);

  place();
  document.body.append(control);
  control.focus({ preventScroll: true });
  if (control instanceof HTMLSelectElement) {
    try {
      control.showPicker();
    } catch {
      // the list opens on the next click instead
    }
  } else {
    control.setSelectionRange(control.value.length, control.value.length);
  }
}
