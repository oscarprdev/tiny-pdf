import { APP_HOME } from "./files";
import { discardTabs } from "./tabs";

/**
 * Who uses this browser has changed (signed in, signed out, session gone):
 * loads the app afresh at the overview, so no list, view or task still running
 * for the previous one carries on.
 */
export function leave() {
  discardTabs();
  window.location.replace(APP_HOME);
}
