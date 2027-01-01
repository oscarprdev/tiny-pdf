"use client";

import { LogIn } from "lucide-react";
import { useRef, useState } from "react";
import { AccountDialog } from "@/components/account/account-dialog";
import { useSession } from "@/components/auth/session";
import { RailTip } from "@/components/ui/rail-tip";
import { cn } from "@/lib/utils";

const initials = (name: string, email: string) => {
  const words = name.split(/\s+/).filter(Boolean);
  return words.length > 1 ? `${words[0][0]}${words[1][0]}` : (words[0] ?? email).slice(0, 2);
};

/** At the bottom of the sidebar: the account of who is signed in, or the way to sign in. */
export function AccountButton({ className }: { className: string }) {
  const { auth, user, signIn } = useSession();
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  if (!auth) return null;

  // The page is inert until the dialog is gone, so the focus goes back after that.
  const close = () => {
    setOpen(false);
    requestAnimationFrame(() => trigger.current?.focus());
  };

  return (
    <div className="mt-auto px-2">
      <RailTip label={user ? "Account" : "Sign in"}>
        {user ? (
          <button ref={trigger} type="button" aria-haspopup="dialog" onClick={() => setOpen(true)} className={cn(className, "h-12")}>
            <span aria-hidden="true" className="grid size-7 shrink-0 place-items-center rounded-full border-2 border-brand text-xs font-semibold uppercase">
              {initials(user.name, user.email)}
            </span>
            <span className="min-w-0 truncate max-lg:sr-only">{user.name || user.email}</span>
            <span className="sr-only">. Account settings</span>
          </button>
        ) : (
          <button type="button" onClick={() => signIn()} className={cn(className, "border border-input")}>
            <LogIn aria-hidden="true" />
            <span className="max-lg:sr-only">Sign in</span>
          </button>
        )}
      </RailTip>
      {open && user && <AccountDialog config={auth} user={user} onClose={close} />}
    </div>
  );
}
