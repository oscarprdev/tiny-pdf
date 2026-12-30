"use client";

import { useSession } from "@/components/auth/session";
import { Button } from "@/components/ui/button";
import type { ToolAccess } from "@/lib/tools";

/** What the right panel shows instead of a tool this session can't use. */
export function ToolGate({ label, access }: { label: string; access: Exclude<ToolAccess, "ok"> }) {
  const { signIn } = useSession();

  if (access === "unavailable") return <p className="text-muted-foreground">{label} isn’t available on this server.</p>;

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-col gap-1">
        <p>Sign in to use {label}.</p>
        <p className="text-xs text-muted-foreground">It runs on the server.</p>
      </div>
      <Button onClick={signIn}>Sign in</Button>
    </div>
  );
}
