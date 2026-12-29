"use client";

import { createContext, use } from "react";
import type { User } from "@/lib/auth";

export interface Session {
  user: User | null; // null when the backend needs no sign-in
  outdated: boolean; // the running backend is older than this UI
  admin: boolean; // may save copies of files to the bucket
  canSave: boolean; // the bucket is set up on the server
  signOut: () => Promise<void>;
}

export const SessionContext = createContext<Session | null>(null);

export function useSession(): Session {
  const session = use(SessionContext);
  if (!session) throw new Error("useSession must be used inside AuthGate");
  return session;
}
