import { component$, type QRL } from "@builder.io/qwik";
import { api, formatDateTime, formatSize, kindLabel, timeAgo, type Change, type HistoryVersion } from "../api";

interface Props {
  fileId: string;
  versions: HistoryVersion[];
  loading: boolean;
  viewing: string;
  changes: Change[] | null;
  onView$: QRL<(ver: string) => void>;
  onRestore$: QRL<(ver: string) => void>;
}

export const HistoryPanel = component$<Props>(({ fileId, versions, loading, viewing, changes, onView$, onRestore$ }) => (
  <div class="form-body">
    {loading && versions.length === 0 && <p class="muted hint">Loading history</p>}
    {!loading && versions.length === 0 && (
      <p class="muted hint">No changes yet. Every change you save is kept here.</p>
    )}
    <ol class="versions">
      {versions.map((v) => (
        <li key={v.id} class={["version", viewing === v.id && "open"]}>
          <button class="version-row" onClick$={() => onView$(v.id)}>
            <span class="version-kind">{kindLabel[v.kind]}</span>
            {v.current && <span class="badge">Current</span>}
            <span class="muted small" title={formatDateTime(v.time)}>
              {timeAgo(v.time)}
            </span>
          </button>
          {viewing === v.id && (
            <div class="version-body">
              {changes === null && <p class="muted hint">Loading changes</p>}
              {changes?.length === 0 && (
                <p class="muted hint">{v.kind === "upload"
                    ? "The file as it was uploaded."
                    : v.kind === "cut"
                      ? "A piece of a page was moved."
                      : "No visible changes."}</p>
              )}
              {!!changes?.length && (
                <ul class="changes">
                  {changes.map((c, i) => (
                    <li key={i}>
                      <span class="label">{c.label}</span>
                      <span class="change">
                        <del>{c.before || "empty"}</del>
                        <span class="muted"> → </span>
                        <ins>{c.after || "empty"}</ins>
                      </span>
                    </li>
                  ))}
                </ul>
              )}
              <div class="version-actions">
                {!v.current && (
                  <button class="button" onClick$={() => onRestore$(v.id)}>
                    Restore
                  </button>
                )}
                <a class="button ghost" href={api.versionUrl(fileId, v.id, true)}>
                  Download
                </a>
                <span class="muted small">{formatSize(v.size)}</span>
              </div>
            </div>
          )}
        </li>
      ))}
    </ol>
  </div>
));
