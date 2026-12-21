"use client";

import { createContext, use, useState, useTransition, type ReactNode } from "react";
import { api, type StoredFile } from "@/lib/api";

interface Files {
  list: Promise<StoredFile[]>;
  refresh: () => void;
}

const FilesContext = createContext<Files | null>(null);

/**
 * Holds the request for the list of PDFs. Components read it with use() under
 * a <Suspense>, and refresh() swaps in a new request inside a transition, so
 * the old list stays on screen until the new one arrives.
 */
export function FilesProvider({ children }: { children: ReactNode }) {
  const [list, setList] = useState(startList);
  const [, startTransition] = useTransition();
  const refresh = () => startTransition(() => setList(startList()));
  return <FilesContext value={{ list, refresh }}>{children}</FilesContext>;
}

function startList() {
  const request = api.list();
  request.catch(() => undefined); // a failure shows where the list is read; this only keeps it from being reported twice
  return request;
}

function useFilesContext(): Files {
  const files = use(FilesContext);
  if (!files) throw new Error("FilesProvider is missing");
  return files;
}

/** The PDFs, newest first as the backend sends them. Suspends while loading and throws when the request failed. */
export function useFiles(): StoredFile[] {
  return use(useFilesContext().list);
}

export const useRefreshFiles = () => useFilesContext().refresh;
