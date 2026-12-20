import { component$, useSignal, type QRL } from "@builder.io/qwik";
import { type Page, type Part, type PdfFile, type TextSelection } from "../api";
import { AddMenu } from "./add-menu";
import { Icon } from "./icons";

export type ViewMode = "edit" | "original";

interface Props {
  file?: PdfFile;
  mode: ViewMode;
  pages: Page[];
  rendering: boolean;
  listing: boolean; // the file list is still loading
  pdfUrl: string;
  downloadUrl: string;
  viewing: string; // label of the old version shown, "" for the current file
  status: string;
  error: string;
  others: PdfFile[]; // the PDFs that can be added to this one
  dragName: string; // name of the PDF being dragged over, "" when none
  parts: Part[]; // the PDFs the document is made of
  activePart: number; // index of the selected part, -1 for none
  leftOpen: boolean;
  rightOpen: boolean;
  onPart$: QRL<(index: number) => void>;
  onEditRun$: QRL<(x: number, y: number) => void>; // a line of text was clicked
  onMovePart$: QRL<(from: number, to: number) => void>;
  onRemovePart$: QRL<(index: number) => void>;
  onSplitPart$: QRL<(index: number) => void>;
  onToggleLeft$: QRL<() => void>;
  onToggleRight$: QRL<() => void>;
  onMode$: QRL<(mode: ViewMode) => void>;
  onUpdate$: QRL<(sel: TextSelection) => void>;
  onExitVersion$: QRL<() => void>;
  onAdd$: QRL<(id: string) => void>;
  onAddFile$: QRL<(file: File) => void>;
  onUpload$: QRL<(files: File[]) => void>; // PDFs chosen from the empty state
  onDrop$: QRL<() => void>; // the dragged PDF was dropped on the viewer
}

interface Tip {
  x: number;
  y: number;
  sel: TextSelection;
}

const statusText: Record<string, string> = { saving: "Saving", saved: "Saved", error: "Couldn't save" };

// readSelection maps the browser selection onto the PDF: which text runs
// (data-r) it starts and ends in, and the UTF-16 offsets inside them.
function readSelection(): Tip | null {
  const s = window.getSelection();
  if (!s || s.isCollapsed || !s.rangeCount) return null;
  const range = s.getRangeAt(0);
  const pageOf = (n: Node) => (n instanceof Element ? n : n.parentElement)?.closest<HTMLElement>("[data-page]");
  const page = pageOf(range.startContainer);
  if (!page || page !== pageOf(range.endContainer)) return null;

  const offsetIn = (el: Element, node: Node, offset: number, fallback: number) =>
    node.nodeType === Node.TEXT_NODE && el.contains(node) ? offset : fallback;
  const parts = [...page.querySelectorAll("text[data-r]")]
    .filter((t) => range.intersectsNode(t))
    .map((t) => {
      const text = t.textContent ?? "";
      return {
        run: Number(t.getAttribute("data-r")),
        text,
        from: offsetIn(t, range.startContainer, range.startOffset, 0),
        to: offsetIn(t, range.endContainer, range.endOffset, text.length),
      };
    });
  // Drop runs the range only touches at their edges.
  while (parts.length && parts[0].from >= parts[0].text.length) parts.shift();
  while (parts.length && parts[parts.length - 1].to <= 0) parts.pop();
  if (!parts.length) return null;
  parts.forEach((p, i) => {
    if (i > 0) p.from = 0;
    if (i < parts.length - 1) p.to = p.text.length;
  });
  const selected = parts.map((p) => p.text.slice(p.from, p.to)).join("");
  if (!selected.trim()) return null;

  const first = parts[0];
  const last = parts[parts.length - 1];
  const rect = range.getBoundingClientRect();
  return {
    x: rect.left + rect.width / 2,
    y: rect.top,
    sel: {
      page: Number(page.dataset.page),
      start: { run: first.run, offset: first.from },
      end: { run: last.run, offset: last.to },
      selected,
    },
  };
}

export const Viewer = component$<Props>((props) => {
  const tip = useSignal<Tip | null>(null);
  const dropping = useSignal(false);
  const { file, mode, pages } = props;
  // Every PDF of the document has a bar with its actions.
  const grouped = props.parts.length > 0;

  return (
    <main class="viewer">
      <header class="panel-head">
        <button
          class="ibtn side-toggle tip-start"
          data-tip={props.leftOpen ? "Hide the file list" : "Show the file list"}
          aria-label={props.leftOpen ? "Hide the file list" : "Show the file list"}
          onClick$={() => props.onToggleLeft$()}
        >
          <Icon name="panelLeft" />
        </button>
        <span class="file-name">{file?.name ?? "No PDF selected"}</span>
        <span class={["status", props.status]} title={props.error}>
          {props.status === "saving" && <span class="spinner" aria-hidden="true" />} {statusText[props.status] || ""}
        </span>
        {file && (
          <div class="actions">
            {!props.viewing && <AddMenu files={props.others} onAdd$={props.onAdd$} onAddFile$={props.onAddFile$} />}
            <a class="button primary" href={props.downloadUrl}>
              Download
            </a>
          </div>
        )}
        <button
          class="ibtn side-toggle tip-end"
          data-tip={props.rightOpen ? "Hide the side panel" : "Show the side panel"}
          aria-label={props.rightOpen ? "Hide the side panel" : "Show the side panel"}
          onClick$={() => props.onToggleRight$()}
        >
          <Icon name="panelRight" />
        </button>
      </header>
      {file && (
        <div class="viewbar">
          <div class="toggle">
            {(["edit", "original"] as const).map((m) => (
              <button key={m} class={{ on: mode === m }} onClick$={() => props.onMode$(m)}>
                {m === "edit" ? "Editor" : "Preview"}
              </button>
            ))}
          </div>
        </div>
      )}

      {!file && props.listing && (
        <div class="empty muted" aria-busy="true">
          <span>
            <span class="spinner" aria-hidden="true" /> Loading files
          </span>
        </div>
      )}
      {!file && !props.listing && (
        <div class="empty">
          <span class="empty-icon">
            <Icon name="file" size={20} stroke={1.5} />
          </span>
          <div>
            <h2>{props.others.length ? "Choose a PDF" : "No PDFs yet"}</h2>
            <p>
              {props.others.length
                ? "Pick one from the list to open it."
                : "Drop a PDF anywhere on this page, or choose one from your computer."}
            </p>
          </div>
          {!props.others.length && (
            <label class="button">
              Choose a PDF
              <input
                type="file"
                accept="application/pdf,.pdf"
                multiple
                hidden
                onChange$={(_, el) => {
                  const picked = Array.from(el.files ?? []);
                  el.value = "";
                  if (picked.length) props.onUpload$(picked);
                }}
              />
            </label>
          )}
        </div>
      )}
      {file && props.viewing && (
        <div class="version-banner">
          <span>Viewing the {props.viewing}. Read only.</span>
          <button class="button" onClick$={() => props.onExitVersion$()}>
            Back to current
          </button>
        </div>
      )}
      {file && mode === "original" && (
        <iframe key={file.id} class="pdf" title={file.name} src={props.pdfUrl} />
      )}
      {file && mode === "edit" && (
        <div
          class={["pages", props.viewing && "readonly"]}
          onMouseUp$={(e) => {
            const [x, y] = [e.clientX, e.clientY];
            setTimeout(() => {
              if (props.viewing) {
                tip.value = null;
              } else if (window.getSelection()?.isCollapsed !== false) {
                // A click, not a selection: edit the line under it.
                tip.value = null;
                props.onEditRun$(x, y);
              } else {
                // A selection: offer to change it as one piece (it may span lines).
                tip.value = readSelection();
              }
            });
          }}
          onScroll$={() => (tip.value = null)}
          onKeyDown$={(e) => e.key === "Escape" && (tip.value = null)}
          onClick$={(e, el) => e.target === el && props.onPart$(-1)}
        >
          {pages.length === 0 && props.rendering && (
            <div class="skeleton" aria-busy="true" aria-label="Loading pages" />
          )}
          {pages.length === 0 && !props.rendering && (
            <p class={["pad", props.error ? "page-error" : "muted"]} role={props.error ? "alert" : undefined}>
              {props.error || "This PDF has no pages."}
            </p>
          )}
          {!grouped &&
            pages.map((p, i) => (
              <div
                key={`${file.id}-${i}`}
                class="page"
                data-page={i}
                style={{ aspectRatio: `${p.width} / ${p.height}` }}
                dangerouslySetInnerHTML={p.svg}
              />
            ))}
          {grouped &&
            props.parts.map((part, k) => {
              const active = props.activePart === part.index && !props.viewing;
              const prev = props.parts[k - 1]?.index ?? -1;
              const next = props.parts[k + 1]?.index ?? -1;
              return (
                <section
                  key={`${file.id}-part-${part.index}`}
                  class={["part", active && "active"]}
                  data-part={part.index}
                  onClick$={() => {
                    if (!props.viewing && window.getSelection()?.isCollapsed !== false) props.onPart$(part.index);
                  }}
                >
                  <header class="part-head" title={active || props.viewing ? undefined : "Click to show the actions"}>
                    <span class="file-name" title={part.name || file.name}>
                      {part.name || file.name}
                    </span>
                    <span class="muted small">{part.pages === 1 ? "1 page" : `${part.pages} pages`}</span>
                    {active && (
                      <div class="part-actions" stoppropagation:click>
                        {part.pages > 1 && (
                          <button
                            class="ibtn tip-end"
                            data-tip="Split into single pages"
                            aria-label="Split into single pages"
                            onClick$={() => props.onSplitPart$(part.index)}
                          >
                            <Icon name="split" />
                          </button>
                        )}
                        {props.parts.length > 1 && (
                          <>
                            <button
                              class="ibtn tip-end"
                              disabled={prev < 0}
                              data-tip={prev < 0 ? "Already first" : "Move up"}
                              aria-label="Move up"
                              onClick$={() => props.onMovePart$(part.index, prev)}
                            >
                              <Icon name="up" />
                            </button>
                            <button
                              class="ibtn danger tip-end"
                              data-tip="Remove from the document"
                              aria-label="Remove from the document"
                              onClick$={() => props.onRemovePart$(part.index)}
                            >
                              <Icon name="trash" />
                            </button>
                            <button
                              class="ibtn tip-end"
                              disabled={next < 0}
                              data-tip={next < 0 ? "Already last" : "Move down"}
                              aria-label="Move down"
                              onClick$={() => props.onMovePart$(part.index, next)}
                            >
                              <Icon name="down" />
                            </button>
                          </>
                        )}
                      </div>
                    )}
                  </header>
                  {pages.slice(part.start, part.start + part.pages).map((p, j) => (
                    <div
                      key={`${file.id}-${part.start + j}`}
                      class="page"
                      data-page={part.start + j}
                      style={{ aspectRatio: `${p.width} / ${p.height}` }}
                      dangerouslySetInnerHTML={p.svg}
                    />
                  ))}
                </section>
              );
            })}
        </div>
      )}
      {file && props.dragName && !props.viewing && (
        <div
          class={["drop-zone", dropping.value && "over"]}
          preventdefault:dragover
          preventdefault:drop
          onDragOver$={() => (dropping.value = true)}
          onDragLeave$={() => (dropping.value = false)}
          onDrop$={() => {
            dropping.value = false;
            props.onDrop$();
          }}
        >
          <p>
            Drop to add “{props.dragName}” to the end of “{file.name}”
          </p>
        </div>
      )}
      {tip.value && mode === "edit" && (
        <button
          class="tip"
          style={{ left: `${tip.value.x}px`, top: `${tip.value.y}px` }}
          preventdefault:mousedown
          onClick$={() => {
            const sel = tip.value!.sel;
            tip.value = null;
            window.getSelection()?.removeAllRanges();
            props.onUpdate$(sel);
          }}
        >
          Update
        </button>
      )}
    </main>
  );
});
