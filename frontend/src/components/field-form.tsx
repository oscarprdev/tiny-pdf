import { component$, useSignal, type QRL } from "@builder.io/qwik";
import { fieldLabel, type Field } from "../api";

interface Props {
  fields: Field[];
  loading: boolean;
  onChange$: QRL<(name: string, value: string) => void>;
}

export const FieldForm = component$<Props>(({ fields, loading, onChange$ }) => {
  const filter = useSignal("");
  const q = filter.value.trim().toLowerCase();
  const shown = q ? fields.filter((f) => `${f.label} ${f.name}`.toLowerCase().includes(q)) : fields;

  return (
    <aside class="form">
      <header class="panel-head">
        <span>Fields</span>
        <span class="muted small">{fields.length || ""}</span>
      </header>
      {fields.length > 8 && (
        <input class="search" placeholder="Filter fields…" bind:value={filter} />
      )}
      <div class="form-body">
        {loading && <p class="muted pad">Reading form…</p>}
        {!loading && fields.length === 0 && <p class="muted pad">This PDF has no form fields.</p>}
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
