"use client";

import dynamic from "next/dynamic";
import type { ReactNode } from "react";

// Loaded only when it renders: the root not-found page is sent along with every
// route, and the landing page must not carry the app with it.
const Providers = dynamic(() => import("@/app/providers").then((m) => m.Providers));

/** Puts a page that lives outside the (app) route group inside the app shell. */
export function InShell({ children }: { children: ReactNode }) {
  return <Providers>{children}</Providers>;
}
