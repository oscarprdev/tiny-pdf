import { component$, useSignal, type QRL } from "@builder.io/qwik";
import { editKey, fieldLabel, type Field, type TextEdit } from "../api";

interface Props {
  fields: Field[];
  edits: TextEdit[];
  loading: boolean;
  onChange$: QRL<(name: string, value: string) => void>;
  onEditText$: QRL<(edit: TextEdit, text: string) => void>;
}

export const FieldForm = component$<Props>(({ fields, edits, loading, onChange$, onEditText$ }) => {
  const filter = useSignal("");
  const q = filter.value.trim().toLowerCase();
  const shown = q ? fields.filter((f) => `${f.label} ${f.name}`.toLowerCase().includes(q)) : fields;

  return (
    <aside class="form">
      <header class="panel-head">
        <span>Edit</span>
        <span class="muted small">{edits.length + fields.length || ""}</span>
      </header>
      <div class="form-body">
        <h3 class="section">Text</h3>
        {edits.length === 0 && <p class="muted hint">Select text in the PDF and click Update to change it.</p>}
        {edits.map((e) => (
          <div key={editKey(e)} class="field">
            <span class="label" title={e.original}>
              Page {e.page + 1} · was “{e.original}”
            </span>
            <textarea
              data-edit={editKey(e)}
              rows={Math.min(6, Math.max(1, Math.ceil(e.text.length / 38)))}
              value={e.text}
              onInput$={(_, el) => onEditText$(e, el.value)}
            />
          </div>
        ))}

        <h3 class="section">Form fields</h3>
        {loading && <p class="muted hint">Reading form…</p>}
        {!loading && fields.length === 0 && <p class="muted hint">This PDF has no form fields.</p>}
        {fields.length > 8 && <input class="search" placeholder="Filter fields…" bind:value={filter} />}
        {shown.map((f) => (
          <div key={f.name} class="field" title={f.name}>
            {f.type === "checkbox" ? (
              <label class="check">
                <input
                  type="checkbox"
                  checked={f.value !== "Off"}
                  disabled={f.readOnly}
                  onChange$={(_, el) => onChange$(f.name, el.checked ? (f.options?.[0] ?? "Yes") : "Off")}
                />
                <span>{fieldLabel(f)}</span>
              </label>
            ) : (
              <>
                <span class="label">{fieldLabel(f)}</span>
                {f.type === "radio" && (
                  <div class="radios">
                    {(f.options ?? []).map((o) => (
                      <label key={o} class="check">
                        <input
                          type="radio"
                          name={f.name}
                          checked={f.value === o}
                          disabled={f.readOnly}
                          onChange$={() => onChange$(f.name, o)}
                        />
                        <span>{o}</span>
                      </label>
                    ))}
                  </div>
                )}
                {f.type === "choice" && (
                  <select disabled={f.readOnly} onChange$={(_, el) => onChange$(f.name, el.value)}>
                    {[...new Set(["", ...(f.options ?? []), f.value])].map((o) => (
                      <option key={o} value={o} selected={o === f.value}>
                        {o || "—"}
                      </option>
                    ))}
                  </select>
                )}
                {f.type === "text" &&
                  (f.multiline ? (
                    <textarea
                      rows={4}
                      value={f.value}
                      disabled={f.readOnly}
                      onInput$={(_, el) => onChange$(f.name, el.value)}
                    />
                  ) : (
                    <input
                      value={f.value}
                      maxLength={f.maxLen || undefined}
                      disabled={f.readOnly}
                      onInput$={(_, el) => onChange$(f.name, el.value)}
                    />
                  ))}
              </>
            )}
          </div>
        ))}
      </div>
    </aside>
  );
});
