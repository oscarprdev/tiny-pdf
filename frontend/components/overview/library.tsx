"use client";

import { ChevronDown, FileText, Search, SearchX } from "lucide-react";
import { useState } from "react";
import { useFiles } from "@/components/files-provider";
import { Button } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/empty-state";
import { Input } from "@/components/ui/input";
import type { StoredFile } from "@/lib/api";
import { FileCard } from "./file-card";

const SORTS = {
  newest: { label: "Newest first", compare: (a: StoredFile, b: StoredFile) => b.updated.localeCompare(a.updated) },
  oldest: { label: "Oldest first", compare: (a: StoredFile, b: StoredFile) => a.updated.localeCompare(b.updated) },
  name: { label: "Name, A to Z", compare: (a: StoredFile, b: StoredFile) => a.name.localeCompare(b.name, undefined, { numeric: true }) },
  "name-desc": { label: "Name, Z to A", compare: (a: StoredFile, b: StoredFile) => b.name.localeCompare(a.name, undefined, { numeric: true }) },
  size: { label: "Largest first", compare: (a: StoredFile, b: StoredFile) => b.size - a.size },
} as const;

type SortKey = keyof typeof SORTS;

/** The uploaded PDFs, and the documents made from them, as a grid with a search and a sort above it. */
export function Library() {
  const files = useFiles();
  const [query, setQuery] = useState("");
  const [sort, setSort] = useState<SortKey>("newest");

  const needle = query.trim().toLowerCase();
  const shown = files.filter((f) => f.name.toLowerCase().includes(needle)).toSorted(SORTS[sort].compare);

  if (files.length === 0) {
    return (
      <EmptyState icon={FileText} title="No files yet">
        <p className="text-muted-foreground">Drop a PDF above to start. It will show up here.</p>
      </EmptyState>
    );
  }

  return (
    <section aria-labelledby="library-heading" className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <h2 id="library-heading" className="me-auto text-base font-medium">
          Your files <span className="ms-1 font-normal text-muted-foreground tabular-nums">{files.length}</span>
        </h2>
        <div className="relative w-full sm:w-64">
          <Search aria-hidden="true" className="pointer-events-none absolute start-3.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            type="search"
            aria-label="Search files"
            placeholder="Search by name"
            autoComplete="off"
            spellCheck={false}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="ps-10"
          />
        </div>
        <div className="relative">
          <select
            aria-label="Sort files"
            value={sort}
            onChange={(e) => setSort(e.target.value as SortKey)}
            className="h-9 cursor-pointer appearance-none rounded-pill bg-secondary ps-4 pe-10 text-base text-foreground sm:text-sm outline-none transition-colors hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
          >
            {Object.entries(SORTS).map(([key, { label }]) => (
              <option key={key} value={key}>
                {label}
              </option>
            ))}
          </select>
          <ChevronDown aria-hidden="true" className="pointer-events-none absolute end-3.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
        </div>
      </div>

      {shown.length === 0 ? (
        <EmptyState icon={SearchX} title={`No files match “${query.trim()}”`}>
          <Button variant="secondary" size="sm" onClick={() => setQuery("")}>
            Clear search
          </Button>
        </EmptyState>
      ) : (
        <ul className="grid grid-cols-[repeat(auto-fill,minmax(10.5rem,1fr))] gap-2">
          {shown.map((file) => (
            <li key={file.id} className="min-w-0">
              <FileCard file={file} />
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
