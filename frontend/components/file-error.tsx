"use client";

import { FileX } from "lucide-react";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { ErrorState } from "@/components/ui/error-state";
import { errorText, isNotFound } from "@/lib/api";
import { APP_HOME, fileHref } from "@/lib/files";
import { displayName } from "@/lib/format";
import { closeTab } from "@/lib/tabs";
import { useActiveDoc, useActivePdf } from "@/lib/use-active-file";

interface Props {
  noun: "PDF" | "document";
  error: unknown;
  reset: () => void;
}

/**
 * The error boundary of a file's view. A file that is gone says so and offers
 * to close its tab; any other failure gives its reason and a way to try again.
 */
export function FileError({ noun, error, reset }: Props) {
  const activePdf = useActivePdf();
  const activeDoc = useActiveDoc();
  const id = activePdf ?? activeDoc;
  const router = useRouter();

  // Next.js only clears the boundary when the path changes, and every file
  // lives on the same path (?id=), so opening another file clears it here.
  const [failed] = useState(id);
  useEffect(() => {
    if (id !== failed) reset();
  }, [id, failed, reset]);

  const name = id ? displayName(id) : `this ${noun}`;

  if (isNotFound(error)) {
    const close = () => {
      const next = id ? closeTab(id) : null;
      router.push(next ? fileHref(next) : APP_HOME);
    };
    return (
      <ErrorState icon={FileX} title={`This ${noun} isn’t here anymore`} message={`“${name}” may have been deleted.`}>
        <Button variant="secondary" onClick={close}>
          Close tab
        </Button>
      </ErrorState>
    );
  }

  return (
    <ErrorState title={`Couldn’t open “${name}”`} message={errorText(error)}>
      <Button variant="secondary" onClick={reset}>
        Try again
      </Button>
    </ErrorState>
  );
}
