import type { Metadata } from "next";
import { Suspense } from "react";
import { PdfView } from "@/components/pdf/pdf-view";

export const metadata: Metadata = { title: "PDF" };

export default function Page() {
  // The PDF is named in the address (?id=), which is only known in the browser.
  return (
    <Suspense>
      <PdfView />
    </Suspense>
  );
}
