"use client";

import { usePathname, useSearchParams } from "next/navigation";

function useIdOn(path: string): string | null {
  const pathname = usePathname();
  const id = useSearchParams().get("id");
  return pathname === path && id ? id : null;
}

/** The id of the PDF whose detail view is open, or null. */
export const useActivePdf = () => useIdOn("/pdf");

/** The id of the document whose editor is open, or null. */
export const useActiveDoc = () => useIdOn("/doc");
