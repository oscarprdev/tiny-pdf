"use client";

import Link from "next/link";
import { buttonClass } from "@/components/ui/button";
import { ErrorState } from "@/components/ui/error-state";

export default function Error({ error, reset }: { error: Error; reset: () => void }) {
  return (
    <ErrorState title="Couldn’t open this document" error={error} reset={reset}>
      <Link href="/" className={buttonClass({ variant: "ghost" })}>
        Back to the overview
      </Link>
    </ErrorState>
  );
}
