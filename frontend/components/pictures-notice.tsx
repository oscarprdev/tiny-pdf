import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import type { PicturesFailure } from "@/lib/use-pictures";

/** Says that pictures are missing, and offers to ask again when that can help. */
export function PicturesNotice({ failure, onRetry }: { failure: PicturesFailure; onRetry: () => void }) {
  if (failure === "none") return null;
  const retry = failure === "failed";

  return (
    // Sticky, so it is seen wherever the reader has scrolled to.
    <div role="alert" className="sticky top-0 z-10 flex items-center justify-center gap-2 bg-background py-2 text-xs">
      <p className={cn(retry ? "text-destructive" : "text-muted-foreground")}>
        {retry ? "Some pictures didn’t load." : "Some pictures can’t be shown."}
      </p>
      {retry && (
        <Button variant="ghost" size="sm" onClick={onRetry}>
          Try again
        </Button>
      )}
    </div>
  );
}
