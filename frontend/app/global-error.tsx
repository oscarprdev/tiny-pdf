"use client";

import "./globals.css";
import { Button } from "@/components/ui/button";
import { ErrorState } from "@/components/ui/error-state";

/**
 * A failure in the shell itself (sidebar, tabs, sign-in gate). It replaces the
 * root layout, so it brings its own document, styles and dark theme. A reload
 * starts the app from scratch, which a retry of the same tree may not.
 */
export default function GlobalError() {
  return (
    <html lang="en" className="dark">
      <body>
        <title>Something went wrong · tiny-pdf</title>
        <main className="flex h-dvh">
          <ErrorState title="Something went wrong" message="tiny-pdf ran into a problem it couldn’t recover from. Reload the page to start again.">
            <Button variant="secondary" onClick={() => window.location.reload()}>
              Reload
            </Button>
          </ErrorState>
        </main>
      </body>
    </html>
  );
}
