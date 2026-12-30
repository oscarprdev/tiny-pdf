import { useState, useTransition } from "react";
import { useSession } from "@/components/auth/session";
import { errorText } from "@/lib/api";

/** Downloads a file, saying why when it can't. before runs first; false calls the download off. */
export function useDownload(id: string, before?: () => Promise<boolean>) {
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

  return { download, pending, error };
}
