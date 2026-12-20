import { $, component$, useStore, useTask$ } from "@builder.io/qwik";
import {
  api,
  BACKEND_VERSION,
  editKey,
  errorText,
  formatDateTime,
  kindLabel,
  OUTDATED,
  SIGNED_OUT,
  type Change,
  type Field,
  type HistoryVersion,
  type Page,
  type Part,
  type PdfFile,
  type TextEdit,
  type TextSelection,
} from "./api";
import { currentUser, signOut as endSession, token, type AuthConfig } from "./auth";
import { flushSaves, queueSave, runSave } from "./autosave";
import { ConfirmDialog } from "./components/confirm-dialog";
import { FieldForm } from "./components/field-form";
import { HistoryPanel } from "./components/history";
import { Icon } from "./components/icons";
import { closeEditor, hitRun, openEditor, settled, track } from "./inline";
import { Login } from "./components/login";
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
  pending: string[]; // names of the files still to upload, the first one is uploading
  listing: boolean; // the file list is loading for the first time
  dragging: string; // id of the PDF being dragged from the list, "" when none
  outdated: boolean; // the running backend lacks endpoints this UI uses
  panel: "edit" | "history";
  versions: HistoryVersion[];
  historyLoading: boolean;
  viewing: string; // id of the old version shown in the viewer, "" for current
  viewPages: Page[];
  parts: Part[]; // the PDFs the open document is made of
  viewParts: Part[]; // the same for the old version shown
  activePart: number; // index of the selected part, -1 for none
  leftOpen: boolean; // the file list is shown
  rightOpen: boolean; // the side panel is shown
  changes: Change[] | null; // what the viewed version changed, null while loading
  dialog: Ask | null; // the confirmation shown, if any
  auth: AuthConfig | null; // where to sign in, null when the backend needs no sign-in
  demo: boolean; // the backend offers a shared demo account
  user: string; // email of the signed-in user
  checking: boolean; // still finding out whether sign-in is needed and whether the user has a session
}

// A question put to the user before something that cannot be taken back
// with a click. arg is what the action works on (a file id, a version id).
interface Ask {
  kind: "delete" | "restore";
  arg: string;
  title: string;
  message: string;
  confirm: string;
}

const renders = { latest: 0 }; // only the newest page render is applied

const LAST = -2; // "the part that was just added"

// Whether a side panel was left open, remembered between visits.
const wasOpen = (side: string) => typeof localStorage === "undefined" || localStorage.getItem(`tinypdf.${side}`) !== "0";

// centerPart scrolls the viewer so a part sits in the middle of it, or at
// its top when it is taller than the viewer.
function centerPart(index: number) {
  const el = document.querySelector<HTMLElement>(`.pages [data-part="${index}"]`);
  const box = el?.closest<HTMLElement>(".pages");
  if (!el || !box) return;
  el.scrollIntoView({ behavior: "smooth", block: el.offsetHeight > box.clientHeight ? "start" : "center" });
}

const viewingLabel = (v?: HistoryVersion) =>
  v ? `${kindLabel[v.kind].toLowerCase()} version from ${formatDateTime(v.time)}` : "";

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
    pending: [],
    listing: true,
    dragging: "",
    outdated: false,
    panel: "edit",
    versions: [],
    historyLoading: false,
    viewing: "",
    viewPages: [],
    parts: [],
    viewParts: [],
    activePart: -1,
    leftOpen: wasOpen("left"),
    rightOpen: wasOpen("right"),
    changes: null,
    dialog: null,
    auth: null,
    demo: false,
    user: "",
    checking: true,
  });

  const refresh = $(async () => {
    try {
      const seen = new Set<string>();
      state.files = (await api.list()).filter((f) => !seen.has(f.id) && !!seen.add(f.id));
    } finally {
      state.listing = false;
    }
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
      state.parts = res.parts ?? [];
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
    Object.assign(state, { viewing: "", viewPages: [], viewParts: [], changes: null });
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
    if (pages.status === "fulfilled") {
      state.viewPages = pages.value.pages;
      state.viewParts = pages.value.parts ?? [];
    } else state.error = errorText(pages.reason);
    state.changes = changes.status === "fulfilled" ? changes.value : [];
  });

  const showPanel = $((panel: State["panel"]) => {
    state.panel = panel;
    if (panel === "history") loadHistory(state.selected);
    else exitVersion();
  });

  const select = $(async (id: string) => {
    closeEditor();
    await flushSaves();
    Object.assign(state, {
      selected: id,
      fields: [],
      edits: [],
      pages: [],
      parts: [],
      activePart: -1,
      versions: [],
      viewing: "",
      viewPages: [],
      viewParts: [],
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
  // markEdit turns a selection into a text edit (nothing visible changes yet)
  // and reloads the edit list, which no longer holds the edits it replaced.
  const markEdit = $(async (sel: TextSelection): Promise<TextEdit | undefined> => {
    const id = state.selected;
    let created: TextEdit | undefined;
    await save(id, async () => {
      created = await runSave(() => api.createEdit(id, sel));
    });
    if (!created || state.selected !== id) return undefined;
    const key = editKey(created);
    await render(id, true);
    if (!state.edits.some((e) => editKey(e) === key)) state.edits = [...state.edits, created];
    return created;
  });

  // editRun is the Word-like path: a click on a line of text opens an editor
  // right on it. The line becomes a text edit first, unless it already is
  // one, and what is typed is saved as it goes, like in the side panel.
  // The editor opens at once; keys typed before the edit exists are kept
  // and saved as soon as it does.
  const editRun = $(async (x: number, y: number) => {
    if (state.viewing || state.mode !== "edit") return;
    await settled(); // the last editor's changes are saved and the page redrawn
    const hit = hitRun(x, y);
    const id = state.selected;
    if (!hit || !id) return;
    let edit = hit.edit ? state.edits.find((e) => e.page === hit.page && e.id === hit.edit) : undefined;
    let latest = edit?.text ?? hit.text;
    const made = edit
      ? undefined
      : markEdit({
          page: hit.page,
          start: { run: hit.run, offset: 0 },
          end: { run: hit.run, offset: hit.text.length },
          selected: hit.text,
        });
    openEditor(hit, latest, {
      input: (text) => {
        latest = text;
        if (edit) editText(edit, text);
      },
      close: () =>
        track(
          (async () => {
            await made;
            await flushSaves();
            if (state.selected === id) await render(id, false);
          })(),
        ),
    });
    if (made) {
      edit = await made;
      if (!edit) return closeEditor();
      if (latest !== edit.text) editText(edit, latest);
    }
  });

  // update turns a selection into a text edit and focuses its input.
  const update = $(async (sel: TextSelection) => {
    const created = await markEdit(sel);
    if (!created) return;
    const key = editKey(created);
    state.panel = "edit";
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

  // askRestore puts the question before restore runs.
  const askRestore = $((ver: string) => {
    const v = state.versions.find((x) => x.id === ver);
    const when = v ? formatDateTime(v.time) : "this version";
    state.dialog = {
      kind: "restore",
      arg: ver,
      title: "Restore this version?",
      message: `The file goes back to the version from ${when}. What it is now stays in the history, so you can undo this.`,
      confirm: "Restore",
    };
  });

  const upload = $(async (files: File[]) => {
    if (state.uploading) return; // one upload at a time, so an event that fires twice does not upload twice
    state.uploading = true;
    state.error = "";
    state.pending = files.map((f) => f.name);
    const failed: string[] = [];
    let last = "";
    for (const file of files) {
      try {
        last = (await api.upload(file)).id;
      } catch (e) {
        failed.push(`${file.name}: ${errorText(e)}`);
      }
      state.pending = state.pending.slice(1);
    }
    state.uploading = false;
    try {
      await refresh();
      if (last) await select(last);
    } catch (e) {
      failed.push(`the file list did not load: ${errorText(e)}`);
    }
    // After select, which clears the error.
    if (failed.length) state.error = `Upload failed. ${failed.join(" · ")}`;
  });

  // restructure runs a change to the PDFs a document is made of (add, move
  // or remove one), shows the result and scrolls to the part it concerns,
  // so the view follows what the user did. focus is the index of that part,
  // LAST for the one just added, -1 for none. Every change is a new version
  // of the document, so it can be undone from the history.
  const restructure = $(async (id: string, request: () => Promise<unknown>, focus: number) => {
    closeEditor();
    await flushSaves();
    state.status = "saving";
    state.error = state.outdated ? OUTDATED : "";
    try {
      await request();
    } catch (e) {
      state.status = "error";
      state.error = state.outdated ? OUTDATED : errorText(e);
      return;
    }
    if (state.selected !== id) await select(id);
    exitVersion();
    state.version++;
    const [fields] = await Promise.all([api.fields(id).catch(() => null), render(id, true)]);
    if (state.selected !== id) return;
    if (fields) state.fields = fields;
    if (state.panel === "history") loadHistory(id);
    state.activePart = focus === LAST ? (state.parts[state.parts.length - 1]?.index ?? -1) : focus;
    state.status = "saved";
    refresh();
    if (state.activePart >= 0) setTimeout(() => centerPart(state.activePart), 80);
  });

  // add appends a PDF (stored, or picked from the computer) to the end of target.
  const add = $((target: string, source: string | File) =>
    restructure(
      target,
      () => (typeof source === "string" ? api.merge(target, source) : api.mergeFile(target, source)),
      LAST,
    ),
  );

  const movePart = $((from: number, to: number) => {
    const id = state.selected;
    return restructure(id, () => api.movePart(id, from, to), to);
  });

  const removePart = $((index: number) => {
    const id = state.selected;
    return restructure(id, () => api.removePart(id, index), -1);
  });

  const splitPart = $((index: number) => {
    const id = state.selected;
    return restructure(id, () => api.splitPart(id, index), -1);
  });

  const toggleSide = $((side: "left" | "right") => {
    const key = side === "left" ? "leftOpen" : "rightOpen";
    state[key] = !state[key];
    localStorage.setItem(`tinypdf.${side}`, state[key] ? "1" : "0");
  });

  const dropOn = $((target: string) => {
    const source = state.dragging;
    state.dragging = "";
    if (source && target && source !== target) add(target, source);
  });

  const remove = $(async (id: string) => {
    await api.remove(id);
    await refresh();
    if (state.selected === id) await select(state.files[0]?.id ?? "");
  });

  // askRemove puts the question before remove runs.
  const askRemove = $((id: string) => {
    const file = state.files.find((f) => f.id === id);
    state.dialog = {
      kind: "delete",
      arg: id,
      title: `Delete “${file?.name ?? "this PDF"}”?`,
      message: "The PDF and its history will be permanently deleted.",
      confirm: "Delete",
    };
  });

  const answer = $(async (yes: boolean) => {
    const ask = state.dialog;
    state.dialog = null;
    if (!yes || !ask) return;
    if (ask.kind === "delete") await remove(ask.arg);
    else await restore(ask.arg);
  });

  // Back to the sign-in form, with nothing of the last user left on screen.
  const leave = $((message: string) => {
    Object.assign(state, {
      user: "",
      files: [],
      selected: "",
      fields: [],
      edits: [],
      pages: [],
      parts: [],
      versions: [],
      viewing: "",
      changes: null,
      dialog: null,
      status: "",
      listing: false,
      error: message,
    });
  });

  // enter loads what the user has, once we know who they are.
  const enter = $(async () => {
    state.error = "";
    if (state.auth) {
      const had = !!token(); // a saved session, which may have ended
      try {
        state.user = (await currentUser(state.auth))?.email ?? "";
        if (had && !state.user) state.error = "Your session ended. Sign in again.";
      } catch (e) {
        state.error = errorText(e);
      }
      state.checking = false;
      if (!state.user) {
        state.listing = false;
        return;
      }
    }
    state.checking = false;
    state.listing = true;
    try {
      await refresh();
      if (state.files.length) await select(state.files[0].id);
    } catch (e) {
      state.error = `Couldn't load your PDFs: ${errorText(e)}`;
    }
  });

  const signOut = $(async () => {
    await flushSaves();
    if (state.auth) await endSession(state.auth);
    leave("");
  });

  useTask$(async () => {
    window.addEventListener(SIGNED_OUT, () => leave("Your session ended. Sign in again."));
    // Errors nothing else catches (a script that failed to load, a bug)
    // would only reach the console; show them instead.
    window.addEventListener("unhandledrejection", (e) => {
      state.error = `Something went wrong: ${errorText(e.reason)}`;
    });
    window.addEventListener("error", (e) => {
      state.error = `Something went wrong: ${e.message}`;
    });
    try {
      const health = await api.health();
      state.auth = health.auth;
      state.demo = health.demo;
      if (health.version < BACKEND_VERSION) {
        state.error = OUTDATED;
        state.outdated = true;
      }
    } catch (e) {
      state.checking = false;
      state.listing = false;
      state.error = `Can't reach the server: ${errorText(e)}`;
      return;
    }
    const outdated = state.error;
    await enter();
    if (outdated && !state.error) state.error = outdated;
  });

  const dragged = state.files.find((f) => f.id === state.dragging);

  if (state.checking) return <main class="login" aria-busy="true" />;
  if (state.auth && !state.user) {
    return (
      <>
        <Login config={state.auth} demo={state.demo} onDone$={enter} />
        {state.error && (
          <div class="toast" role="alert">
            <span class="toast-icon">
              <Icon name="alert" />
            </span>
            <span class="toast-text">{state.error}</span>
            <button
              class="ibtn"
              aria-label="Dismiss"
              onClick$={() => {
                state.error = "";
              }}
            >
              <Icon name="close" />
            </button>
          </div>
        )}
      </>
    );
  }

  return (
    <div
      class={["app", state.dragging && "dragging", !state.leftOpen && "no-left", !state.rightOpen && "no-right"]}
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
        pending={state.pending}
        listing={state.listing}
        dragging={state.dragging}
        user={state.auth ? state.user : ""}
        onSignOut$={signOut}
        onSelect$={select}
        onUpload$={upload}
        onDelete$={askRemove}
        onDrag$={$((id: string) => {
          state.dragging = id;
        })}
        onDropOn$={dropOn}
      />
      <Viewer
        file={state.files.find((f) => f.id === state.selected)}
        mode={state.mode}
        pages={state.viewing ? state.viewPages : state.pages}
        parts={state.viewing ? state.viewParts : state.parts}
        activePart={state.activePart}
        leftOpen={state.leftOpen}
        rightOpen={state.rightOpen}
        rendering={state.rendering}
        listing={state.listing}
        pdfUrl={state.viewing ? api.versionUrl(state.selected, state.viewing) : api.viewUrl(state.selected, state.version)}
        downloadUrl={state.viewing ? api.versionUrl(state.selected, state.viewing, true) : api.downloadUrl(state.selected)}
        viewing={viewingLabel(state.versions.find((v) => v.id === state.viewing))}
        status={state.status}
        error={state.error}
        others={state.files.filter((f) => f.id !== state.selected)}
        dragName={dragged && dragged.id !== state.selected ? dragged.name : ""}
        onMode$={$((m: ViewMode) => {
          closeEditor();
          state.mode = m;
        })}
        onUpdate$={update}
        onExitVersion$={exitVersion}
        onAdd$={$((source: string) => add(state.selected, source))}
        onAddFile$={$((file: File) => add(state.selected, file))}
        onUpload$={upload}
        onDrop$={$(() => dropOn(state.selected))}
        onPart$={$((index: number) => {
          state.activePart = index;
        })}
        onEditRun$={editRun}
        onMovePart$={movePart}
        onRemovePart$={removePart}
        onSplitPart$={splitPart}
        onToggleLeft$={$(() => toggleSide("left"))}
        onToggleRight$={$(() => toggleSide("right"))}
      />
      <aside class="form">
        <div class="inner">
        <header class="panel-head">
          <div class="toggle">
            {(["edit", "history"] as const).map((p) => (
              <button key={p} class={{ on: state.panel === p }} disabled={!state.selected} onClick$={() => showPanel(p)}>
                {p === "edit" ? "Content" : "History"}
              </button>
            ))}
          </div>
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
            onRestore$={askRestore}
          />
        )}
        </div>
      </aside>
      {state.error && (
        <div class="toast" role="alert">
          <span class="toast-icon">
            <Icon name="alert" />
          </span>
          <span class="toast-text">{state.error}</span>
          <button
            class="ibtn"
            aria-label="Dismiss"
            onClick$={() => {
              state.error = "";
            }}
          >
            <Icon name="close" />
          </button>
        </div>
      )}
      <ConfirmDialog
        open={!!state.dialog}
        title={state.dialog?.title ?? ""}
        message={state.dialog?.message ?? ""}
        confirmLabel={state.dialog?.confirm ?? ""}
        danger={state.dialog?.kind === "delete"}
        onConfirm$={$(() => answer(true))}
        onCancel$={$(() => answer(false))}
      />
    </div>
  );
});
