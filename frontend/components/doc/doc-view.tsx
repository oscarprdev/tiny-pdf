"use client";

import { Download, FileQuestion } from "lucide-react";
import Link from "next/link";
import { Suspense, use, useEffect, useState, type ReactNode } from "react";
import { buttonClass } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/empty-state";
import { Skeleton } from "@/components/ui/skeleton";
import { api, type WordDoc } from "@/lib/api";
import { displayName } from "@/lib/format";
import { openTab } from "@/lib/tabs";
import { useActiveDoc } from "@/lib/use-active-file";
import { DocSheet } from "./doc-sheet";

/** The detail view of the document in the address: its text, and a way to download it. */
export function DocView() {
  const id = useActiveDoc();
  if (!id) {
    return (
      <EmptyState icon={FileQuestion} title="No document selected">
        <Link href="/" className={buttonClass({ variant: "secondary", className: "mt-2" })}>
          Go to the overview
        </Link>
      </EmptyState>
    );
  }
  // A new document is a new component, so its request starts from scratch.
  return <OpenDoc key={id} id={id} />;
}

function OpenDoc({ id }: { id: string }) {
  // The request starts here, outside the <Suspense>, so the state that holds it survives the wait.
  const [request] = useState(() => api.doc(id));

  // Opening a document, by link or by address, gives it a tab that outlives this view.
  useEffect(() => openTab(id), [id]);

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <Suspense fallback={<Loading name={displayName(id)} />}>
        <Loaded id={id} request={request} />
      </Suspense>
    </div>
  );
}

function Header({ name, children }: { name: string; children?: ReactNode }) {
  return (
    <header className="flex shrink-0 items-center gap-3 px-6 py-4">
      <h1 className="min-w-0 flex-1 truncate text-base font-medium" title={name}>
        {name}
      </h1>
      {children}
    </header>
  );
}

function Loaded({ id, request }: { id: string; request: Promise<WordDoc> }) {
  const doc = use(request);
  return (
    <>
      <Header name={displayName(id)}>
        <a href={api.docDownloadUrl(id)} download className={buttonClass()}>
          <Download aria-hidden="true" />
          Download
        </a>
      </Header>
      <div className="min-h-0 flex-1 overflow-auto px-6 pb-12">
        <DocSheet id={id} doc={doc} />
      </div>
    </>
  );
}

function Loading({ name }: { name: string }) {
  return (
    <>
      <Header name={name} />
      <div role="status" aria-label="Loading the document" className="min-h-0 flex-1 overflow-hidden px-6 pb-12">
        <Skeleton className="mx-auto h-[60dvh] w-full max-w-[860px] rounded-xs" />
      </div>
    </>
  );
}
