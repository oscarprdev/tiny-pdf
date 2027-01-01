import { Compass } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";
import { buttonClass } from "@/components/ui/button";
import { InShell } from "@/components/in-shell";
import { ErrorState } from "@/components/ui/error-state";
import { APP_HOME } from "@/lib/files";

export const metadata: Metadata = { title: "Page not found" };

/** An address that leads nowhere. It shows inside the shell, so the sidebar and tabs stay at hand. */
export default function NotFound() {
  return (
    <InShell>
      <ErrorState icon={Compass} title="Page not found" message="There’s nothing at this address. Your files are on the overview.">
        <Link href={APP_HOME} className={buttonClass({ variant: "secondary" })}>
          Go to the overview
        </Link>
      </ErrorState>
    </InShell>
  );
}
