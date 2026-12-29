"use client";

import { Upload } from "lucide-react";
import { useRef, useState, type DragEvent } from "react";
import { useSession } from "@/components/auth/session";
import { useRefreshFiles } from "@/components/files-provider";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { errorText } from "@/lib/api";
import { cn } from "@/lib/utils";

const isPdf = (file: File) => file.type === "application/pdf" || file.name.toLowerCase().endsWith(".pdf");

/** A box to drop PDFs on, or to choose them from the computer. They upload one after the other. */
export function UploadZone() {
  const refresh = useRefreshFiles();
  const { store } = useSession();
  const input = useRef<HTMLInputElement>(null);
  const [over, setOver] = useState(false);
  const [progress, setProgress] = useState<{ done: number; total: number; name: string } | null>(null);
  const [errors, setErrors] = useState<string[]>([]);

  async function upload(picked: File[]) {
    if (progress || picked.length === 0) return;
    const failed: string[] = picked.filter((f) => !isPdf(f)).map((f) => `“${f.name}” isn’t a PDF.`);
    const pdfs = picked.filter(isPdf);
    for (const [i, file] of pdfs.entries()) {
      setProgress({ done: i, total: pdfs.length, name: file.name });
      try {
        await store.upload(file);
      } catch (e) {
        failed.push(`“${file.name}”: ${errorText(e)}`);
      }
    }
    setProgress(null);
    setErrors(failed);
    if (pdfs.length > 0) refresh();
  }

  function drop(e: DragEvent) {
    e.preventDefault();
    setOver(false);
    void upload(Array.from(e.dataTransfer.files));
  }

  return (
    <section aria-label="Upload PDFs" className="flex flex-col gap-3">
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
          <p className="text-base font-medium">Drop PDFs here</p>
          <p className="text-muted-foreground">or choose them from your computer</p>
        </div>
        <Button disabled={!!progress} onClick={() => input.current?.click()}>
          {progress ? <Spinner /> : null}
          Choose PDFs
        </Button>
        <input
          ref={input}
          type="file"
          accept="application/pdf,.pdf"
          multiple
          hidden
          onChange={(e) => {
            const picked = Array.from(e.target.files ?? []);
            e.target.value = ""; // choosing the same file again must fire again
            void upload(picked);
          }}
        />
      </div>
      <div aria-live="polite" className="flex flex-col gap-1 empty:hidden">
        {progress && (
          <p className="text-muted-foreground">
            Uploading {progress.done + 1} of {progress.total} · {progress.name}
          </p>
        )}
        {errors.map((message) => (
          <p key={message} role="alert" className="text-destructive">
            {message}
          </p>
        ))}
      </div>
    </section>
  );
}
