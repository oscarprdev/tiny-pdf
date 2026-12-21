"use client";

import { usePathname, useSearchParams } from "next/navigation";

/** The id of the PDF whose detail view is open, or null on the overview. */
export function useActivePdf(): string | null {
  const pathname = usePathname();
  const id = useSearchParams().get("id");
  return pathname === "/pdf" && id ? id : null;
}

/** The address of a PDF's detail view. */
export const pdfHref = (id: string) => `/pdf?id=${encodeURIComponent(id)}`;
