"use client";

import { X } from "lucide-react";
import { useActionState, useState, useTransition } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { errorText } from "@/lib/api";
import { demoSignIn, forgotPasswordUrl, MIN_PASSWORD_LENGTH, signIn, signUp, type AuthConfig } from "@/lib/auth";

interface Props {
  config: AuthConfig;
  demo: boolean; // the backend offers a shared demo account
  onDone: () => Promise<void>; // the user is signed in
  onGuest: () => void; // use the app without signing in
}

export function Login({ config, demo, onDone, onGuest }: Props) {
  const [creating, setCreating] = useState(false);

  return (
    <main className="grid min-h-dvh place-items-center p-4">
      <div className="flex w-full max-w-sm flex-col gap-6 rounded-panel bg-muted p-8">
        <p className="text-lg font-semibold">tiny-pdf</p>
        {/* A new form for each mode, so an error of one never shows in the other. */}
        <AccountForm key={creating ? "create" : "sign-in"} config={config} creating={creating} onDone={onDone} onSwitch={() => setCreating(!creating)} />
        <div className="flex flex-col gap-1">
          <Button variant="ghost" onClick={onGuest}>
            Continue as guest
          </Button>
          <p className="text-center text-xs text-muted-foreground">Guest files stay in this browser.</p>
        </div>
      </div>
      {demo && <DemoToast onDone={onDone} />}
    </main>
  );
}

interface FormState {
  error?: string;
  sent?: boolean; // the account exists, the user must verify their email
  name?: string;
  email?: string;
}

function AccountForm({ config, creating, onDone, onSwitch }: Pick<Props, "config" | "onDone"> & { creating: boolean; onSwitch: () => void }) {
  const [state, action, pending] = useActionState(async (_: FormState, form: FormData): Promise<FormState> => {
    // The fields are cleared when an action ends, so they are handed back for the form to show again.
    const name = String(form.get("name") ?? "").trim();
    const email = String(form.get("email") ?? "").trim();
    const password = String(form.get("password") ?? "");
    if (!email || !password) return { error: "Enter your email and password.", name, email };
    if (creating && password.length < MIN_PASSWORD_LENGTH) {
      return { error: `Use at least ${MIN_PASSWORD_LENGTH} characters for the password.`, name, email };
    }
    try {
      if (!creating) {
        await signIn(config, email, password);
        await onDone();
        return {};
      }
      if (await signUp(config, name || email.split("@")[0], email, password)) {
        await onDone();
        return {};
      }
      return { sent: true };
    } catch (e) {
      return { error: errorText(e), name, email };
    }
  }, {});

  if (state.sent) {
    return (
      <div className="flex flex-col gap-4">
        <div className="flex flex-col gap-1">
          <h1 className="text-xl font-semibold">Check your email</h1>
          <p className="text-muted-foreground">We sent you a link to verify your address. Open it, then sign in.</p>
        </div>
        <Button variant="secondary" onClick={onSwitch}>
          Back to sign in
        </Button>
      </div>
    );
  }

  return (
    <form action={action} className="flex flex-col gap-6">
      <div className="flex flex-col gap-1">
        <h1 className="text-xl font-semibold">{creating ? "Create an account" : "Sign in"}</h1>
        <p className="text-muted-foreground">{creating ? "Create an account to start managing PDFs." : "Sign in to open your PDFs."}</p>
      </div>
      <div className="flex flex-col gap-4">
        {creating && <Field label="Name" name="name" autoComplete="name" defaultValue={state.name} />}
        <Field label="Email" name="email" type="email" autoComplete="email" defaultValue={state.email} spellCheck={false} required />
        <Field label="Password" name="password" type="password" autoComplete={creating ? "new-password" : "current-password"} required />
      </div>
      {state.error && (
        <p role="alert" className="text-destructive">
          {state.error}
        </p>
      )}
      <div className="flex flex-col gap-3">
        <Button type="submit" disabled={pending}>
          {pending && <Spinner />}
          {creating ? "Create account" : "Sign in"}
        </Button>
        <div className="flex items-center justify-between gap-2">
          {creating ? (
            <span />
          ) : (
            <a
              href={forgotPasswordUrl(config)}
              target="_blank"
              rel="noreferrer"
              className="rounded-pill px-2 py-1 text-muted-foreground outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50"
            >
              Forgot password?
            </a>
          )}
          <Button variant="ghost" size="sm" onClick={onSwitch}>
            {creating ? "I have an account" : "Create account"}
          </Button>
        </div>
      </div>
    </form>
  );
}

function Field({ label, name, ...props }: { label: string; name: string } & React.ComponentProps<typeof Input>) {
  return (
    <label className="flex flex-col gap-2">
      <span className="font-medium">{label}</span>
      <Input name={name} {...props} />
    </label>
  );
}

function DemoToast({ onDone }: Pick<Props, "onDone">) {
  const [open, setOpen] = useState(true);
  const [error, setError] = useState("");
  const [pending, start] = useTransition();

  if (!open) return null;
  return (
    <div role="status" className="fixed end-4 bottom-4 flex w-80 max-w-[calc(100%-2rem)] flex-col gap-3 rounded-tile bg-popover p-4 shadow-2xl">
      <div className="flex items-start justify-between gap-2">
        <div>
          <p className="font-medium">A demo account is ready</p>
          <p className="text-muted-foreground">Try the app without creating an account.</p>
        </div>
        <Button variant="ghost" size="icon-sm" aria-label="Dismiss" onClick={() => setOpen(false)}>
          <X />
        </Button>
      </div>
      {error && <p className="text-destructive">{error}</p>}
      <Button
        variant="secondary"
        disabled={pending}
        onClick={() =>
          start(async () => {
            setError("");
            try {
              await demoSignIn();
              await onDone();
            } catch (e) {
              setError(errorText(e));
            }
          })
        }
      >
        {pending && <Spinner />}
        Try demo
      </Button>
    </div>
  );
}
