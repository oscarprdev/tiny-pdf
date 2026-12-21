import type { ReactNode } from "react";

/** The name of a document, and what can be done with it on the right. */
export function DocHeader({ name, children }: { name: string; children?: ReactNode }) {
  return (
    <header className="flex shrink-0 items-center gap-3 px-6 py-4">
      <h1 className="min-w-0 flex-1 truncate text-base font-medium" title={name}>
        {name}
      </h1>
      {children}
    </header>
  );
}
