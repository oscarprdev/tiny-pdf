"use client";

import { Suspense, use, useState } from "react";
import { useSession } from "@/components/auth/session";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { errorText, isProtected, type FileStore, type Page } from "@/lib/api";
import { displayName } from "@/lib/format";
import { PageList } from "./page-list";
import { MAX_PAGES } from "./pages";

type Loaded = { pages: Page[] } | { locked: true } | { error: string };

// A failure is a value here: the panel is outside the page's error boundary.
const load = (store: FileStore, id: string): Promise<Loaded> =>
  store.pages(id).then(
    (pages) => ({ pages }),
    (e) => (isProtected(e) ? { locked: true } : { error: errorText(e) }),
  );

/**
 * Put the pages in the order and shape wanted, and make a new PDF of them. The
 * PDF itself is never changed.
 */
export function OrganizePanel({ pdfId }: { pdfId: string }) {
  const { store } = useSession();
  // Asked for once, outside the <Suspense>, which would lose it.
  const [request, setRequest] = useState(() => load(store, pdfId));

  return (
    <div className="flex min-h-0 flex-col gap-4">
      <p className="text-muted-foreground">Makes a new PDF from “{displayName(pdfId)}”. The PDF stays as it is.</p>
      <Suspense fallback={<ListSkeleton />}>
        <Loader pdfId={pdfId} request={request} onRetry={() => setRequest(load(store, pdfId))} />
      </Suspense>
    </div>
  );
}

function Loader({ pdfId, request, onRetry }: { pdfId: string; request: Promise<Loaded>; onRetry: () => void }) {
  const loaded = use(request);
  if ("locked" in loaded) {
    return <p className="text-muted-foreground">This PDF is protected, so its pages can’t be organized.</p>;
  }
  if ("error" in loaded) {
    return (
      <div className="flex flex-col items-start gap-2">
        <p role="alert" className="text-destructive">
          {loaded.error}
        </p>
        <Button variant="secondary" size="sm" onClick={onRetry}>
          Try again
        </Button>
      </div>
    );
  }
  const { length } = loaded.pages;
  if (length === 0) return <p className="text-muted-foreground">This PDF has no pages.</p>;
  if (length > MAX_PAGES) {
    return (
      <p className="text-muted-foreground">
        This PDF has {length} pages, and Organize takes up to {MAX_PAGES}. Split it into smaller PDFs first.
      </p>
    );
  }
  return <PageList pdfId={pdfId} pages={loaded.pages} />;
}

function ListSkeleton() {
  return (
    <div role="status" aria-label="Loading the pages" className="flex flex-col gap-2">
      {Array.from({ length: 3 }, (_, i) => (
        <Skeleton key={i} className="h-20" />
      ))}
    </div>
  );
}
