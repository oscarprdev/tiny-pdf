import { APP_HOME } from "./files";
import { discardTabs } from "./tabs";

/** What the next page has to tell. Only a code is kept, never a text or a file name. */
export type Notice = "session-ended" | "account-deleted";

const KEY = "tinypdf.notice";
let leaving = false; // the page is on its way out, and the notice is for the next one

/** Keeps something to tell after the page is loaded again. */
export const keepNotice = (notice: Notice) => sessionStorage.setItem(KEY, notice);

/** What there is to tell, once: it is removed as it is read. */
export function takeNotice(): Notice | null {
  if (leaving) return null;
  const notice = sessionStorage.getItem(KEY);
  sessionStorage.removeItem(KEY);
  return notice === "session-ended" || notice === "account-deleted" ? notice : null;
}

/**
 * Who uses this browser has changed (signed in, signed out, session gone):
 * loads the app afresh at the overview, so no list, view or task still running
 * for the previous one carries on.
 */
export function leave(notice?: Notice) {
  leaving = true;
  discardTabs();
  if (notice) keepNotice(notice); // without one, a notice kept before stays
  window.location.replace(APP_HOME);
}

/**
 * Like leave(), but at the same address: for someone who signed in to open it.
 * The address is never taken from a parameter, which could lead anywhere.
 */
export function reloadHere() {
  discardTabs();
  window.location.reload();
}
