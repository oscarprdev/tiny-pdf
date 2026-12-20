import { component$, useSignal, type QRL } from "@builder.io/qwik";
import { demoSignIn, forgotPasswordUrl, MIN_PASSWORD_LENGTH, signIn, signUp, type AuthConfig } from "../auth";
import { errorText } from "../api";

interface Props {
  config: AuthConfig;
  demo: boolean; // the backend offers a shared demo account
  onDone$: QRL<() => void>; // the user is signed in
}

export const Login = component$<Props>(({ config, demo, onDone$ }) => {
  const creating = useSignal(false);
  const busy = useSignal(false);
  const error = useSignal("");
  const sent = useSignal(false); // the account exists, the user must verify their email
  const demoOpen = useSignal(true); // the demo toast is showing
  const demoBusy = useSignal(false);
  const demoError = useSignal("");

  return (
    <main class="login">
      <form
        class="login-card"
        preventdefault:submit
        onSubmit$={async (_, form) => {
          const data = new FormData(form);
          const email = String(data.get("email") ?? "").trim();
          const password = String(data.get("password") ?? "");
          if (!email || !password) {
            error.value = "Enter your email and password.";
            return;
          }
          if (creating.value && password.length < MIN_PASSWORD_LENGTH) {
            error.value = `Use at least ${MIN_PASSWORD_LENGTH} characters for the password.`;
            return;
          }
          busy.value = true;
          error.value = "";
          try {
            if (creating.value) {
              const name = String(data.get("name") ?? "").trim() || email.split("@")[0];
              if (await signUp(config, name, email, password)) await onDone$();
              else sent.value = true;
            } else {
              await signIn(config, email, password);
              await onDone$();
            }
          } catch (e) {
            error.value = errorText(e);
          } finally {
            busy.value = false;
          }
        }}
      >
        <h1 class="login-brand">tiny-pdf</h1>
        {sent.value ? (
          <>
            <h2>Check your email</h2>
            <p class="muted">We sent you a link to verify your address. Open it, then sign in.</p>
            <button
              type="button"
              class="button"
              onClick$={() => {
                sent.value = false;
                creating.value = false;
              }}
            >
              Back to sign in
            </button>
          </>
        ) : (
          <>
            <h2>{creating.value ? "Create an account" : "Sign in"}</h2>
            {creating.value && (
              <label class="field">
                <span class="label">Name</span>
                <input name="name" type="text" autoComplete="name" />
              </label>
            )}
            <label class="field">
              <span class="label">Email</span>
              <input name="email" type="email" autoComplete="email" required />
            </label>
            <label class="field">
              <span class="label">Password</span>
              <input
                name="password"
                type="password"
                autoComplete={creating.value ? "new-password" : "current-password"}
                required
              />
            </label>
            {error.value && (
              <p class="login-error" role="alert">
                {error.value}
              </p>
            )}
            <button class="button primary" type="submit" disabled={busy.value}>
              {busy.value ? "Please wait…" : creating.value ? "Create account" : "Sign in"}
            </button>
            <p class="small muted login-links">
              {!creating.value && (
                <a href={forgotPasswordUrl(config)} target="_blank" rel="noreferrer">
                  Forgot password?
                </a>
              )}
              <button
                type="button"
                class="link"
                onClick$={() => {
                  creating.value = !creating.value;
                  error.value = "";
                }}
              >
                {creating.value ? "I already have an account" : "Create an account"}
              </button>
            </p>
          </>
        )}
      </form>
      {demo && demoOpen.value && (
        <div class="demo-toast" role="status">
          <div class="demo-head">
            <div>
              <p class="demo-title">A demo account is ready</p>
              <p class="muted">Try the app without creating an account.</p>
            </div>
            <button class="ibtn" aria-label="Dismiss" onClick$={() => (demoOpen.value = false)}>
              ×
            </button>
          </div>
          {demoError.value && <p class="login-error">{demoError.value}</p>}
          <button
            class="button primary"
            disabled={demoBusy.value}
            onClick$={async () => {
              demoBusy.value = true;
              demoError.value = "";
              try {
                await demoSignIn();
                await onDone$();
              } catch (e) {
                demoError.value = errorText(e);
              } finally {
                demoBusy.value = false;
              }
            }}
          >
            {demoBusy.value ? "Please wait…" : "Try demo"}
          </button>
        </div>
      )}
    </main>
  );
});
