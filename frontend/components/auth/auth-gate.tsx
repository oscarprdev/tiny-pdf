"use client";

import { TriangleAlert } from "lucide-react";
import { use, useEffect, useState, useSyncExternalStore, type ReactNode } from "react";
import { EmptyState } from "@/components/ui/empty-state";
import { Button } from "@/components/ui/button";
import { api, BACKEND_VERSION, errorText, NO_ACCESS, pageToken, serverStore, type Access } from "@/lib/api";
import { currentUser, signOut as endSession, token, type AuthConfig, type User } from "@/lib/auth";
import { guestStore } from "@/lib/guest";
import { keepNotice, leave, reloadHere, type Notice } from "@/lib/leave";
import { clearTabs, discardTabs } from "@/lib/tabs";
import type { ToolSupport } from "@/lib/tools";
import { BootScreen } from "./boot-screen";
import { Login } from "./login";
import { SessionContext, type Session } from "./session";

/** What the backend says of itself. */
interface Server {
  outdated: boolean;
  tools: Record<string, ToolSupport>;
}

type Boot =
  | { kind: "error"; message: string }
  | ({ kind: "open" } & Server) // the backend needs no sign-in
  | ({ kind: "auth"; config: AuthConfig; user: User | null; access: Access } & Server);

// One request to the backend and Auth Manager per page load. It never
// rejects: a failure is a Boot of its own kind, so the gate can show it.
let booting: Promise<Boot> | null = null;
const boot = () => (booting ??= fetchBoot());

async function fetchBoot(): Promise<Boot> {
  try {
    const health = await api.health();
    const server = { outdated: health.version < BACKEND_VERSION, tools: health.tools };
    if (!health.auth) return { kind: "open", ...server };
    const hadSession = token() !== "";
    const user = await currentUser(health.auth);
    // Tabs name files, so they don't outlive who opened them: a session that
    // ended while the page was closed leaves none.
    if (hadSession && !user) {
      clearTabs();
      keepNotice("session-ended");
    }
    return { kind: "auth", config: health.auth, user, access: await accessOf(user), ...server };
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

/** Shows the app to everyone, as a guest without a session, and the sign-in form to a guest who asks for it. */
export function AuthGate({ children }: { children: ReactNode }) {
  // The token lives in the browser, so nothing here can be prerendered.
  return useHydrated() ? <Gate>{children}</Gate> : <BootScreen />;
}

function Gate({ children }: { children: ReactNode }) {
  const result = use(boot());
  const [signingIn, setSigningIn] = useState<{ comeBack: boolean } | null>(null);

  // Who is using the app is settled when the page loads. Another tab signing in
  // or out, or a page brought back by the back button, starts over.
  useEffect(() => {
    if (result.kind !== "auth") return;
    const check = () => {
      if (token() !== (result.user ? pageToken : "")) leave();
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
  const guest = result.kind === "auth" && !user;
  const access = result.kind === "auth" ? result.access : NO_ACCESS;

  if (result.kind === "auth" && !user && signingIn) {
    // A guest's open files aren't the account's, so signing in starts at the
    // overview, unless it was asked for to open the file in the address.
    const signedIn = async () => (signingIn.comeBack ? reloadHere() : leave());
    // Reloading also drops a sign-in still on its way, and keeps the address.
    return <Login config={result.config} onDone={signedIn} onGuest={() => window.location.reload()} />;
  }

  const signOut = async (notice?: Notice) => {
    // Before anything else: a request still on its way may leave the page first.
    if (notice) keepNotice(notice);
    // First, and for good: the app stays usable while Auth Manager answers, and
    // the page may be closed before it does.
    discardTabs();
    if (result.kind === "auth") await endSession(result.config);
    leave();
  };
  const session: Session = {
    auth: result.kind === "auth" ? result.config : null,
    user,
    guest,
    store: guest ? guestStore : serverStore,
    outdated: result.outdated,
    tools: result.tools,
    admin: access.admin,
    canSave: access.save,
    signIn: (options) => setSigningIn({ comeBack: options?.comeBack ?? false }),
    signOut,
  };
  return <SessionContext value={session}>{children}</SessionContext>;
}
