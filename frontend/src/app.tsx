import { $, component$, useStore, useTask$ } from "@builder.io/qwik";
import {
  api,
  BACKEND_VERSION,
  editKey,
  errorText,
  kindLabel,
  OUTDATED,
  type Change,
  type Field,
  type HistoryVersion,
  type Page,
  type PdfFile,
  type TextEdit,
  type TextSelection,
} from "./api";
import { flushSaves, queueSave, runSave } from "./autosave";
import { FieldForm } from "./components/field-form";
import { HistoryPanel } from "./components/history";
import { Sidebar } from "./components/sidebar";
import { Viewer, type ViewMode } from "./components/viewer";

interface State {
  files: PdfFile[];
  selected: string;
  fields: Field[];
  edits: TextEdit[];
  pages: Page[];
  mode: ViewMode;
  version: number; // bumped after each save to reload the preview
  status: "" | "saving" | "saved" | "error";
  error: string;
  loading: boolean;
  rendering: boolean;
  uploading: boolean;
  dragging: string; // id of the PDF being dragged from the list, "" when none
  outdated: boolean; // the running backend lacks endpoints this UI uses
  panel: "edit" | "history";
  versions: HistoryVersion[];
  historyLoading: boolean;
  viewing: string; // id of the old version shown in the viewer, "" for current
  viewPages: Page[];
  changes: Change[] | null; // what the viewed version changed, null while loading
}

const renders = { latest: 0 }; // only the newest page render is applied

const viewingLabel = (v?: HistoryVersion) =>
  v ? `${kindLabel[v.kind].toLowerCase()} version from ${new Date(v.time).toLocaleString()}` : "";

export const App = component$(() => {
  const state = useStore<State>({
    files: [],
    selected: "",
    fields: [],
    edits: [],
    pages: [],
    mode: "edit",
    version: 0,
    status: "",
    error: "",
    loading: false,
    rendering: false,
    uploading: false,
    dragging: "",
    outdated: false,
    panel: "edit",
    versions: [],
    historyLoading: false,
    viewing: "",
    viewPages: [],
    changes: null,
  });

  const refresh = $(async () => {
    state.files = await api.list();
  });

  // render reloads the page images; withEdits also replaces the edit list
  // (only on open, so it never overwrites what is being typed).
  const render = $(async (id: string, withEdits: boolean) => {
    const req = ++renders.latest;
    state.rendering = true;
    try {
      const res = await api.pages(id);
      if (req !== renders.latest || state.selected !== id) return;
      state.pages = res.pages;
      if (withEdits) state.edits = res.edits;
    } catch (e) {
      state.error = state.outdated ? OUTDATED : errorText(e);
    } finally {
      if (req === renders.latest) state.rendering = false;
    }
  });

  const loadHistory = $(async (id: string) => {
    state.historyLoading = true;
    try {
      const versions = await api.history(id);
      if (state.selected === id) state.versions = versions;
    } catch (e) {
      state.error = state.outdated ? OUTDATED : errorText(e);
    } finally {
      state.historyLoading = false;
    }
  });

  const exitVersion = $(() => {
    Object.assign(state, { viewing: "", viewPages: [], changes: null });
  });

  // viewVersion shows an old version in the viewer and lists its changes;
  // clicking the open version again closes it.
  const viewVersion = $(async (ver: string) => {
    if (state.viewing === ver) return exitVersion();
    const id = state.selected;
    Object.assign(state, { viewing: ver, viewPages: [], changes: null, rendering: true });
    const [pages, changes] = await Promise.allSettled([api.versionPages(id, ver), api.changes(id, ver)]);
    if (state.viewing !== ver || state.selected !== id) return;
    state.rendering = false;
    if (pages.status === "fulfilled") state.viewPages = pages.value.pages;
    else state.error = errorText(pages.reason);
    state.changes = changes.status === "fulfilled" ? changes.value : [];
  });

  const showPanel = $((panel: State["panel"]) => {
    state.panel = panel;
    if (panel === "history") loadHistory(state.selected);
    else exitVersion();
  });

  const select = $(async (id: string) => {
    await flushSaves();
    Object.assign(state, {
      selected: id,
      fields: [],
      edits: [],
      pages: [],
      versions: [],
      viewing: "",
      viewPages: [],
      changes: null,
      status: "",
      error: state.outdated ? OUTDATED : "",
    });
    if (!id) return;
    if (state.panel === "history") loadHistory(id);
    state.loading = true;
    render(id, true);
    try {
      const fields = await api.fields(id);
      if (state.selected === id) state.fields = fields;
    } catch (e) {
      state.error = errorText(e);
    } finally {
      state.loading = false;
    }
  });

  // save runs one request and refreshes the preview when it lands.
  const save = $(async (id: string, request: () => Promise<unknown>) => {
    state.status = "saving";
    try {
      await request();
      if (state.selected === id) {
        state.version++;
        state.status = "saved";
        state.error = "";
        render(id, false);
        if (state.panel === "history") loadHistory(id);
      }
      refresh();
    } catch (e) {
      state.status = "error";
      state.error = state.outdated ? OUTDATED : errorText(e);
    }
  });

  const change = $((name: string, value: string) => {
    const id = state.selected;
    const field = state.fields.find((f) => f.name === name);
    if (field) field.value = value;
    queueSave(`field:${id}:${name}`, () => save(id, () => api.fill(id, { [name]: value })));
  });

  const editText = $((edit: TextEdit, text: string) => {
    const id = state.selected;
    const local = state.edits.find((e) => editKey(e) === editKey(edit));
    if (local) local.text = text;
    queueSave(`text:${id}:${editKey(edit)}`, () => save(id, () => api.updateEdit(id, edit.page, edit.id, text)));
  });

  // update turns a selection into a text edit and focuses its input.
  const update = $(async (sel: TextSelection) => {
    const id = state.selected;
    let created: TextEdit | undefined;
    await save(id, async () => {
      created = await runSave(() => api.createEdit(id, sel));
    });
    if (!created || state.selected !== id) return;
    const key = editKey(created);
    state.panel = "edit";
    await render(id, true); // reload the list: edits the selection replaced are gone
    if (!state.edits.some((e) => editKey(e) === key)) state.edits = [...state.edits, created];
    setTimeout(() => {
      const input = document.querySelector<HTMLTextAreaElement>(`[data-edit="${key}"]`);
      input?.focus();
      input?.select();
    }, 50);
  });

  // restore makes an old version current. The state it replaces stays in
  // the history, so this can be undone.
  const restore = $(async (ver: string) => {
    const id = state.selected;
    const v = state.versions.find((x) => x.id === ver);
    const when = v ? new Date(v.time).toLocaleString() : "this version";
    if (!confirm(`Restore the version from ${when}? The current state stays in the history.`)) return;
    try {
      await runSave(() => api.restore(id, ver));
    } catch (e) {
      state.error = errorText(e);
      return;
    }
    await select(id);
    state.version++;
    state.status = "saved";
    refresh();
  });

  const upload = $(async (files: File[]) => {
    state.uploading = true;
    state.error = "";
    let last = "";
    for (const file of files) {
      try {
        last = (await api.upload(file)).id;
      } catch (e) {
        state.error = `${file.name}: ${errorText(e)}`;
      }
    }
    state.uploading = false;
    await refresh();
    if (last) await select(last);
  });

  // add appends a PDF (stored, or picked from the computer) to the end of
  // target. The result is a new version of target, so it can be undone.
  const add = $(async (target: string, source: string | File) => {
    await flushSaves();
    const before = state.selected === target ? state.pages.length : 0;
    state.status = "saving";
    state.error = state.outdated ? OUTDATED : "";
    try {
      await (typeof source === "string" ? api.merge(target, source) : api.mergeFile(target, source));
    } catch (e) {
      state.status = "error";
      state.error = state.outdated ? OUTDATED : errorText(e);
      return;
    }
    if (state.selected === target) {
      exitVersion();
      state.version++;
      const [fields] = await Promise.all([api.fields(target).catch(() => null), render(target, true)]);
      if (fields && state.selected === target) state.fields = fields;
      if (state.panel === "history") loadHistory(target);
    } else {
      await select(target);
    }
    state.status = "saved";
    refresh();
    if (before) {
      // show where the new pages start
      setTimeout(() => {
        document.querySelector(`.pages [data-page="${before}"]`)?.scrollIntoView({ behavior: "smooth", block: "start" });
      }, 50);
    }
  });

  const dropOn = $((target: string) => {
    const source = state.dragging;
    state.dragging = "";
    if (source && target && source !== target) add(target, source);
  });

  const remove = $(async (id: string) => {
    const file = state.files.find((f) => f.id === id);
    if (!confirm(`Delete ${file?.name ?? "this PDF"}?`)) return;
    await api.remove(id);
    await refresh();
    if (state.selected === id) await select(state.files[0]?.id ?? "");
  });

  useTask$(async () => {
    try {
      if ((await api.health()).version < BACKEND_VERSION) {
        state.error = OUTDATED;
        state.outdated = true;
      }
      await refresh();
      if (state.files.length) await select(state.files[0].id);
    } catch (e) {
      state.error = `Backend unreachable: ${errorText(e)}`;
    }
  });

  const dragged = state.files.find((f) => f.id === state.dragging);

  return (
    <div
      class={["app", state.dragging && "dragging"]}
      preventdefault:dragover
      preventdefault:drop
      onDrop$={(e: DragEvent) => {
        const pdfs = Array.from(e.dataTransfer?.files ?? []).filter((f) => f.name.toLowerCase().endsWith(".pdf"));
        if (pdfs.length) upload(pdfs);
      }}
    >
      <Sidebar
        files={state.files}
        selected={state.selected}
        uploading={state.uploading}
        dragging={state.dragging}
        onSelect$={select}
        onUpload$={upload}
        onDelete$={remove}
        onDrag$={$((id: string) => {
          state.dragging = id;
        })}
        onDropOn$={dropOn}
      />
      <Viewer
        file={state.files.find((f) => f.id === state.selected)}
        mode={state.mode}
        pages={state.viewing ? state.viewPages : state.pages}
        rendering={state.rendering}
        pdfUrl={state.viewing ? api.versionUrl(state.selected, state.viewing) : api.viewUrl(state.selected, state.version)}
        downloadUrl={state.viewing ? api.versionUrl(state.selected, state.viewing, true) : api.downloadUrl(state.selected)}
        viewing={viewingLabel(state.versions.find((v) => v.id === state.viewing))}
        status={state.status}
        error={state.error}
        others={state.files.filter((f) => f.id !== state.selected)}
        dragName={dragged && dragged.id !== state.selected ? dragged.name : ""}
        onMode$={$((m: ViewMode) => {
          state.mode = m;
        })}
        onUpdate$={update}
        onExitVersion$={exitVersion}
        onAdd$={$((source: string) => add(state.selected, source))}
        onAddFile$={$((file: File) => add(state.selected, file))}
        onDrop$={$(() => dropOn(state.selected))}
      />
      <aside class="form">
        <header class="panel-head tabs">
          {(["edit", "history"] as const).map((p) => (
            <button key={p} class={{ on: state.panel === p }} disabled={!state.selected} onClick$={() => showPanel(p)}>
              {p === "edit" ? "Content" : "History"}
            </button>
          ))}
        </header>
        {state.panel === "edit" ? (
          <FieldForm
            fields={state.fields}
            edits={state.edits}
            loading={state.loading}
            onChange$={change}
            onEditText$={editText}
          />
        ) : (
          <HistoryPanel
            fileId={state.selected}
            versions={state.versions}
            loading={state.historyLoading}
            viewing={state.viewing}
            changes={state.changes}
            onView$={viewVersion}
            onRestore$={restore}
          />
        )}
      </aside>
    </div>
  );
});
