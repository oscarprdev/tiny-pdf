"use client";

import { startTransition, Suspense, use, useActionState, type FormEvent } from "react";
import { useSession } from "@/components/auth/session";
import { useRefreshFiles } from "@/components/files-provider";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui/spinner";
import { useErrorToast } from "@/components/use-error-toast";
import { type Page, type StoredFile } from "@/lib/api";
import { displayName } from "@/lib/format";
import { dismiss } from "@/lib/toast";
import type { Drawing } from "./ink";
import { NewCopy } from "./new-copy";
import { PlaceSignature } from "./place-signature";
import { heightRatio, place, type Put } from "./placement";
import { SignaturePad } from "./signature-pad";

export type PagesAnswer = { pages: Page[] } | { error: string; retry: boolean };

interface Props {
  pdfId: string;
  pages: Promise<PagesAnswer>;
  onRetry: () => void;
  drawing: Drawing;
  onDraw: (drawing: Drawing) => void;
  page: number; // from 1
  onPage: (page: number) => void;
  placement: Put | null; // null until it is moved or sized
  onPlace: (placement: Put) => void;
}

type Result = { status: "idle" } | { status: "done"; file: StoredFile };

/** Draw a signature and put it on a page of a copy. */
export function DrawMode(props: Props) {
  return (
    <Suspense
      fallback={
        <div role="status" aria-label="Loading the pages" className="flex flex-col gap-6">
          <Skeleton className="h-32" />
          <Skeleton className="aspect-[612/792] w-full rounded-xs" />
        </div>
      }
    >
      <DrawForm {...props} />
    </Suspense>
  );
}

function DrawForm({ pdfId, pages: request, onRetry, drawing, onDraw, page, onPage, placement, onPlace }: Props) {
  const answer = use(request);
  const refresh = useRefreshFiles();
  const { store } = useSession();
  const pages = "pages" in answer ? answer.pages : [];
  const number = Math.min(page, pages.length);
  const sheet = pages[number - 1];
  const { picture } = drawing;
  const ratio = sheet && picture ? heightRatio(sheet, picture) : null;
  const shown = picture && ratio !== null ? place(placement, ratio, picture.span) : null;

  const report = useErrorToast();
  const [result, sign, pending] = useActionState(async (): Promise<Result> => {
    if (!picture || !shown) return { status: "idle" };
    const key = `sign-draw:${pdfId}`;
    dismiss(key);
    try {
      const { files } = await store.runTool(pdfId, "sign-draw", {
        page: number,
        ...shown,
        image: picture.url.slice(picture.url.indexOf(",") + 1),
      });
      refresh();
      return { status: "done", file: files[0] };
    } catch (e) {
      report(key, `Couldn’t sign “${displayName(pdfId)}”`, e);
      return { status: "idle" };
    }
  }, { status: "idle" });

  if ("error" in answer) {
    return (
      <div className="flex flex-col items-start gap-3">
        <p role="alert" className={answer.retry ? "text-destructive" : "text-muted-foreground"}>
          {answer.error}
        </p>
        {answer.retry && (
          <Button variant="secondary" onClick={onRetry}>
            Try again
          </Button>
        )}
      </div>
    );
  }
  if (!sheet) return <p className="text-muted-foreground">This PDF has no pages.</p>;

  const submit = (event: FormEvent) => {
    event.preventDefault();
    startTransition(sign);
  };

  return (
    <form onSubmit={submit} className="flex flex-col gap-6">
      <div className="flex flex-col gap-2">
        <p className="text-muted-foreground">Puts your drawn signature on a copy of “{displayName(pdfId)}”. The original stays as it is.</p>
        <p className="text-xs text-muted-foreground">It’s a picture on the page, not a digital signature.</p>
      </div>

      <SignaturePad drawing={drawing} onDraw={onDraw} />

      <PlaceSignature
        sheet={sheet}
        number={number}
        count={pages.length}
        onPage={onPage}
        picture={picture}
        ratio={ratio}
        placement={shown}
        onMove={({ x, y }) => onPlace({ x, y, width: placement?.width ?? null })}
        onSize={onPlace}
      />

      <Button type="submit" disabled={pending || !picture}>
        {pending && <Spinner />}
        {pending ? "Signing…" : "Sign"}
      </Button>

      <div role="status" aria-live="polite">
        {result.status === "done" && !pending && <NewCopy title="Signed PDF created" file={result.file} />}
      </div>
    </form>
  );
}
