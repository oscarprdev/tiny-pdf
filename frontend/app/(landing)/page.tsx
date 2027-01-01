import Link from "next/link";
import { buttonClass } from "@/components/ui/button";
import { APP_HOME } from "@/lib/files";

export default function Page() {
  return (
    <main className="grid min-h-dvh place-items-center p-4">
      <Link href={APP_HOME} className={buttonClass()}>
        Open tiny-pdf
      </Link>
    </main>
  );
}
