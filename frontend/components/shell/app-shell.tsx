"use client";

import type { ReactNode } from "react";
import { useSession } from "@/components/auth/session";
import { SignedDialog } from "@/components/signed-dialog";
import { Toaster } from "@/components/ui/toaster";
import { RightPanel } from "./right-panel";
import { Sidebar } from "./sidebar";
import { TabBar } from "./tab-bar";
import { TopBar } from "./top-bar";
import { useNotice } from "./use-notice";

/**
 * A top bar over three columns: the sidebar with the overview and the tools,
 * the main view, and the details of the chosen tool. The pages render inside
 * the main view.
 */
export function AppShell({ children }: { children: ReactNode }) {
  const { outdated } = useSession();
  useNotice();
  return (
    <>
      <a
        href="#main"
        className="sr-only z-50 rounded-pill bg-primary px-4 py-2 text-primary-foreground focus:not-sr-only focus:fixed focus:start-4 focus:top-4"
      >
        Skip to content
      </a>
      <div className="grid h-dvh grid-cols-[auto_minmax(0,1fr)_auto] grid-rows-[auto_minmax(0,1fr)]">
        <TopBar />
        <Sidebar />
        <main id="main" className="canvas flex min-h-0 min-w-0 flex-col overflow-hidden">
          <TabBar />
          {outdated && (
            <p role="status" className="mx-3 mt-3 rounded-tile border bg-card px-4 py-2 text-muted-foreground">
              The server is running an older version. Restart it to get every feature.
            </p>
          )}
          <div className="flex min-h-0 flex-1 flex-col">{children}</div>
        </main>
        <RightPanel />
      </div>
      <SignedDialog />
      <Toaster />
    </>
  );
}
