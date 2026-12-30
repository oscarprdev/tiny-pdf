"use client";

import { Check, Eye, EyeOff, FileText } from "lucide-react";
import Link from "next/link";
import { startTransition, useActionState, useId, useState, type FormEvent } from "react";
import { useSession } from "@/components/auth/session";
import { useRefreshFiles } from "@/components/files-provider";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { errorText, type StoredFile } from "@/lib/api";
import { pdfHref } from "@/lib/files";
import { displayName, formatSize } from "@/lib/format";

type Result = { status: "idle" } | { status: "done"; file: StoredFile } | { status: "error"; message: string };

const UNCLEAR_PASSWORD = "Some PDF readers read a character of this password differently. Use other letters, numbers or symbols.";

// PDF readers prepare what is typed in different ways: some apply NFKC (as
// SASLprep does) and drop invisible characters, some do nothing. A password
// that this would change could open the file in one reader and not in another.
const isUnclear = (password: string) =>
  password.normalize("NFC") !== password.normalize("NFKC") || /\p{Default_Ignorable_Code_Point}/u.test(password);

/**
 * Choose a password to open, what to block, or both. The result is a new,
 * protected PDF, so this one is never changed. The passwords stay in this
 * component's state and go nowhere but the request.
 */
export function ProtectPanel({ pdfId }: { pdfId: string }) {
  const refresh = useRefreshFiles();
  const { store } = useSession();
  const [openPassword, setOpenPassword] = useState("");
  const [ownerPassword, setOwnerPassword] = useState("");
  const [blockPrinting, setBlockPrinting] = useState(false);
  const [blockChanges, setBlockChanges] = useState(false);
  const [shown, setShown] = useState(false);
  const blocked = blockPrinting || blockChanges;

  const [result, protect, pending] = useActionState(async (): Promise<Result> => {
    const owner = blocked ? ownerPassword : ""; // one typed before unticking is not sent
    if (isUnclear(openPassword) || isUnclear(owner)) return { status: "error", message: UNCLEAR_PASSWORD };
    try {
      const { files } = await store.runTool(pdfId, "protect", {
        openPassword: openPassword.normalize("NFC"),
        ownerPassword: owner.normalize("NFC"),
        blockPrinting,
        blockChanges,
      });
      // Kept after an error, so they can be corrected.
      setOpenPassword("");
      setOwnerPassword("");
      refresh();
      return { status: "done", file: files[0] };
    } catch (e) {
      return { status: "error", message: errorText(e) };
    }
  }, { status: "idle" });

  // Not <form action>: React resets the form after an action, and the boxes
  // would no longer show what the state says.
  const submit = (event: FormEvent) => {
    event.preventDefault();
    startTransition(protect);
  };

  const password = { shown, onToggle: () => setShown((now) => !now), disabled: pending };

  return (
    // The padding keeps focus rings from being cut off where it scrolls.
    <form onSubmit={submit} className="-m-1 flex min-h-0 flex-col gap-6 overflow-y-auto p-1">
      <p className="text-muted-foreground">
        Makes a protected copy of “{displayName(pdfId)}”. The original stays as it is, without protection.
      </p>

      <PasswordField
        {...password}
        label="Password to open"
        hint="Leave it empty to let anyone open the new PDF."
        value={openPassword}
        onChange={setOpenPassword}
      />

      <fieldset disabled={pending} className="flex flex-col gap-2">
        <legend className="pb-2 text-xs text-muted-foreground">Restrict</legend>
        <Restriction label="Block printing" checked={blockPrinting} onChange={setBlockPrinting} />
        <Restriction label="Block changes" hint="Editing, comments and filling in forms." checked={blockChanges} onChange={setBlockChanges} />
      </fieldset>

      {blocked && (
        <div className="flex flex-col gap-2">
          <PasswordField
            {...password}
            label="Owner password"
            hint="Lifts the restrictions. It has to be different from the password to open."
            value={ownerPassword}
            onChange={setOwnerPassword}
          />
          <p className="text-xs text-muted-foreground">
            PDF readers are asked to respect these restrictions, but a program can ignore them. Only the password to open keeps the content
            private.
          </p>
        </div>
      )}

      <div className="flex flex-col gap-2">
        <p className="text-xs text-muted-foreground">Passwords aren’t kept. If you forget one, it can’t be recovered.</p>
        <Button type="submit" disabled={pending || (!openPassword && !blocked)}>
          {pending && <Spinner />}
          {pending ? "Protecting…" : "Protect"}
        </Button>
      </div>

      <div role="status" aria-live="polite">
        {result.status === "done" && !pending && <Done file={result.file} />}
      </div>
      {result.status === "error" && !pending && (
        <p role="alert" className="text-destructive">
          {result.message}
        </p>
      )}
    </form>
  );
}

interface PasswordFieldProps {
  label: string;
  hint: string;
  value: string;
  onChange: (value: string) => void;
  shown: boolean; // one for every field
  onToggle: () => void;
  disabled: boolean;
}

function PasswordField({ label, hint, value, onChange, shown, onToggle, disabled }: PasswordFieldProps) {
  const id = useId();
  const hintId = useId();
  return (
    <div className="flex flex-col gap-2">
      <label htmlFor={id} className="text-xs text-muted-foreground">
        {label}
      </label>
      <div className="relative">
        <Input
          id={id}
          type={shown ? "text" : "password"}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          autoComplete="new-password"
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          disabled={disabled}
          aria-describedby={hintId}
          className="pe-10"
        />
        <Button
          variant="ghost"
          size="icon-sm"
          className="absolute end-0.5 top-0.5"
          aria-label={shown ? "Hide passwords" : "Show passwords"}
          onClick={onToggle}
        >
          {shown ? <EyeOff aria-hidden="true" /> : <Eye aria-hidden="true" />}
        </Button>
      </div>
      <p id={hintId} className="text-xs text-muted-foreground">
        {hint}
      </p>
    </div>
  );
}

function Restriction({ label, hint, checked, onChange }: { label: string; hint?: string; checked: boolean; onChange: (checked: boolean) => void }) {
  return (
    <label className="group flex cursor-pointer items-center gap-3 rounded-tile bg-secondary p-3 transition-colors hover:bg-accent has-checked:bg-accent has-focus-visible:ring-3 has-focus-visible:ring-ring/50">
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} className="sr-only" />
      <span className="flex min-w-0 flex-col">
        <span className="font-medium">{label}</span>
        {hint && <span className="text-xs text-muted-foreground">{hint}</span>}
      </span>
      <Check aria-hidden="true" className="ms-auto size-4 shrink-0 opacity-0 group-has-checked:opacity-100" />
    </label>
  );
}

function Done({ file }: { file: StoredFile }) {
  return (
    <div className="flex flex-col gap-2">
      <p className="text-xs text-muted-foreground">Protected PDF created</p>
      <Link
        href={pdfHref(file.id)}
        className="flex min-w-0 items-center gap-3 rounded-tile bg-secondary p-3 outline-none transition-colors hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
      >
        <FileText aria-hidden="true" className="size-5 shrink-0" />
        <span className="flex min-w-0 flex-col">
          <span className="truncate font-medium" title={file.name}>
            {file.name}
          </span>
          <span className="text-xs text-muted-foreground tabular-nums">{formatSize(file.size)}</span>
        </span>
      </Link>
    </div>
  );
}
