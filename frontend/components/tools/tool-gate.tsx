"use client";

import { useSession } from "@/components/auth/session";
import { Button } from "@/components/ui/button";
import type { ToolAccess } from "@/lib/tools";

interface Props {
  label: string; // starts a sentence
  inSentence?: string; // the same in the middle of one, when it isn't a name
  access: Exclude<ToolAccess, "ok">;
}

/** What the right panel shows instead of a tool this session can't use. */
export function ToolGate({ label, inSentence = label, access }: Props) {
  const { signIn } = useSession();

  if (access === "unavailable") return <p className="text-muted-foreground">{label} isn’t available on this server.</p>;

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-col gap-1">
        <p>Sign in to use {inSentence}.</p>
        <p className="text-xs text-muted-foreground">It runs on the server.</p>
      </div>
      <Button onClick={() => signIn()}>Sign in</Button>
    </div>
  );
}
