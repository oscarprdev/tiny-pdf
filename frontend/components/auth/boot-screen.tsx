import { Spinner } from "@/components/ui/spinner";

/** Shown while the page finds out whether the user is signed in. */
export function BootScreen() {
  return (
    <div role="status" className="grid h-dvh place-items-center text-muted-foreground">
      <span className="flex items-center gap-2">
        <Spinner /> Loading
      </span>
    </div>
  );
}
