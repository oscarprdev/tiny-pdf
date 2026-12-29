"use client";

import { Download } from "lucide-react";
import { useState, useTransition } from "react";
import { useSession } from "@/components/auth/session";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { errorText } from "@/lib/api";
import { cn } from "@/lib/utils";

interface Props {
  id: string; // the file to download
  before?: () => Promise<boolean>; // runs first; false calls the download off
  variant?: "primary" | "secondary";
  size?: "default" | "sm";
  className?: string; // for the box that holds the button and its error
}

/** Downloads a file, saying why when it can't. */
export function DownloadButton({ id, before, variant, size, className }: Props) {
  const { store } = useSession();
  const [pending, startTransition] = useTransition();
  const [error, setError] = useState("");

  const download = () =>
    startTransition(async () => {
      setError("");
      try {
        if (before && !(await before())) return;
        await store.download(id);
      } catch (e) {
        setError(errorText(e));
      }
    });

  return (
    <div className={cn("flex max-w-64 shrink-0 flex-col items-end gap-1", className)}>
      <Button variant={variant} size={size} onClick={download} disabled={pending}>
        {pending ? <Spinner /> : <Download aria-hidden="true" />}
        Download
      </Button>
      {error && (
        <p role="alert" className="text-xs text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}
