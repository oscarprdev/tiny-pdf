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

const MESSAGES: Record<string, string> = {
  INVALID_EMAIL_OR_PASSWORD: "That email or password isn't right.",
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
  return "Something went wrong. Try again.";
}

async function call(cfg: AuthConfig, method: string, path: string, body?: unknown, bearer = "") {
  const headers: Record<string, string> = { "x-app-id": cfg.appId, "Content-Type": "application/json" };
  if (bearer) headers.Authorization = `Bearer ${bearer}`;
  try {
    return await fetch(`${cfg.url}/api/auth${path}`, { method, headers, body: body ? JSON.stringify(body) : undefined });
  } catch {
    throw new Error("Can't reach Auth Manager. Check your connection and try again.");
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

export async function signIn(cfg: AuthConfig, email: string, password: string): Promise<void> {
  const res = await call(cfg, "POST", "/sign-in/email", { email, password });
  if (!res.ok) throw await failure(res);
  const t = res.headers.get("set-auth-token");
  if (!t) throw new Error("Auth Manager didn't send a session. Try again.");
  keep(t);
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
  keep(t);
  return true;
}

export async function signOut(cfg: AuthConfig): Promise<void> {
  const t = token();
  forget();
  if (t) await call(cfg, "POST", "/sign-out", {}, t).catch(() => undefined);
}

/** Where the user resets a forgotten password. */
export const forgotPasswordUrl = (cfg: AuthConfig) => `${cfg.url}/forgot-password`;
