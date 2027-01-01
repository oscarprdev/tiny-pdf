import { useTransition } from "react";
import { useSession } from "@/components/auth/session";
import { useErrorToast } from "@/components/use-error-toast";
import { displayName } from "@/lib/format";
import { dismiss } from "@/lib/toast";

/** Downloads a file, saying why in a toast when it can't. before runs first; false calls the download off. */
export function useDownload(id: string, before?: () => Promise<boolean>) {
  const { store } = useSession();
  const report = useErrorToast();
  const [pending, startTransition] = useTransition();

  const download = () =>
    startTransition(async () => {
      const key = `download:${id}`;
      dismiss(key);
      try {
        if (before && !(await before())) return;
        await store.download(id);
      } catch (e) {
        report(key, `Couldn’t download “${displayName(id)}”`, e);
      }
    });

  return { download, pending };
}
