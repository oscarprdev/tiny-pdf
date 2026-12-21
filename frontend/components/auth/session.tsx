"use client";

import { createContext, use } from "react";
import type { User } from "@/lib/auth";

export interface Session {
  user: User | null; // null when the backend needs no sign-in
  outdated: boolean; // the running backend is older than this UI
  canSave: boolean; // Save can put a copy of a file in the bucket
  signOut: () => Promise<void>;
}

export const SessionContext = createContext<Session | null>(null);

export function useSession(): Session {
  const session = use(SessionContext);
  if (!session) throw new Error("useSession must be used inside AuthGate");
  return session;
}
