import { Suspense } from "react";
import { Skeleton } from "@/components/ui/skeleton";
import { EarlierFilesNotice } from "./earlier-files-notice";
import { Library } from "./library";
import { UploadZone } from "./upload-zone";

/** The first view: a box to add PDFs, and the files made so far. */
export function Overview() {
  return (
    <div className="flex-1 overflow-auto p-6">
      <div className="mx-auto flex max-w-5xl flex-col gap-8">
        <h1 id="overview-heading" tabIndex={-1} className="text-3xl font-medium outline-none">
          Overview
        </h1>
        <EarlierFilesNotice focusOnDismiss="overview-heading" />
        <UploadZone />
        <Suspense fallback={<LibrarySkeleton />}>
          <Library />
        </Suspense>
      </div>
    </div>
  );
}

/** The same toolbar and grid as the library, so nothing moves when it loads. */
function LibrarySkeleton() {
  return (
    <div role="status" aria-label="Loading your files" className="flex flex-col gap-4">
      <div className="flex items-center justify-between gap-3">
        <Skeleton className="h-6 w-28" />
        <Skeleton className="h-9 w-64 rounded-pill" />
      </div>
      <div className="grid grid-cols-[repeat(auto-fill,minmax(10.5rem,1fr))] gap-2">
        {Array.from({ length: 6 }, (_, i) => (
          <div key={i} className="flex flex-col gap-3 rounded-tile border bg-muted p-2">
            <Skeleton className="aspect-[3/4] rounded-icon" />
            <Skeleton className="h-4 w-3/4" />
          </div>
        ))}
      </div>
    </div>
  );
}
