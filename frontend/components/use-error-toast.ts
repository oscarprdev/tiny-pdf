import { useSession } from "@/components/auth/session";
import { ApiError, errorText, pageToken } from "@/lib/api";
import { AuthError } from "@/lib/auth";
import { toast } from "@/lib/toast";

/** Says in a toast that an action failed and why. Dismiss the same key when the action starts again. */
export function useErrorToast() {
  const { guest, signIn } = useSession();
  return (key: string, title: string, error: unknown) => {
    // The session ended and the page is already being left, which says so itself.
    if (pageToken && (error instanceof ApiError || error instanceof AuthError) && error.status === 401) return;
    const action = guest && error instanceof ApiError && error.status === 403 ? { label: "Sign in", run: () => signIn() } : undefined;
    toast({ key, kind: "error", title, message: errorText(error), action });
  };
}
