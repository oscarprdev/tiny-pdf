"use client";

import { FileError } from "@/components/file-error";

export default function Error({ error, reset }: { error: unknown; reset: () => void }) {
  return <FileError noun="document" error={error} reset={reset} />;
}
