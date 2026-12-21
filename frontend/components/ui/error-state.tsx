"use client";

import { TriangleAlert } from "lucide-react";
import type { ReactNode } from "react";
import { Button } from "./button";
import { EmptyState } from "./empty-state";

/** For an error boundary: what failed, why when it is known, and a way to try again. */
export function ErrorState({ title, error, reset, children }: { title: string; error: Error; reset: () => void; children?: ReactNode }) {
  return (
    <EmptyState icon={TriangleAlert} title={title}>
      <p role="alert" className="text-muted-foreground">
        {error.message}
      </p>
      <div className="mt-2 flex items-center gap-2">
        <Button variant="secondary" onClick={reset}>
          Try again
        </Button>
        {children}
      </div>
    </EmptyState>
  );
}
