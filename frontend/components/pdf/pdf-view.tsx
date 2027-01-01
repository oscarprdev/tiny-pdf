"use client";

import { FileQuestion, Lock } from "lucide-react";
import Link from "next/link";
import { Suspense, use, useCallback, useEffect, useRef, useState } from "react";
import { useSession } from "@/components/auth/session";
import { DownloadButton } from "@/components/download-button";
import { PicturesNotice } from "@/components/pictures-notice";
import { buttonClass } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/empty-state";
import { Skeleton } from "@/components/ui/skeleton";
import { isProtected, type Page } from "@/lib/api";
import { APP_HOME } from "@/lib/files";
import { displayName } from "@/lib/format";
import { openTab } from "@/lib/tabs";
import { useActivePdf } from "@/lib/use-active-file";
import { usePictures } from "@/lib/use-pictures";

/** The detail view of the PDF in the address: its pages, and a way to download it. */
export function PdfView() {
  const id = useActivePdf();
  if (!id) {
    return (
      <EmptyState icon={FileQuestion} title="No PDF selected">
        <Link href={APP_HOME} className={buttonClass({ variant: "secondary", className: "mt-2" })}>
          Go to the overview
        </Link>
      </EmptyState>
    );
  }
  // A new PDF is a new component, so its request starts from scratch.
  return <OpenPdf key={id} id={id} />;
}

function OpenPdf({ id }: { id: string }) {
  // The request starts here, outside the <Suspense>: a component that suspends
  // on its first render loses its state, so it could not hold the promise.
  const { store } = useSession();
  // A protected PDF has no pages to show, which is not a failure: null.
  const [pages] = useState(() =>
    store.pages(id).catch((e: unknown) => {
      if (isProtected(e)) return null;
      throw e;
    }),
  );
  const name = displayName(id);

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex shrink-0 items-center gap-3 px-6 py-4">
        <h1 className="min-w-0 flex-1 truncate text-xl font-medium" title={name}>
          {name}
        </h1>
        <DownloadButton id={id} />
      </header>
      <div className="min-h-0 flex-1 overflow-auto px-6 pb-12">
        <Suspense fallback={<PagesSkeleton />}>
          <Pages id={id} request={pages} />
        </Suspense>
      </div>
    </div>
  );
}

function Pages({ id, request }: { id: string; request: Promise<Page[] | null> }) {
  const pages = use(request);
  const { store } = useSession();
  const list = useRef<HTMLOListElement>(null);
  const { failure, retry } = usePictures(list, store.picture);

  // Opening a PDF, by link or by address, gives it a tab that outlives this view.
  // Only once it has loaded: an address can name a file that isn't the reader's.
  useEffect(() => openTab(id), [id]);

  if (pages === null) {
    return (
      // The scroll container isn't flex, so this one is what centers the state.
      <div className="flex h-full flex-col">
        <EmptyState icon={Lock} title="This PDF is protected">
          <p className="text-muted-foreground">Its pages can’t be shown here. Download it to open it in a PDF reader.</p>
        </EmptyState>
      </div>
    );
  }
  if (pages.length === 0) {
    return <p className="py-12 text-center text-muted-foreground">This PDF has no pages.</p>;
  }
  return (
    <>
      <PicturesNotice failure={failure} onRetry={retry} />
      <ol ref={list} className="flex flex-col items-center gap-4">
        {pages.map((page, i) => (
          <li key={i} className="w-full max-w-[860px]">
            <PageSheet page={page} label={`Page ${i + 1} of ${pages.length}`} />
          </li>
        ))}
      </ol>
    </>
  );
}

/** One page. Its drawing is put in once, so React never undoes the pictures filled into it. */
function PageSheet({ page, label }: { page: Page; label: string }) {
  const draw = useCallback(
    (el: HTMLDivElement | null) => {
      // The backend draws the page and escapes its text, so this is its own markup.
      if (el) el.innerHTML = page.svg;
    },
    [page.svg],
  );
  return (
    <div
      ref={draw}
      className="pdf-page w-full rounded-xs bg-paper shadow-2xl shadow-black/40"
      style={{ aspectRatio: `${page.width} / ${page.height}` }}
      role="group"
      aria-label={label}
    />
  );
}

/** A page-shaped block while the pages are drawn. */
function PagesSkeleton() {
  return (
    <div role="status" aria-label="Loading the pages" className="flex justify-center">
      <Skeleton className="aspect-[612/792] w-full max-w-[860px] rounded-xs" />
    </div>
  );
}
