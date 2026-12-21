import type { Metadata } from "next";
import { Suspense } from "react";
import { DocView } from "@/components/doc/doc-view";

export const metadata: Metadata = { title: "Document" };

export default function Page() {
  // The document is named in the address (?id=), which is only known in the browser.
  return (
    <Suspense>
      <DocView />
    </Suspense>
  );
}
