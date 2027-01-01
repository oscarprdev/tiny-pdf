"use client";

import { FileText } from "lucide-react";
import { useActionState, useState } from "react";
import { IconChip } from "@/components/ui/icon-chip";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { errorText } from "@/lib/api";
import { forgotPasswordUrl, MIN_PASSWORD_LENGTH, signIn, signUp, type AuthConfig } from "@/lib/auth";

interface Props {
  config: AuthConfig;
  onDone: () => Promise<void>; // the user is signed in
  onGuest: () => void; // use the app without signing in
}

export function Login({ config, onDone, onGuest }: Props) {
  const [creating, setCreating] = useState(false);

  return (
    <main className="canvas grid min-h-dvh place-items-center p-4">
      <div className="flex w-full max-w-sm flex-col gap-6 rounded-panel border bg-muted p-8">
        <p className="flex items-center gap-2 font-semibold">
          <IconChip icon={FileText} className="size-8" />
          tiny-pdf
        </p>
        {/* A new form for each mode, so an error of one never shows in the other. */}
        <AccountForm key={creating ? "create" : "sign-in"} config={config} creating={creating} onDone={onDone} onSwitch={() => setCreating(!creating)} />
        <div className="flex flex-col gap-1">
          <Button variant="ghost" onClick={onGuest}>
            Continue as guest
          </Button>
          <p className="text-center text-xs text-muted-foreground">Guest files stay in this browser.</p>
        </div>
      </div>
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
          <h1 className="text-2xl font-medium">Check your email</h1>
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
        <h1 className="text-2xl font-medium">{creating ? "Create an account" : "Sign in"}</h1>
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
              className="rounded-pill px-2 py-1 text-muted-foreground outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring"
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
