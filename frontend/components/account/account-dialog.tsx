"use client";

import { Check } from "lucide-react";
import { useId, useState, useTransition, type FormEvent, type TransitionStartFunction } from "react";
import { useSession } from "@/components/auth/session";
import { useRefreshFiles } from "@/components/files-provider";
import { Button } from "@/components/ui/button";
import { Dialog, DialogActions } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { choiceRow, staticRow } from "@/components/ui/row";
import { Spinner } from "@/components/ui/spinner";
import { useErrorToast } from "@/components/use-error-toast";
import { api, errorText } from "@/lib/api";
import {
  AuthError,
  authMessage,
  changePassword,
  MAX_PASSWORD_LENGTH,
  MIN_PASSWORD_LENGTH,
  requestPasswordReset,
  revokeOtherSessions,
  type AuthConfig,
  type User,
} from "@/lib/auth";
import { dismiss, toast } from "@/lib/toast";

type View = "account" | "password" | "remove";

const TITLES: Record<View, string> = {
  account: "Your account",
  password: "Change password",
  remove: "Remove your tiny-pdf data?",
};

interface ViewProps {
  config: AuthConfig;
  user: User;
  pending: boolean; // one request at a time, and the dialog stays open while it runs
  startTransition: TransitionStartFunction;
  onBack: () => void;
}

/** Who is signed in, and what they can do about their password and their data. */
export function AccountDialog({ config, user, onClose }: { config: AuthConfig; user: User; onClose: () => void }) {
  const [view, setView] = useState<View>("account");
  const [from, setFrom] = useState<View>("account"); // the view just left, to give the focus back to its button
  const [pending, startTransition] = useTransition();

  const back = () => {
    setFrom(view);
    setView("account");
  };
  const props = { config, user, pending, startTransition, onBack: back };

  return (
    <Dialog title={TITLES[view]} onClose={onClose} busy={pending}>
      {view === "account" && <AccountView {...props} from={from} onView={setView} onClose={onClose} />}
      {view === "password" && <PasswordView {...props} />}
      {view === "remove" && <RemoveView {...props} />}
    </Dialog>
  );
}

function AccountView({
  config,
  user,
  pending,
  startTransition,
  from,
  onView,
  onClose,
}: ViewProps & { from: View; onView: (view: View) => void; onClose: () => void }) {
  const report = useErrorToast();

  // Always to the address of the account, never one that is typed.
  const sendLink = () => {
    dismiss("reset-link");
    startTransition(async () => {
      try {
        await requestPasswordReset(config, user.email);
        toast({
          key: "reset-link",
          kind: "info",
          title: "Check your email",
          message: "The link to set a new password lasts an hour. Using it signs you out everywhere.",
        });
      } catch (e) {
        report("reset-link", "Couldn’t send the reset link", e);
      }
    });
  };

  return (
    <>
      <div className={staticRow}>
        <span className="flex min-w-0 flex-col">
          {user.name && <span className="font-medium wrap-break-word">{user.name}</span>}
          <span className="text-muted-foreground wrap-break-word">{user.email}</span>
        </span>
      </div>
      <div className="flex flex-col gap-2">
        <Button variant="secondary" autoFocus={from === "password"} disabled={pending} onClick={() => onView("password")}>
          Change password
        </Button>
        <Button variant="secondary" disabled={pending} onClick={sendLink}>
          {pending && <Spinner />}
          Email me a reset link
        </Button>
        <Button variant="destructive" autoFocus={from === "remove"} disabled={pending} onClick={() => onView("remove")}>
          Remove my data
        </Button>
      </div>
      <DialogActions>
        <Button variant="ghost" disabled={pending} onClick={onClose}>
          Close
        </Button>
      </DialogActions>
    </>
  );
}

interface Problem {
  message: string;
  field: "current" | "next";
}

/** The refusals that are about what was typed, and stay beside the fields. */
const INLINE: Record<string, Problem["field"]> = {
  INVALID_PASSWORD: "current",
  CREDENTIAL_ACCOUNT_NOT_FOUND: "current",
  PASSWORD_TOO_SHORT: "next",
  PASSWORD_TOO_LONG: "next",
};

function PasswordView({ config, user, pending, startTransition, onBack }: ViewProps) {
  const report = useErrorToast();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [everywhere, setEverywhere] = useState(true);
  const [problem, setProblem] = useState<Problem | null>(null);
  const currentId = useId();
  const nextId = useId();
  const hintId = useId();
  const problemId = useId();

  const check = (): Problem | null => {
    if (!current) return { field: "current", message: "Enter your current password." };
    if (next.length < MIN_PASSWORD_LENGTH) return { field: "next", message: authMessage(400, "PASSWORD_TOO_SHORT") };
    if (next.length > MAX_PASSWORD_LENGTH) return { field: "next", message: authMessage(400, "PASSWORD_TOO_LONG") };
    return null;
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    const wrong = check();
    setProblem(wrong);
    if (wrong) return;
    dismiss("password");
    startTransition(async () => {
      try {
        await changePassword(config, current, next);
      } catch (e) {
        const field = e instanceof AuthError && e.code ? INLINE[e.code] : undefined;
        if (field) setProblem({ field, message: errorText(e) });
        else report("password", "Couldn’t change your password", e);
        return;
      }
      try {
        if (everywhere) await revokeOtherSessions(config);
        toast({ key: "password", kind: "info", title: "Password changed", message: everywhere ? "Other sessions were signed out." : undefined });
      } catch (e) {
        toast({ key: "password", kind: "error", title: "Password changed, but other sessions are still signed in", message: errorText(e) });
      }
      // A transition, so the button that takes the focus back is enabled by then.
      startTransition(onBack);
    });
  };

  const about = (field: Problem["field"]) => (problem?.field === field ? true : undefined);

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      {/* Tells a password manager whose password this is. */}
      <input type="text" name="username" autoComplete="username" value={user.email} readOnly hidden />
      <div className="flex flex-col gap-2">
        <label htmlFor={currentId} className="text-xs text-muted-foreground">
          Current password
        </label>
        <Input
          id={currentId}
          type="password"
          autoComplete="current-password"
          autoFocus
          value={current}
          onChange={(e) => setCurrent(e.target.value)}
          disabled={pending}
          aria-invalid={about("current")}
          aria-describedby={about("current") && problemId}
        />
      </div>
      <div className="flex flex-col gap-2">
        <label htmlFor={nextId} className="text-xs text-muted-foreground">
          New password
        </label>
        <Input
          id={nextId}
          type="password"
          autoComplete="new-password"
          value={next}
          onChange={(e) => setNext(e.target.value)}
          disabled={pending}
          aria-invalid={about("next")}
          aria-describedby={about("next") ? `${hintId} ${problemId}` : hintId}
        />
        <p id={hintId} className="text-xs text-muted-foreground">
          At least {MIN_PASSWORD_LENGTH} characters.
        </p>
      </div>
      <label className={choiceRow}>
        <input type="checkbox" checked={everywhere} onChange={(e) => setEverywhere(e.target.checked)} disabled={pending} className="sr-only" />
        <span className="min-w-0">Sign out everywhere else, in every app that uses this account</span>
        <Check aria-hidden="true" className="ms-auto size-4 shrink-0 opacity-0 group-has-checked:opacity-100" />
      </label>
      {problem && (
        <p id={problemId} role="alert" className="text-destructive">
          {problem.message}
        </p>
      )}
      <DialogActions>
        <Button variant="ghost" onClick={onBack} disabled={pending}>
          Cancel
        </Button>
        <Button type="submit" disabled={pending}>
          {pending && <Spinner />}
          Change password
        </Button>
      </DialogActions>
    </form>
  );
}

function RemoveView({ user, pending, startTransition, onBack }: ViewProps) {
  const { signOut, canSave } = useSession();
  const refresh = useRefreshFiles();
  const report = useErrorToast();
  const [typed, setTyped] = useState("");
  const id = useId();
  const confirmed = typed.trim().toLowerCase() === user.email.toLowerCase();

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!confirmed || pending) return;
    dismiss("remove-data");
    startTransition(async () => {
      try {
        await api.removeMyData();
        await signOut("data-removed");
      } catch (e) {
        refresh(); // some files may be gone
        report("remove-data", "Couldn’t remove your data", e);
      }
    });
  };

  return (
    <form onSubmit={submit} className="flex flex-col gap-4">
      <p className="text-muted-foreground">
        Every file you keep here is deleted for good, with its history. Your sign-in account stays, because other apps use it too.
        {canSave && " Copies saved to the bucket stay too."}
      </p>
      <div className="flex flex-col gap-2">
        <label htmlFor={id} className="text-xs text-muted-foreground wrap-break-word">
          Type {user.email} to confirm
        </label>
        <Input
          id={id}
          type="email"
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          autoFocus
          value={typed}
          onChange={(e) => setTyped(e.target.value)}
          disabled={pending}
        />
      </div>
      <DialogActions>
        <Button variant="ghost" onClick={onBack} disabled={pending}>
          Cancel
        </Button>
        <Button type="submit" variant="destructive" disabled={pending || !confirmed}>
          {pending && <Spinner />}
          Delete everything
        </Button>
      </DialogActions>
    </form>
  );
}
