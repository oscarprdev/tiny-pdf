"use client";

import { TriangleAlert } from "lucide-react";
import { use, useEffect, useSyncExternalStore, type ReactNode } from "react";
import { EmptyState } from "@/components/ui/empty-state";
import { Button } from "@/components/ui/button";
import { api, BACKEND_VERSION, errorText, NO_ACCESS, pageToken, serverStore, type Access } from "@/lib/api";
import { currentUser, guestChoice, setGuestChoice, signOut as endSession, token, type AuthConfig, type User } from "@/lib/auth";
import { guestStore } from "@/lib/guest";
import { leave } from "@/lib/leave";
import { clearTabs } from "@/lib/tabs";
import { BootScreen } from "./boot-screen";
import { Login } from "./login";
import { SessionContext } from "./session";

type Boot =
  | { kind: "error"; message: string }
  | { kind: "open"; outdated: boolean } // the backend needs no sign-in
  | { kind: "auth"; config: AuthConfig; demo: boolean; user: User | null; guest: boolean; access: Access; outdated: boolean };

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
    // Tabs name files, so they don't outlive who opened them: a session that
    // ended while the page was closed, or a guest who signed in, leaves none.
    if (user ? guestChoice() : !guestChoice()) clearTabs();
    if (user) setGuestChoice(false); // a session that still works wins
    return { kind: "auth", config: health.auth, demo: health.demo, user, guest: !user && guestChoice(), access: await accessOf(user), outdated };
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

/** Shows the app to a signed-in user or a guest, the sign-in form to everyone else. */
export function AuthGate({ children }: { children: ReactNode }) {
  // The token lives in the browser, so nothing here can be prerendered.
  return useHydrated() ? <Gate>{children}</Gate> : <BootScreen />;
}

function Gate({ children }: { children: ReactNode }) {
  const result = use(boot());

  // Who is using the app is settled when the page loads. Another tab signing in
  // or out, or a page brought back by the back button, starts over.
  useEffect(() => {
    if (result.kind !== "auth") return;
    const check = () => {
      if (token() !== (result.user ? pageToken : "") || guestChoice() !== result.guest) leave();
    };
    check();
    window.addEventListener("storage", check);
    window.addEventListener("pageshow", check);
    return () => {
      window.removeEventListener("storage", check);
      window.removeEventListener("pageshow", check);
    };
  }, [result]);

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

  const user = result.kind === "auth" ? result.user : null;
  const guest = result.kind === "auth" && result.guest;
  const access = result.kind === "auth" ? result.access : NO_ACCESS;
  // Entering or leaving guest mode starts over: another set of files.
  const switchGuest = (on: boolean) => {
    setGuestChoice(on);
    leave();
  };

  if (result.kind === "auth" && !user && !guest) {
    // The address stays, so someone who opened a file's link lands on it.
    const signedIn = async () => window.location.reload();
    return <Login config={result.config} demo={result.demo} onDone={signedIn} onGuest={() => switchGuest(true)} />;
  }

  const signOut = async () => {
    if (result.kind === "auth") await endSession(result.config);
    leave();
  };
  const session = {
    user,
    guest,
    store: guest ? guestStore : serverStore,
    outdated: result.outdated,
    admin: access.admin,
    canSave: access.save,
    signIn: () => switchGuest(false),
    signOut,
  };
  return <SessionContext value={session}>{children}</SessionContext>;
}
