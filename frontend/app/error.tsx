"use client";

import { useRefreshFiles } from "@/components/files-provider";
import { Button } from "@/components/ui/button";
import { ErrorState } from "@/components/ui/error-state";
import { errorText } from "@/lib/api";

export default function Error({ error, reset }: { error: unknown; reset: () => void }) {
  const refresh = useRefreshFiles();
  // The boundary sits inside the providers, so a new request replaces the rejected one before the page renders again.
  const retry = () => {
    refresh();
    reset();
  };
  return (
    <ErrorState title="Couldn’t load your files" message={errorText(error)}>
      <Button variant="secondary" onClick={retry}>
        Try again
      </Button>
    </ErrorState>
  );
}
