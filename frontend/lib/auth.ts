// Sign-in through Auth Manager (the Better Auth server shared by all the apps).
// The page talks to it directly and keeps the bearer token it hands back in
// localStorage; api.ts sends that token to the backend with every request.

export interface AuthConfig {
  url: string;
  appId: string;
}

export interface User {
  email: string;
  name: string;
}

const KEY = "tinypdf.token";

export const MIN_PASSWORD_LENGTH = 8;

export const token = () => (typeof localStorage === "undefined" ? "" : (localStorage.getItem(KEY) ?? ""));
const keep = (t: string) => localStorage.setItem(KEY, t);
export const forget = () => localStorage.removeItem(KEY);

const GUEST = "tinypdf.guest";

/** Whether this browser chose to use the app without signing in. */
export const guestChoice = () => typeof localStorage !== "undefined" && localStorage.getItem(GUEST) === "1";
export const setGuestChoice = (on: boolean) => (on ? localStorage.setItem(GUEST, "1") : localStorage.removeItem(GUEST));

const MESSAGES: Record<string, string> = {
  INVALID_EMAIL_OR_PASSWORD: "That email or password isn’t right.",
  EMAIL_NOT_VERIFIED: "Verify your email first. We sent you a link.",
  USER_ALREADY_EXISTS: "There is already an account with that email. Try signing in.",
  PASSWORD_TOO_SHORT: `Use at least ${MIN_PASSWORD_LENGTH} characters for the password.`,
  BANNED_USER: "This account has been suspended.",
};

/** What to tell the user about a failed request to Auth Manager. */
export function authMessage(status: number, code?: string): string {
  if (code && MESSAGES[code]) return MESSAGES[code];
  if (status === 429) return "Too many attempts. Wait a minute and try again.";
  if (status >= 500) return "Auth Manager is not answering. Try again in a moment.";
  return "Something didn’t work. Try again.";
}

async function call(cfg: AuthConfig, method: string, path: string, body?: unknown, bearer = "") {
  const headers: Record<string, string> = { "x-app-id": cfg.appId, "Content-Type": "application/json" };
  if (bearer) headers.Authorization = `Bearer ${bearer}`;
  try {
    return await fetch(`${cfg.url}/api/auth${path}`, {
      method,
      headers,
      body: body ? JSON.stringify(body) : undefined,
      signal: AbortSignal.timeout(15_000),
    });
  } catch (e) {
    if (e instanceof DOMException && e.name === "TimeoutError") {
      throw new Error("Auth Manager took too long to answer. Try again.");
    }
    throw new Error("Can’t reach Auth Manager. Check your connection and try again.");
  }
}

async function failure(res: Response): Promise<Error> {
  const body = await res.json().catch(() => ({}));
  return new Error(authMessage(res.status, body?.code));
}

/** Who is signed in, or null. A token Auth Manager no longer knows is dropped. */
export async function currentUser(cfg: AuthConfig): Promise<User | null> {
  const t = token();
  if (!t) return null;
  const res = await call(cfg, "GET", "/get-session", undefined, t);
  if (res.status === 401 || res.status === 403) {
    forget();
    return null;
  }
  if (!res.ok) throw await failure(res);
  const body = await res.json().catch(() => null);
  if (!body?.user) {
    forget();
    return null;
  }
  return { email: body.user.email, name: body.user.name };
}

// confirm checks that Auth Manager accepts the token it just handed out, so
// a sign-in that cannot be used fails on the form, with a reason, instead of
// quietly landing back on it.
async function confirm(cfg: AuthConfig, t: string): Promise<void> {
  const res = await call(cfg, "GET", "/get-session", undefined, t);
  const body = res.ok ? await res.json().catch(() => null) : null;
  if (body?.user) {
    keep(t);
    return;
  }
  throw new Error(
    res.ok
      ? "Your email and password are right, but Auth Manager didn’t recognise the session it created. Try again."
      : `Your email and password are right, but Auth Manager turned the session down (${res.status}). Try again.`,
  );
}

export async function signIn(cfg: AuthConfig, email: string, password: string): Promise<void> {
  const res = await call(cfg, "POST", "/sign-in/email", { email, password });
  if (!res.ok) throw await failure(res);
  const t = res.headers.get("set-auth-token");
  if (!t) throw new Error("Auth Manager didn’t send a session. Try again.");
  await confirm(cfg, t);
}

/** Creates the account. Returns true when the user is signed in already, false when they must verify their email first. */
export async function signUp(cfg: AuthConfig, name: string, email: string, password: string): Promise<boolean> {
  const res = await call(cfg, "POST", "/sign-up/email", {
    name,
    email,
    password,
    callbackURL: window.location.origin,
  });
  if (!res.ok) throw await failure(res);
  const t = res.headers.get("set-auth-token");
  if (!t) return false;
  await confirm(cfg, t);
  return true;
}

/** Signs in as the shared demo user. The backend holds its password and hands back a token. */
export async function demoSignIn(): Promise<void> {
  let res: Response;
  try {
    res = await fetch("/api/demo-login", { method: "POST" });
  } catch {
    throw new Error("Can’t reach the server. Check your connection and try again.");
  }
  const body = await res.json().catch(() => ({}));
  if (!res.ok || !body.token) {
    const why = body.error ?? "Couldn’t open the demo. Try again in a moment.";
    throw new Error(body.detail ? `${why} ${body.detail}` : why);
  }
  keep(body.token);
}

export async function signOut(cfg: AuthConfig): Promise<void> {
  const t = token();
  forget();
  if (t) await call(cfg, "POST", "/sign-out", {}, t).catch(() => undefined);
}

/** Where the user resets a forgotten password. */
export const forgotPasswordUrl = (cfg: AuthConfig) => `${cfg.url}/forgot-password`;
