"use client";

import { TriangleAlert } from "lucide-react";
import { use, useEffect, useState, useSyncExternalStore, type ReactNode } from "react";
import { EmptyState } from "@/components/ui/empty-state";
import { Button } from "@/components/ui/button";
import { api, BACKEND_VERSION, errorText, NO_ACCESS, SIGNED_OUT, type Access } from "@/lib/api";
import { currentUser, signOut as endSession, type AuthConfig, type User } from "@/lib/auth";
import { clearTabs } from "@/lib/tabs";
import { BootScreen } from "./boot-screen";
import { Login } from "./login";
import { SessionContext } from "./session";

type Boot =
  | { kind: "error"; message: string }
  | { kind: "open"; outdated: boolean } // the backend needs no sign-in
  | { kind: "auth"; config: AuthConfig; demo: boolean; user: User | null; access: Access; outdated: boolean };

// One request to the backend and Auth Manager per page load. It never
// rejects: a failure is a Boot of its own kind, so the gate can show it.
let booting: Promise<Boot> | null = null;
const boot = () => (booting ??= fetchBoot());

async function fetchBoot(): Promise<Boot> {
  try {
    const health = await api.health();
    const outdated = health.version < BACKEND_VERSION;
    if (!health.auth) return { kind: "open", outdated };
    const user = await currentUser(health.auth);
    return { kind: "auth", config: health.auth, demo: health.demo, user, access: await accessOf(user), outdated };
  } catch (e) {
    return { kind: "error", message: errorText(e) };
  }
}

// When the backend can't say, the user gets no extras; it refuses them anyway.
const accessOf = (user: User | null) => (user ? api.me().catch(() => NO_ACCESS) : Promise.resolve(NO_ACCESS));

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
  const [access, setAccess] = useState<Access>(result.kind === "auth" ? result.access : NO_ACCESS);

  // A request the backend refused because the session ended: back to sign-in.
  useEffect(() => {
    const ended = () => {
      setUser(null);
      setAccess(NO_ACCESS);
    };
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
    const signedIn = async () => {
      const next = await currentUser(result.config);
      setAccess(await accessOf(next));
      setUser(next);
    };
    return <Login config={result.config} demo={result.demo} onDone={signedIn} />;
  }

  const signOut = async () => {
    if (result.kind === "auth") await endSession(result.config);
    clearTabs();
    setUser(null);
    setAccess(NO_ACCESS);
  };
  return <SessionContext value={{ user, outdated: result.outdated, admin: access.admin, canSave: access.save, signOut }}>{children}</SessionContext>;
}
