// Sign-in through Auth Manager (the Better Auth server shared by all the apps).
// The page talks to it directly and keeps the bearer token it hands back in
// localStorage; api.ts sends that token to the backend with every request.

import { APP_HOME } from "./files";
import { leave } from "./leave";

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
export const MAX_PASSWORD_LENGTH = 128; // what Auth Manager takes

export const token = () => (typeof localStorage === "undefined" ? "" : (localStorage.getItem(KEY) ?? ""));
const keep = (t: string) => localStorage.setItem(KEY, t);
export const forget = () => localStorage.removeItem(KEY);

const MESSAGES: Record<string, string> = {
  INVALID_EMAIL_OR_PASSWORD: "That email or password isn’t right.",
  EMAIL_NOT_VERIFIED: "Verify your email first. We sent you a link.",
  USER_ALREADY_EXISTS: "There is already an account with that email. Try signing in.",
  PASSWORD_TOO_SHORT: `Use at least ${MIN_PASSWORD_LENGTH} characters for the password.`,
  BANNED_USER: "This account has been suspended.",
  INVALID_PASSWORD: "The current password isn’t right.",
  PASSWORD_TOO_LONG: `Use at most ${MAX_PASSWORD_LENGTH} characters for the password.`,
  CREDENTIAL_ACCOUNT_NOT_FOUND: "This account has no password yet. Email yourself a link to set one.",
  ACCOUNT_PROTECTED: "This account is protected and can’t be deleted here.",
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

/** A request Auth Manager turned down, with its status and its code. */
export class AuthError extends Error {
  status: number;
  code?: string;
  constructor(status: number, code?: string) {
    super(authMessage(status, code));
    this.name = "AuthError";
    this.status = status;
    this.code = code;
  }
}

async function failure(res: Response): Promise<AuthError> {
  const body = await res.json().catch(() => ({}));
  return new AuthError(res.status, body?.code);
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
      : "Your email and password are right, but Auth Manager turned the session down. Try again.",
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
    callbackURL: window.location.origin + APP_HOME,
  });
  if (!res.ok) throw await failure(res);
  const t = res.headers.get("set-auth-token");
  if (!t) return false;
  await confirm(cfg, t);
  return true;
}

export async function signOut(cfg: AuthConfig): Promise<void> {
  const t = token();
  forget();
  if (t) await call(cfg, "POST", "/sign-out", {}, t).catch(() => undefined);
}

/** A request about the signed-in account. A session Auth Manager no longer knows ends here too. */
async function asUser(cfg: AuthConfig, path: string, body: unknown): Promise<Response> {
  const t = token();
  const res = await call(cfg, "POST", path, body, t);
  if (res.status === 401) {
    const ended = token() === t;
    if (ended) forget();
    leave(ended ? "session-ended" : undefined);
  }
  if (!res.ok) throw await failure(res);
  return res;
}

// This session stays: revoking the others here would also replace the token the
// page was opened with, so it is asked for on its own.
export const changePassword = (cfg: AuthConfig, currentPassword: string, newPassword: string) =>
  asUser(cfg, "/change-password", { currentPassword, newPassword, revokeOtherSessions: false });

/** Signs the account out everywhere but here, in every app that uses it. */
export const revokeOtherSessions = (cfg: AuthConfig) => asUser(cfg, "/revoke-other-sessions", {});

/**
 * Confirms the password before the account is deleted. It goes only to Auth
 * Manager, which answers the short-lived token our backend deletes with.
 */
export async function startAccountDeletion(cfg: AuthConfig, password: string): Promise<string> {
  let res: Response;
  try {
    res = await asUser(cfg, "/account-deletion/start", { password });
  } catch (e) {
    // An Auth Manager from before accounts could be deleted.
    if (e instanceof AuthError && e.status === 404) throw new Error("Accounts can’t be deleted yet. Nothing was deleted.");
    throw e;
  }
  const body = await res.json().catch(() => null);
  if (typeof body?.token !== "string") throw new Error("Auth Manager didn’t confirm your password. Nothing was deleted.");
  return body.token;
}

/** True only when Auth Manager says the account of a deletion token is gone. */
export async function accountDeleted(cfg: AuthConfig, deletionToken: string): Promise<boolean> {
  try {
    const res = await call(cfg, "POST", "/account-deletion/check", { token: deletionToken });
    return res.ok && (await res.json())?.status === "deleted";
  } catch {
    return false;
  }
}

/** Emails a link to set a new password, on Auth Manager's own page. */
export async function requestPasswordReset(cfg: AuthConfig, email: string): Promise<void> {
  const res = await call(cfg, "POST", "/request-password-reset", { email, redirectTo: "/reset-password" });
  if (!res.ok) throw await failure(res);
}

/** Where the user resets a forgotten password. */
export const forgotPasswordUrl = (cfg: AuthConfig) => `${cfg.url}/forgot-password`;
