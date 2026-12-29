import { discardTabs } from "./tabs";

/**
 * Who uses this browser has changed (signed out, session gone, guest on or
 * off): loads the app afresh at the overview, so no list, view or task still
 * running for the previous one carries on.
 */
export function leave() {
  discardTabs();
  window.location.replace("/");
}
