"use client";

import { Check, CircleHelp, CircleX, TriangleAlert, type LucideIcon } from "lucide-react";
import { useActionState } from "react";
import { useSession } from "@/components/auth/session";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { useErrorToast } from "@/components/use-error-toast";
import { displayName, formatDate } from "@/lib/format";
import { dismiss } from "@/lib/toast";
import { cn } from "@/lib/utils";

/** What sign-check says of a signature. */
interface Signature {
  signer: string;
  date: string; // RFC 3339, or ""
  integrity: "intact" | "altered" | "invalid" | "unknown";
  changedAfter: boolean | null; // null when it can't be told
  certificate: "expired" | "not-verified";
}

interface Report {
  signatures: Signature[];
  empty: number; // fields still to sign
}

type Result = { status: "idle" } | { status: "done"; report: Report };

const INTEGRITY: Record<Signature["integrity"], { icon: LucideIcon; text: string; bad?: boolean }> = {
  intact: { icon: Check, text: "The signed content hasn’t changed" },
  altered: { icon: TriangleAlert, text: "The signed content was changed", bad: true },
  invalid: { icon: CircleX, text: "The signature is not valid", bad: true },
  unknown: { icon: CircleHelp, text: "Couldn’t be checked" },
};

/** Lists the digital signatures of the PDF. It never says who to trust. */
export function CheckMode({ pdfId }: { pdfId: string }) {
  const { store } = useSession();
  const report = useErrorToast();
  const [result, check, pending] = useActionState(async (): Promise<Result> => {
    const key = `sign-check:${pdfId}`;
    dismiss(key);
    try {
      const { info } = await store.runTool<Report>(pdfId, "sign-check");
      if (!info) throw new Error("The server sent no report. Try again.");
      return { status: "done", report: info };
    } catch (e) {
      report(key, `Couldn’t check “${displayName(pdfId)}”`, e);
      return { status: "idle" };
    }
  }, { status: "idle" });

  return (
    <form action={check} className="flex flex-col gap-6">
      <p className="text-muted-foreground">Checks the digital signatures of “{displayName(pdfId)}”. Nothing is changed.</p>

      <Button type="submit" disabled={pending}>
        {pending && <Spinner />}
        {pending ? "Checking…" : "Check signatures"}
      </Button>

      <div role="status" aria-live="polite">
        {result.status === "done" && !pending && <Signatures report={result.report} />}
      </div>
    </form>
  );
}

function Signatures({ report: { signatures, empty } }: { report: Report }) {
  if (signatures.length === 0) {
    return (
      <div className="flex flex-col gap-1">
        <p>This PDF has no digital signatures.</p>
        {empty > 0 && (
          <p className="text-xs text-muted-foreground tabular-nums">
            {empty === 1 ? "1 signature field is still unsigned." : `${empty} signature fields are still unsigned.`}
          </p>
        )}
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-3">
      <p className="text-xs text-muted-foreground tabular-nums">{signatures.length === 1 ? "1 signature" : `${signatures.length} signatures`}</p>
      <ul className="flex flex-col gap-2">
        {signatures.map((signature, i) => (
          <SignatureItem key={i} signature={signature} />
        ))}
      </ul>
      <p className="text-xs text-muted-foreground">
        Identity not verified. This app doesn’t contact certificate authorities, so it can’t confirm who signed or whether the certificate
        was revoked.
      </p>
    </div>
  );
}

function SignatureItem({ signature: { signer, date, integrity, changedAfter, certificate } }: { signature: Signature }) {
  const { icon: Icon, text, bad } = INTEGRITY[integrity];
  return (
    <li className="flex flex-col gap-2 rounded-tile border bg-card p-3">
      <div className="flex flex-col">
        <span className="font-medium wrap-break-word">{signer || "Unknown signer"}</span>
        <span className="text-xs text-muted-foreground tabular-nums">
          {date ? `${formatDate(date)} · by the signer’s clock` : "Date not stated"}
        </span>
      </div>
      <p className={cn("flex items-start gap-2", bad && "text-destructive")}>
        <Icon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
        {text}
      </p>
      {changedAfter === true ? (
        // As prominent as the line above: an intact signed part isn't an unchanged file.
        <p className="flex items-start gap-2">
          <TriangleAlert aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
          The file was changed after this signature. Adding another signature counts too.
        </p>
      ) : (
        <p className="text-xs text-muted-foreground">
          {changedAfter === false ? "Nothing was added after signing" : "Whether the file was changed after this signature can’t be told."}
        </p>
      )}
      {certificate === "expired" && (
        <p className="flex items-start gap-2 text-xs">
          <TriangleAlert aria-hidden="true" className="size-4 shrink-0" />
          The certificate is out of date
        </p>
      )}
    </li>
  );
}
