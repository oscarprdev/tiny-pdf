"use client";

import { Suspense, type ReactNode } from "react";
import { AuthGate } from "@/components/auth/auth-gate";
import { BootScreen } from "@/components/auth/boot-screen";
import { FilesProvider } from "@/components/files-provider";
import { AppShell } from "@/components/shell/app-shell";
import { WorkspaceProvider } from "@/components/shell/workspace";

/**
 * Everything the pages need: the sign-in gate, the PDF list, the chosen tool
 * and the three-column shell. The suspense boundary is for the shell, which
 * reads the address, and for the gate, which waits for the session check.
 */
export function Providers({ children }: { children: ReactNode }) {
  return (
    <Suspense fallback={<BootScreen />}>
      <AuthGate>
        <FilesProvider>
          <WorkspaceProvider>
            <AppShell>{children}</AppShell>
          </WorkspaceProvider>
        </FilesProvider>
      </AuthGate>
    </Suspense>
  );
}
