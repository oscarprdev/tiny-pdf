"use client";

import { createContext, use } from "react";
import type { FileStore } from "@/lib/api";
import type { User } from "@/lib/auth";
import type { ToolSupport } from "@/lib/tools";

export interface Session {
  user: User | null; // null for a guest, and when the backend needs no sign-in
  guest: boolean; // using the app without signing in: files stay in this browser
  store: FileStore; // where the files of this session are
  outdated: boolean; // the running backend is older than this UI
  tools: Record<string, ToolSupport>; // the tools of the backend, by id
  admin: boolean; // may save copies of files to the bucket
  canSave: boolean; // the bucket is set up on the server
  signIn: (options?: { comeBack?: boolean }) => void; // takes a guest to the sign-in screen; comeBack returns to this address
  signOut: () => Promise<void>;
}

export const SessionContext = createContext<Session | null>(null);

export function useSession(): Session {
  const session = use(SessionContext);
  if (!session) throw new Error("useSession must be used inside AuthGate");
  return session;
}
