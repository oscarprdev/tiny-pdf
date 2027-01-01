"use client";

import { Check } from "lucide-react";
import { useId, useRef, useState, useTransition, type FormEvent, type TransitionStartFunction } from "react";
import { useSession } from "@/components/auth/session";
import { useRefreshFiles } from "@/components/files-provider";
import { Button } from "@/components/ui/button";
import { Dialog, DialogActions } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { choiceRow, staticRow } from "@/components/ui/row";
import { Spinner } from "@/components/ui/spinner";
import { useErrorToast } from "@/components/use-error-toast";
import { api, ApiError, errorText, UNREACHABLE } from "@/lib/api";
import {
  accountDeleted,
  AuthError,
  authMessage,
  changePassword,
  MAX_PASSWORD_LENGTH,
  MIN_PASSWORD_LENGTH,
  requestPasswordReset,
  revokeOtherSessions,
  startAccountDeletion,
  type AuthConfig,
  type User,
} from "@/lib/auth";
import { dismiss, toast } from "@/lib/toast";

type View = "account" | "password" | "delete";

const TITLES: Record<View, string> = {
  account: "Your account",
  password: "Change password",
  delete: "Delete your account?",
};

interface ViewProps {
  config: AuthConfig;
  user: User;
  pending: boolean; // one request at a time, and the dialog stays open while it runs
  startTransition: TransitionStartFunction;
  onBack: () => void;
}

/** Who is signed in, and what they can do about their password and their account. */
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
      {view === "delete" && <DeleteView {...props} />}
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
        <Button variant="destructive" autoFocus={from === "delete"} disabled={pending} onClick={() => onView("delete")}>
          Delete my account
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

/** The refusals of a deletion that stay beside the password. */
const DELETION_INLINE = new Set(["INVALID_PASSWORD", "CREDENTIAL_ACCOUNT_NOT_FOUND", "ACCOUNT_PROTECTED"]);

function DeleteView({ config, user, pending, startTransition, onBack }: ViewProps) {
  const { signOut, canSave } = useSession();
  const refresh = useRefreshFiles();
  const report = useErrorToast();
  const [password, setPassword] = useState("");
  const [problem, setProblem] = useState("");
  const unsettled = useRef(""); // the deletion token of a try that got no clear answer
  const id = useId();
  const problemId = useId();

  /** Deletes the account. It returns only when that is confirmed, and throws otherwise. */
  const remove = async () => {
    if (unsettled.current && (await accountDeleted(config, unsettled.current))) return;
    const proof = await startAccountDeletion(config, password);
    try {
      await api.deleteAccount(proof);
    } catch (e) {
      if (!(e instanceof ApiError) || e.status >= 500) {
        // Our backend deletes the account last, so gone means all of it is.
        if (await accountDeleted(config, proof)) return;
        unsettled.current = proof;
      }
      throw e;
    }
  };

  const failed = (e: unknown) => {
    if (e instanceof AuthError) {
      if (e.code && DELETION_INLINE.has(e.code)) setProblem(e.message);
      else report("delete-account", "Couldn’t delete your account", e);
      return;
    }
    refresh(); // some or all of the files may be gone
    if (e instanceof ApiError && e.status === 404) {
      report("delete-account", "Couldn’t delete your account", new Error("This server can’t delete accounts yet. Nothing was deleted."));
    } else if (e instanceof ApiError && e.body.error) {
      report("delete-account", e.body.unconfirmed ? "Couldn’t confirm the deletion" : "Couldn’t delete your account", e);
    } else if (e instanceof ApiError || (e instanceof Error && e.message === UNREACHABLE)) {
      // Nothing from our backend: it may still be working.
      const unknown = new Error("We couldn’t confirm that your account was deleted. Wait a moment and try again.");
      report("delete-account", "Couldn’t confirm the deletion", unknown);
    } else {
      report("delete-account", "Couldn’t delete your account", e);
    }
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    setProblem(password ? "" : "Enter your current password.");
    if (!password || pending) return;
    dismiss("delete-account");
    startTransition(async () => {
      try {
        await remove();
      } catch (e) {
        failed(e);
        return;
      }
      await signOut("account-deleted");
    });
  };

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <p className="font-medium">Your account is deleted for every app that uses it, not only tiny-pdf. This can’t be undone.</p>
      <p className="text-muted-foreground">
        Every file you keep here is deleted too, with its history. What you keep in the other apps isn’t deleted, but you lose access to it.
        {canSave && " Copies saved to the bucket stay."}
      </p>
      {/* Tells a password manager whose password this is. */}
      <input type="text" name="username" autoComplete="username" value={user.email} readOnly hidden />
      <div className="flex flex-col gap-2">
        <label htmlFor={id} className="text-xs text-muted-foreground">
          Current password
        </label>
        <Input
          id={id}
          type="password"
          autoComplete="current-password"
          autoFocus
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          disabled={pending}
          aria-invalid={problem ? true : undefined}
          aria-describedby={problem ? problemId : undefined}
        />
      </div>
      {problem && (
        <p id={problemId} role="alert" className="text-destructive">
          {problem}
        </p>
      )}
      <DialogActions>
        <Button variant="ghost" onClick={onBack} disabled={pending}>
          Cancel
        </Button>
        <Button type="submit" variant="destructive" disabled={pending}>
          {pending && <Spinner />}
          Delete account
        </Button>
      </DialogActions>
    </form>
  );
}
