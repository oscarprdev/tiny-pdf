"use client";

import { FileText, LogIn, LogOut } from "lucide-react";
import { useSession } from "@/components/auth/session";
import { Button } from "@/components/ui/button";
import { IconChip } from "@/components/ui/icon-chip";
import { RailTip } from "@/components/ui/rail-tip";

/** Across the top: the app and how it is being used, and the session on the right. */
export function TopBar() {
  const { user, guest, signIn, signOut } = useSession();
  const status = user ? "Signed in" : guest ? "Guest" : "No sign-in";

  return (
    <header className="col-span-full flex h-14 min-w-0 items-center gap-3 border-b bg-muted px-3">
      <IconChip icon={FileText} className="size-8" />
      <span className="font-semibold">tiny-pdf</span>
      <span className="truncate text-muted-foreground">· {status}</span>
      <div className="ms-auto flex min-w-0 items-center gap-2">
        {guest && (
          <RailTip label="" hint="Guest files stay in this browser" id="guest-hint" side="bottom-end">
            <Button variant="secondary" size="sm" onClick={() => signIn()} aria-describedby="guest-hint">
              <LogIn aria-hidden="true" />
              Sign in
            </Button>
          </RailTip>
        )}
        {user && (
          <div className="flex min-w-0 items-center gap-2 rounded-pill border p-1">
            <span aria-hidden="true" className="grid size-7 shrink-0 place-items-center rounded-full border-2 border-brand text-xs font-semibold uppercase">
              {user.email.slice(0, 2)}
            </span>
            <span className="max-w-56 truncate max-sm:sr-only" title={user.email}>
              {user.email}
            </span>
            <Button variant="ghost" size="icon-sm" aria-label="Sign out" onClick={() => signOut()}>
              <LogOut />
            </Button>
          </div>
        )}
      </div>
    </header>
  );
}
