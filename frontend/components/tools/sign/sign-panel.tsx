"use client";

import { useState, type ReactNode } from "react";
import { useSession } from "@/components/auth/session";
import { ToolGate } from "@/components/tools/tool-gate";
import { useToolAccess } from "@/components/tools/use-tool-access";
import { errorText, isProtected } from "@/lib/api";
import { CertificateMode } from "./certificate-mode";
import { CheckMode } from "./check-mode";
import { DrawMode, type PagesAnswer } from "./draw-mode";
import { NO_DRAWING } from "./ink";
import type { Put } from "./placement";

const MODES = [
  { id: "draw", label: "Draw" },
  { id: "certificate", label: "Certificate" },
  { id: "check", label: "Check" },
] as const;

type Mode = (typeof MODES)[number]["id"];

/**
 * Three ways around signatures: draw one on a page, sign with a certificate, or
 * check those a PDF has. The drawing is kept here, so it outlives a change of
 * mode; a certificate and its password are not, and go with their mode.
 */
export function SignPanel({ pdfId }: { pdfId: string }) {
  const { store } = useSession();
  const accessTo = useToolAccess();
  const [mode, setMode] = useState<Mode>("draw");
  const [drawing, setDrawing] = useState(NO_DRAWING);
  const [page, setPage] = useState(1);
  const [placement, setPlacement] = useState<Put | null>(null);
  // Asked for here, so a change of mode doesn't ask again. A failure is an answer too.
  const load = (): Promise<PagesAnswer> =>
    store.pages(pdfId).then(
      (pages) => ({ pages }),
      (e: unknown) => ({ error: isProtected(e) ? "This PDF is protected, so it can’t be signed here." : errorText(e), retry: !isProtected(e) }),
    );
  const [pages, setPages] = useState(load);

  const gated = (tool: string, label: string, body: () => ReactNode) => {
    const access = accessTo(tool);
    return access === "ok" ? body() : <ToolGate label={label} inSentence={label.toLowerCase()} access={access} />;
  };

  return (
    <div className="flex min-h-0 flex-col gap-6">
      <fieldset className="grid shrink-0 grid-cols-3 gap-1 rounded-pill border bg-background p-1">
        <legend className="sr-only">Way to sign</legend>
        {MODES.map(({ id, label }) => (
          <label
            key={id}
            className="flex h-8 cursor-pointer items-center justify-center rounded-pill font-medium text-muted-foreground transition-colors hover:text-foreground has-checked:bg-brand has-checked:text-brand-foreground has-focus-visible:ring-3 has-focus-visible:ring-ring"
          >
            <input type="radio" name="sign-mode" value={id} checked={mode === id} onChange={() => setMode(id)} className="sr-only" />
            {label}
          </label>
        ))}
      </fieldset>

      {/* The padding keeps focus rings from being cut off where it scrolls. */}
      <div className="-m-1 flex min-h-0 flex-col overflow-y-auto p-1">
        {mode === "draw" && (
          <DrawMode
            pdfId={pdfId}
            pages={pages}
            onRetry={() => setPages(load())}
            drawing={drawing}
            onDraw={setDrawing}
            page={page}
            onPage={setPage}
            placement={placement}
            onPlace={setPlacement}
          />
        )}
        {mode === "certificate" && gated("sign", "Certificate signing", () => <CertificateMode pdfId={pdfId} />)}
        {mode === "check" && gated("sign-check", "Signature checking", () => <CheckMode pdfId={pdfId} />)}
      </div>
    </div>
  );
}
