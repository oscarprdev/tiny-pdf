import type { DocBlock, DocRun } from "./api";

const TEXT_TAGS = new Set(["p", "h1", "h2", "h3"]);

/**
 * Fills an element with the blocks of a document: a <p> or <h1> to <h3> for
 * each text block, a <figure> for each picture, whose <img> names in
 * data-picture what usePictures is to show. Text goes in as text nodes, never
 * as markup, so nothing in a document can run as HTML.
 */
export function renderBlocks(root: HTMLElement, blocks: DocBlock[], picture: (name: string) => string) {
  const doc = root.ownerDocument;
  const nodes = blocks.map((b) => blockNode(doc, b, picture));
  root.replaceChildren(...(nodes.length > 0 ? nodes : [blockNode(doc, { kind: "p" }, picture)]));
}

function blockNode(doc: Document, block: DocBlock, picture: (name: string) => string): HTMLElement {
  if (block.kind === "img" && block.image) {
    const figure = doc.createElement("figure");
    figure.contentEditable = "false";
    figure.dataset.image = block.image;
    figure.dataset.width = String(block.width ?? 0);
    figure.dataset.height = String(block.height ?? 0);
    const img = doc.createElement("img");
    img.dataset.picture = picture(block.image);
    img.alt = "Picture";
    // Points to CSS pixels, so the picture holds its place while it loads.
    if (block.width && block.height) {
      img.width = Math.round((block.width * 96) / 72);
      img.height = Math.round((block.height * 96) / 72);
    }
    figure.append(img);
    return figure;
  }
  const el = doc.createElement(TEXT_TAGS.has(block.kind) ? block.kind : "p");
  for (const run of block.runs ?? []) el.append(runNode(doc, run));
  if (!el.firstChild) el.append(doc.createElement("br")); // an empty paragraph still has a line to type on
  return el;
}

function runNode(doc: Document, run: DocRun): Node {
  const parts = doc.createDocumentFragment();
  run.text.split("\n").forEach((line, i) => {
    if (i > 0) parts.append(doc.createElement("br"));
    if (line) parts.append(doc.createTextNode(line));
  });
  let node: Node = parts;
  for (const [on, tag] of [
    [run.underline, "u"],
    [run.italic, "i"],
    [run.bold, "b"],
  ] as const) {
    if (!on) continue;
    const wrap = doc.createElement(tag);
    wrap.append(node);
    node = wrap;
  }
  return node;
}

// Reading the document back from the page. The browser edits the DOM its own
// way (a <div> for a new line in one, a <p> in another, <b> or a styled
// <span> for bold), so this accepts what they make and writes plain blocks.

interface Style {
  bold: boolean;
  italic: boolean;
  underline: boolean;
}

const PLAIN: Style = { bold: false, italic: false, underline: false };
const BLOCKS = new Set(["P", "H1", "H2", "H3", "H4", "H5", "H6", "DIV", "LI", "UL", "OL", "BLOCKQUOTE", "PRE", "FIGURE"]);
const KINDS: Record<string, DocBlock["kind"]> = { H1: "h1", H2: "h2", H3: "h3", H4: "h3", H5: "h3", H6: "h3" };
const IMAGE_NAME = /^[0-9]+\.(png|jpg)$/;

const isBlock = (node: Node): node is HTMLElement => node.nodeType === Node.ELEMENT_NODE && BLOCKS.has((node as HTMLElement).tagName);

/** The blocks the page shows now. */
export function readBlocks(root: HTMLElement): DocBlock[] {
  const blocks: DocBlock[] = [];
  collect(root, blocks);
  return blocks;
}

function collect(parent: Node, blocks: DocBlock[]) {
  let loose: DocBlock | null = null; // text that sits between blocks, in a paragraph of its own
  for (const node of Array.from(parent.childNodes)) {
    if (!isBlock(node)) {
      if (!loose) {
        loose = { kind: "p", runs: [] };
        blocks.push(loose);
      }
      addInline(loose.runs ?? [], node, PLAIN);
      continue;
    }
    loose = null;
    if (node.tagName === "FIGURE") {
      const image = node.dataset.image ?? "";
      if (IMAGE_NAME.test(image)) {
        blocks.push({ kind: "img", image, width: Number(node.dataset.width) || 1, height: Number(node.dataset.height) || 1 });
      }
    } else if (Array.from(node.children).some(isBlock)) {
      collect(node, blocks); // a list, a quote, a wrapper
    } else {
      blocks.push(textBlock(node));
    }
  }
}

function textBlock(el: HTMLElement): DocBlock {
  const runs: DocRun[] = [];
  for (const child of Array.from(el.childNodes)) addInline(runs, child, PLAIN);
  // A <br> that ends a block only keeps the empty line open for typing.
  if (el.lastChild instanceof HTMLBRElement) {
    const last = runs[runs.length - 1];
    if (last?.text.endsWith("\n")) last.text = last.text.slice(0, -1);
    if (last && last.text === "") runs.pop();
  }
  return { kind: KINDS[el.tagName] ?? "p", runs };
}

function addInline(runs: DocRun[], node: Node, style: Style) {
  if (node.nodeType === Node.TEXT_NODE) {
    push(runs, (node.textContent ?? "").replace(/[ ​]/g, (c) => (c === " " ? " " : "")), style);
    return;
  }
  if (!(node instanceof HTMLElement)) return;
  if (node.tagName === "BR") {
    push(runs, "\n", style);
    return;
  }
  const next: Style = {
    bold: style.bold || node.tagName === "B" || node.tagName === "STRONG" || /^(bold|[6-9]00)$/.test(node.style.fontWeight),
    italic: style.italic || node.tagName === "I" || node.tagName === "EM" || node.style.fontStyle === "italic",
    underline: style.underline || node.tagName === "U" || node.style.textDecorationLine.includes("underline"),
  };
  for (const child of Array.from(node.childNodes)) addInline(runs, child, next);
}

function push(runs: DocRun[], text: string, style: Style) {
  if (!text) return;
  const last = runs[runs.length - 1];
  if (last && !last.bold === !style.bold && !last.italic === !style.italic && !last.underline === !style.underline) {
    last.text += text;
    return;
  }
  const run: DocRun = { text };
  if (style.bold) run.bold = true;
  if (style.italic) run.italic = true;
  if (style.underline) run.underline = true;
  runs.push(run);
}
