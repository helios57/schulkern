/**
 * The browser's clock, for what happens on the device only: how long something took, when a
 * notice may fade. It is the one file that may read it (ESLint, frontend/eslint.config.js).
 *
 * Never for business time: "today", a deadline or a week comes from the server's clock (WhoAmI,
 * from slice K3 on), because a device's clock and time zone are whatever its owner set.
 */
export function deviceNow(): Date {
  return new Date();
}
