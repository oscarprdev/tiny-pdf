"use client";

import { Upload } from "lucide-react";
import { useRef, useState, type DragEvent } from "react";
import { useSession } from "@/components/auth/session";
import { useRefreshFiles } from "@/components/files-provider";
import { useToolAccess } from "@/components/tools/use-tool-access";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { errorText, madeFile } from "@/lib/api";
import type { ToolAccess } from "@/lib/tools";
import { cn } from "@/lib/utils";

const isPdf = (file: File) => file.type === "application/pdf" || file.name.toLowerCase().endsWith(".pdf");

/** The backend tools that make a PDF from a file of another kind. */
const TO_PDF = [
  { tool: "office-to-pdf", names: ["Word", "Excel", "PowerPoint", "HTML"], extensions: [".docx", ".xlsx", ".pptx", ".html", ".htm"] },
  { tool: "image-to-pdf", names: ["JPG", "PNG"], extensions: [".jpg", ".jpeg", ".png"] },
] as const;

const ACCEPT = ["application/pdf", ".pdf", ...TO_PDF.flatMap((t) => t.extensions)].join(",");

const toolFor = (file: File) => TO_PDF.find((t) => t.extensions.some((ext) => file.name.toLowerCase().endsWith(ext)))?.tool;

const list = new Intl.ListFormat("en-GB");

/** Why a file can't be sent, or null when it can. */
function refusal(file: File, accessTo: (tool: string) => ToolAccess): string | null {
  if (isPdf(file)) return null;
  const tool = toolFor(file);
  if (!tool) return `“${file.name}” can’t be added. Use a PDF, .docx, .xlsx, .pptx, .html, .jpg or .png file.`;
  switch (accessTo(tool)) {
    case "ok":
      return null;
    case "sign-in":
      return `Sign in to turn “${file.name}” into a PDF.`;
    case "unavailable":
      return `“${file.name}” can’t be turned into a PDF on this server.`;
  }
}

/**
 * A box to drop files on, or to choose them from the computer. PDFs upload as
 * they are, and the others are sent to be made into one, one after the other.
 */
export function UploadZone() {
  const refresh = useRefreshFiles();
  const { store, signIn } = useSession();
  const accessTo = useToolAccess();
  const input = useRef<HTMLInputElement>(null);
  const [over, setOver] = useState(false);
  const [progress, setProgress] = useState<{ done: number; total: number; name: string; converting: boolean } | null>(null);
  const [errors, setErrors] = useState<string[]>([]);

  const named = (access: ToolAccess) => list.format(TO_PDF.filter((t) => accessTo(t.tool) === access).flatMap((t) => t.names));
  const convertible = named("ok");
  const afterSignIn = named("sign-in");

  async function add(picked: File[]) {
    if (progress || picked.length === 0) return;
    const failed: string[] = [];
    const sent: File[] = [];
    for (const file of picked) {
      const reason = refusal(file, accessTo);
      if (reason) failed.push(reason);
      else sent.push(file);
    }
    for (const [i, file] of sent.entries()) {
      const tool = isPdf(file) ? undefined : toolFor(file);
      setProgress({ done: i, total: sent.length, name: file.name, converting: !!tool });
      try {
        if (tool) madeFile(await store.runUploadTool(tool, file));
        else await store.upload(file);
      } catch (e) {
        failed.push(`“${file.name}”: ${errorText(e)}`);
      }
    }
    setProgress(null);
    setErrors(failed);
    if (sent.length > 0) refresh();
  }

  function drop(e: DragEvent) {
    e.preventDefault();
    setOver(false);
    void add(Array.from(e.dataTransfer.files));
  }

  return (
    <section aria-label="Add files" className="flex flex-col gap-3">
      <div
        onDragOver={(e) => {
          e.preventDefault();
          setOver(true);
        }}
        onDragLeave={() => setOver(false)}
        onDrop={drop}
        className={cn(
          "flex flex-col items-center gap-4 rounded-panel px-6 py-10 text-center transition-colors",
          over ? "bg-accent" : "bg-secondary",
        )}
      >
        <Upload aria-hidden="true" className="size-8 text-muted-foreground" strokeWidth={1.5} />
        <div className="flex flex-col gap-1">
          <p className="text-base font-medium">{convertible ? "Drop files here" : "Drop PDFs here"}</p>
          <p className="text-muted-foreground">or choose them from your computer</p>
        </div>
        <Button disabled={!!progress} onClick={() => input.current?.click()}>
          {progress ? <Spinner /> : null}
          {convertible ? "Choose files" : "Choose PDFs"}
        </Button>
        {convertible && <p className="text-xs text-muted-foreground">{convertible} files become PDFs.</p>}
        {afterSignIn && (
          <p className="text-xs text-muted-foreground">
            <button
              type="button"
              onClick={signIn}
              className="rounded-sm text-foreground underline underline-offset-4 outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
            >
              Sign in
            </button>{" "}
            to turn {afterSignIn} files into PDFs.
          </p>
        )}
        <input
          ref={input}
          type="file"
          accept={ACCEPT}
          multiple
          hidden
          onChange={(e) => {
            const picked = Array.from(e.target.files ?? []);
            e.target.value = ""; // choosing the same file again must fire again
            void add(picked);
          }}
        />
      </div>
      <div aria-live="polite" className="flex flex-col gap-1 empty:hidden">
        {progress && (
          <p className="text-muted-foreground">
            {progress.converting ? "Converting" : "Uploading"} {progress.done + 1} of {progress.total} · {progress.name}
          </p>
        )}
        {errors.map((message, i) => (
          <p key={`${i} ${message}`} role="alert" className="text-destructive">
            {message}
          </p>
        ))}
      </div>
    </section>
  );
}
