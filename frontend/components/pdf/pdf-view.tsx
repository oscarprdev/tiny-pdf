"use client";

import { FileQuestion } from "lucide-react";
import Link from "next/link";
import { Suspense, use, useEffect, useState } from "react";
import { useSession } from "@/components/auth/session";
import { DownloadButton } from "@/components/download-button";
import { buttonClass } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/empty-state";
import { Skeleton } from "@/components/ui/skeleton";
import type { Page } from "@/lib/api";
import { displayName } from "@/lib/format";
import { openTab } from "@/lib/tabs";
import { useActivePdf } from "@/lib/use-active-file";

/** The detail view of the PDF in the address: its pages, and a way to download it. */
export function PdfView() {
  const id = useActivePdf();
  if (!id) {
    return (
      <EmptyState icon={FileQuestion} title="No PDF selected">
        <Link href="/" className={buttonClass({ variant: "secondary", className: "mt-2" })}>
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
  const [pages] = useState(() => store.pages(id));
  const name = displayName(id);

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex shrink-0 items-center gap-3 px-6 py-4">
        <h1 className="min-w-0 flex-1 truncate text-base font-medium" title={name}>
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

function Pages({ id, request }: { id: string; request: Promise<Page[]> }) {
  const pages = use(request);

  // Opening a PDF, by link or by address, gives it a tab that outlives this view.
  // Only once it has loaded: an address can name a file that isn't the reader's.
  useEffect(() => openTab(id), [id]);

  if (pages.length === 0) {
    return <p className="py-12 text-center text-muted-foreground">This PDF has no pages.</p>;
  }
  return (
    <ol className="flex flex-col items-center gap-4">
      {pages.map((page, i) => (
        <li key={i} className="w-full max-w-[860px]">
          <div
            className="pdf-page w-full rounded-xs bg-paper shadow-2xl shadow-black/40"
            style={{ aspectRatio: `${page.width} / ${page.height}` }}
            role="group"
            aria-label={`Page ${i + 1} of ${pages.length}`}
            // The backend draws the page and escapes its text, so this is its own markup.
            dangerouslySetInnerHTML={{ __html: page.svg }}
          />
        </li>
      ))}
    </ol>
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
