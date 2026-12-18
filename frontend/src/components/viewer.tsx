import { component$ } from "@builder.io/qwik";
import { api, type PdfFile } from "../api";

interface Props {
  file?: PdfFile;
  version: number;
  status: string;
  error: string;
}

const statusText: Record<string, string> = { saving: "Saving…", saved: "Saved", error: "Error" };

export const Viewer = component$<Props>(({ file, version, status, error }) => (
  <main class="viewer">
    <header class="panel-head">
      <span class="file-name">{file?.name ?? "No PDF selected"}</span>
      <span class={["status", status]} title={error}>
        {error || statusText[status] || ""}
      </span>
      {file && (
        <a class="button" href={api.downloadUrl(file.id)} download={file.name}>
          Download
        </a>
      )}
    </header>
    {file ? (
      <iframe key={file.id} class="pdf" title={file.name} src={api.viewUrl(file.id, version)} />
    ) : (
      <div class="empty muted">Upload a PDF to start editing.</div>
    )}
  </main>
));
