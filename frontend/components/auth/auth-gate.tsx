"use client";

import { TriangleAlert } from "lucide-react";
import { use, useEffect, useState, useSyncExternalStore, type ReactNode } from "react";
import { EmptyState } from "@/components/ui/empty-state";
import { Button } from "@/components/ui/button";
import { api, BACKEND_VERSION, errorText, SIGNED_OUT } from "@/lib/api";
import { currentUser, signOut as endSession, type AuthConfig, type User } from "@/lib/auth";
import { clearTabs } from "@/lib/tabs";
import { BootScreen } from "./boot-screen";
import { Login } from "./login";
import { SessionContext } from "./session";

type Boot =
  | { kind: "error"; message: string }
  | { kind: "open"; outdated: boolean; canSave: boolean } // the backend needs no sign-in
  | { kind: "auth"; config: AuthConfig; demo: boolean; user: User | null; outdated: boolean; canSave: boolean };

// One request to the backend and Auth Manager per page load. It never
// rejects: a failure is a Boot of its own kind, so the gate can show it.
let booting: Promise<Boot> | null = null;
const boot = () => (booting ??= fetchBoot());

async function fetchBoot(): Promise<Boot> {
  try {
    const health = await api.health();
    const outdated = health.version < BACKEND_VERSION;
    const canSave = health.save;
    if (!health.auth) return { kind: "open", outdated, canSave };
    const user = await currentUser(health.auth);
    return { kind: "auth", config: health.auth, demo: health.demo, user, outdated, canSave };
  } catch (e) {
    return { kind: "error", message: errorText(e) };
  }
}

const subscribe = () => () => {};

/** False while the page is prerendered and during hydration, true after. */
function useHydrated() {
  return useSyncExternalStore(subscribe, () => true, () => false);
}

/** Shows the app to a signed-in user, the sign-in form to everyone else. */
export function AuthGate({ children }: { children: ReactNode }) {
  // The token lives in the browser, so nothing here can be prerendered.
  return useHydrated() ? <Gate>{children}</Gate> : <BootScreen />;
}

function Gate({ children }: { children: ReactNode }) {
  const result = use(boot());
  const [user, setUser] = useState<User | null>(result.kind === "auth" ? result.user : null);

  // A request the backend refused because the session ended: back to sign-in.
  useEffect(() => {
    const ended = () => setUser(null);
    window.addEventListener(SIGNED_OUT, ended);
    return () => window.removeEventListener(SIGNED_OUT, ended);
  }, []);

  if (result.kind === "error") {
    return (
      <div className="flex h-dvh">
        <EmptyState icon={TriangleAlert} title="Can’t start tiny-pdf">
          <p className="text-muted-foreground">{result.message}</p>
          <Button variant="secondary" className="mt-2" onClick={() => window.location.reload()}>
            Try again
          </Button>
        </EmptyState>
      </div>
    );
  }

  if (result.kind === "auth" && !user) {
    return <Login config={result.config} demo={result.demo} onDone={async () => setUser(await currentUser(result.config))} />;
  }

  const signOut = async () => {
    if (result.kind === "auth") await endSession(result.config);
    clearTabs();
    setUser(null);
  };
  return <SessionContext value={{ user, outdated: result.outdated, canSave: result.canSave, signOut }}>{children}</SessionContext>;
}
