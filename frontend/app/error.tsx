"use client";

import { ErrorState } from "@/components/ui/error-state";
import { useRefreshFiles } from "@/components/files-provider";

export default function Error({ error, reset }: { error: Error; reset: () => void }) {
  const refresh = useRefreshFiles();
  // The boundary sits inside the providers, so a new request replaces the rejected one before the page renders again.
  const retry = () => {
    refresh();
    reset();
  };
  return <ErrorState title="Couldn’t load your PDFs" error={error} reset={retry} />;
}
