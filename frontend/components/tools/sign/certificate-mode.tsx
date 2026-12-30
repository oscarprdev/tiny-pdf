"use client";

import { Eye, EyeOff, FileKey } from "lucide-react";
import { startTransition, useActionState, useId, useState, type FormEvent } from "react";
import { useSession } from "@/components/auth/session";
import { useRefreshFiles } from "@/components/files-provider";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { errorText, type StoredFile } from "@/lib/api";
import { displayName, formatSize } from "@/lib/format";
import { NewCopy } from "./new-copy";

/** What the backend takes (maxCertificate), checked here before anything is sent. */
const MAX_CERTIFICATE = 256 << 10;

type Result = { status: "idle" } | { status: "done"; file: StoredFile; signer: string } | { status: "error"; message: string };

const base64 = (file: File) =>
  new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result).split(",")[1] ?? "");
    reader.onerror = () => reject(new Error("The certificate file couldn’t be read. Choose it again."));
    reader.readAsDataURL(file);
  });

/**
 * Sign a copy with a certificate. The file and its password stay in this
 * component's state, go nowhere but the request, and are dropped once it works.
 */
export function CertificateMode({ pdfId }: { pdfId: string }) {
  const refresh = useRefreshFiles();
  const { store } = useSession();
  const [certificate, setCertificate] = useState<File | null>(null);
  const [tooBig, setTooBig] = useState(false);
  const [password, setPassword] = useState("");
  const [shown, setShown] = useState(false);
  const passwordId = useId();
  const hintId = useId();

  const [result, sign, pending] = useActionState(async (): Promise<Result> => {
    if (!certificate) return { status: "idle" };
    try {
      const { files, info } = await store.runTool<{ signer: string }>(pdfId, "sign", { certificate: await base64(certificate), password });
      // Kept after an error, so they can be corrected.
      setCertificate(null);
      setPassword("");
      setShown(false);
      refresh();
      return { status: "done", file: files[0], signer: info?.signer ?? "" };
    } catch (e) {
      return { status: "error", message: errorText(e) };
    }
  }, { status: "idle" });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    startTransition(sign);
  };

  return (
    <form onSubmit={submit} className="flex flex-col gap-6">
      <div className="flex flex-col gap-2">
        <p className="text-muted-foreground">Makes a signed copy of “{displayName(pdfId)}”. The original stays as it is.</p>
        <p className="text-xs text-muted-foreground">The signature is digital: nothing shows on the page.</p>
      </div>

      <div className="flex flex-col gap-2">
        <label className="flex cursor-pointer items-center gap-3 rounded-tile bg-secondary p-3 transition-colors hover:bg-accent has-disabled:pointer-events-none has-disabled:opacity-50 has-focus-visible:ring-3 has-focus-visible:ring-ring/50">
          <FileKey aria-hidden="true" className="size-5 shrink-0" />
          <span className="flex min-w-0 flex-col">
            <span className="truncate font-medium" title={certificate?.name}>
              {certificate?.name ?? "Choose your certificate"}
            </span>
            <span className="text-xs text-muted-foreground tabular-nums">
              {certificate ? formatSize(certificate.size) : ".p12 or .pfx, up to 256 KB"}
            </span>
          </span>
          <input
            type="file"
            accept=".p12,.pfx,application/x-pkcs12"
            disabled={pending}
            className="sr-only"
            onChange={(e) => {
              const picked = e.target.files?.[0];
              e.target.value = ""; // the input holds nothing, and the same file can be chosen again
              if (!picked) return;
              setTooBig(picked.size > MAX_CERTIFICATE);
              setCertificate(picked.size > MAX_CERTIFICATE ? null : picked);
            }}
          />
        </label>
        {tooBig && (
          <p role="alert" className="text-destructive">
            A certificate file can take up to 256 KB.
          </p>
        )}
      </div>

      <div className="flex flex-col gap-2">
        <label htmlFor={passwordId} className="text-xs text-muted-foreground">
          Certificate password
        </label>
        <div className="relative">
          <Input
            id={passwordId}
            type={shown ? "text" : "password"}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete="off"
            autoCapitalize="off"
            autoCorrect="off"
            spellCheck={false}
            disabled={pending}
            aria-describedby={hintId}
            className="pe-10"
          />
          <Button
            variant="ghost"
            size="icon-sm"
            className="absolute end-0.5 top-0.5"
            aria-label={shown ? "Hide password" : "Show password"}
            onClick={() => setShown(!shown)}
          >
            {shown ? <EyeOff aria-hidden="true" /> : <Eye aria-hidden="true" />}
          </Button>
        </div>
        <p id={hintId} className="text-xs text-muted-foreground">
          Your certificate and its password are used once and never kept.
        </p>
      </div>

      <Button type="submit" disabled={pending || !certificate}>
        {pending && <Spinner />}
        {pending ? "Signing…" : "Sign"}
      </Button>

      <div role="status" aria-live="polite">
        {result.status === "done" && !pending && (
          <NewCopy title={result.signer ? `Signed as ${result.signer}` : "Signed PDF created"} file={result.file} />
        )}
      </div>
      {result.status === "error" && !pending && (
        <p role="alert" className="text-destructive">
          {result.message}
        </p>
      )}
    </form>
  );
}
