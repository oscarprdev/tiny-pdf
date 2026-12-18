import { $, component$, useStore, useTask$ } from "@builder.io/qwik";
import { api, errorText, type Field, type PdfFile } from "./api";
import { flushEdits, queueEdit } from "./autosave";
import { FieldForm } from "./components/field-form";
import { Sidebar } from "./components/sidebar";
import { Viewer } from "./components/viewer";

interface State {
  files: PdfFile[];
  selected: string;
  fields: Field[];
  version: number; // bumped after each save to reload the preview
  status: "" | "saving" | "saved" | "error";
  error: string;
  loading: boolean;
  uploading: boolean;
}

export const App = component$(() => {
  const state = useStore<State>({
    files: [],
    selected: "",
    fields: [],
    version: 0,
    status: "",
    error: "",
    loading: false,
    uploading: false,
  });

  const refresh = $(async () => {
    state.files = await api.list();
  });

  const select = $(async (id: string) => {
    await flushEdits();
    Object.assign(state, { selected: id, fields: [], status: "", error: "" });
    if (!id) return;
    state.loading = true;
    try {
      const fields = await api.fields(id);
      if (state.selected === id) state.fields = fields;
    } catch (e) {
      state.error = errorText(e);
    } finally {
      state.loading = false;
    }
  });

  const save = $(async (id: string, values: Record<string, string>) => {
    state.status = "saving";
    try {
      await api.fill(id, values);
      if (state.selected === id) {
        state.version++;
        state.status = "saved";
        state.error = "";
      }
      refresh();
    } catch (e) {
      state.status = "error";
      state.error = errorText(e);
    }
  });

  const change = $((name: string, value: string) => {
    const field = state.fields.find((f) => f.name === name);
    if (field) field.value = value;
    queueEdit(state.selected, name, value, save);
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
        version={state.version}
        status={state.status}
        error={state.error}
      />
      <FieldForm fields={state.fields} loading={state.loading} onChange$={change} />
    </div>
  );
});
