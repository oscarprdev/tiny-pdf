"use client";

import { FileQuestion } from "lucide-react";
import Link from "next/link";
import { Suspense, use, useEffect, useState } from "react";
import { useSession } from "@/components/auth/session";
import { buttonClass } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/empty-state";
import { Skeleton } from "@/components/ui/skeleton";
import type { WordDoc } from "@/lib/api";
import { APP_HOME } from "@/lib/files";
import { displayName } from "@/lib/format";
import { openTab } from "@/lib/tabs";
import { useActiveDoc } from "@/lib/use-active-file";
import { DocEditor } from "./doc-editor";
import { DocHeader } from "./doc-header";

/** The detail view of the document in the address: the editor for its text. */
export function DocView() {
  const id = useActiveDoc();
  if (!id) {
    return (
      <EmptyState icon={FileQuestion} title="No document selected">
        <Link href={APP_HOME} className={buttonClass({ variant: "secondary", className: "mt-2" })}>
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
  const { store } = useSession();
  const [request] = useState(() => store.doc(id));

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <Suspense fallback={<Loading name={displayName(id)} />}>
        <Loaded id={id} request={request} />
      </Suspense>
    </div>
  );
}

function Loaded({ id, request }: { id: string; request: Promise<WordDoc> }) {
  const doc = use(request);

  // Opening a document, by link or by address, gives it a tab that outlives this view.
  // Only once it has loaded: an address can name a file that isn't the reader's.
  useEffect(() => openTab(id), [id]);

  return <DocEditor id={id} doc={doc} />;
}

function Loading({ name }: { name: string }) {
  return (
    <>
      <DocHeader name={name} />
      <div role="status" aria-label="Loading the document" className="min-h-0 flex-1 overflow-hidden px-6 pb-12">
        <Skeleton className="mx-auto h-[60dvh] w-full max-w-[860px] rounded-xs" />
      </div>
    </>
  );
}
