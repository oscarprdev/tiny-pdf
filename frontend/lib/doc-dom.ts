import type { DocBlock, DocRun } from "./api";

const TEXT_TAGS = new Set(["p", "h1", "h2", "h3"]);

/**
 * Fills an element with the blocks of a document: a <p> or <h1> to <h3> for
 * each text block, a <figure> for each picture. Text goes in as text nodes,
 * never as markup, so nothing in a document can run as HTML.
 */
export function renderBlocks(root: HTMLElement, blocks: DocBlock[], imageUrl: (name: string) => string) {
  const doc = root.ownerDocument;
  const nodes = blocks.map((b) => blockNode(doc, b, imageUrl));
  root.replaceChildren(...(nodes.length > 0 ? nodes : [blockNode(doc, { kind: "p" }, imageUrl)]));
}

function blockNode(doc: Document, block: DocBlock, imageUrl: (name: string) => string): HTMLElement {
  if (block.kind === "img" && block.image) {
    const figure = doc.createElement("figure");
    figure.contentEditable = "false";
    figure.dataset.image = block.image;
    figure.dataset.width = String(block.width ?? 0);
    figure.dataset.height = String(block.height ?? 0);
    const img = doc.createElement("img");
    img.src = imageUrl(block.image);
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
