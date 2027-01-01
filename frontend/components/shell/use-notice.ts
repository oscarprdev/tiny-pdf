import { useEffect } from "react";
import { useSession } from "@/components/auth/session";
import { takeNotice } from "@/lib/leave";
import { toast } from "@/lib/toast";

/** Says, once the app is back, why it was loaded again. */
export function useNotice() {
  const { guest, signIn } = useSession();
  useEffect(() => {
    const notice = takeNotice(); // gone once read, so running again says nothing twice
    if (notice === "session-ended") {
      toast({
        key: notice,
        kind: "error", // it stays until read
        title: "Your session has ended",
        message: "Sign in again to reach your files.",
        action: guest ? { label: "Sign in", run: () => signIn() } : undefined,
      });
    }
    if (notice === "data-removed") toast({ key: notice, kind: "info", title: "Your tiny-pdf data was removed" });
  }, [guest, signIn]);
}
