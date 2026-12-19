import { $, component$, useStore, useTask$ } from "@builder.io/qwik";
import { api, BACKEND_VERSION, editKey, errorText, OUTDATED, type Field, type Page, type PdfFile, type TextEdit, type TextSelection } from "./api";
import { flushSaves, queueSave, runSave } from "./autosave";
import { FieldForm } from "./components/field-form";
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
  outdated: boolean; // the running backend lacks endpoints this UI uses
}

const renders = { latest: 0 }; // only the newest page render is applied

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
    outdated: false,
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

  const select = $(async (id: string) => {
    await flushSaves();
    Object.assign(state, { selected: id, fields: [], edits: [], pages: [], status: "", error: state.outdated ? OUTDATED : "" });
    if (!id) return;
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
    state.edits = [...state.edits.filter((e) => editKey(e) !== editKey(created!)), created];
    const key = editKey(created);
    setTimeout(() => {
      const input = document.querySelector<HTMLTextAreaElement>(`[data-edit="${key}"]`);
      input?.focus();
      input?.select();
    }, 50);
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

  return (
    <div
      class="app"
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
        onSelect$={select}
        onUpload$={upload}
        onDelete$={remove}
      />
      <Viewer
        file={state.files.find((f) => f.id === state.selected)}
        mode={state.mode}
        pages={state.pages}
        rendering={state.rendering}
        version={state.version}
        status={state.status}
        error={state.error}
        onMode$={$((m: ViewMode) => {
          state.mode = m;
        })}
        onUpdate$={update}
      />
      <FieldForm
        fields={state.fields}
        edits={state.edits}
        loading={state.loading}
        onChange$={change}
        onEditText$={editText}
      />
    </div>
  );
});
