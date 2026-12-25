/** Whose running alarm this browser keeps through a reload (features/safety/alarm-store.ts, ADR-13): the account; '' for nobody's. */
const MARK = 'sk.alarm';
/** The database with the list, the ticks that wait and their key. */
export const ALARM_DB = 'schulkern-alarm';

export function alarmOwner(): string {
  try {
    return localStorage.getItem(MARK) ?? '';
  } catch {
    return '';
  }
}

export function markAlarm(account: string): void {
  try {
    localStorage.setItem(MARK, account);
  } catch {
    // Without a store the alarm is only in the memory of the page.
  }
}

/** Drops the alarm that is kept, with its key, unless it is this account's: at the sign-out, and before anything is shown to somebody else. */
export function dropAlarm(but = ''): void {
  const owner = alarmOwner();
  if (!owner || owner === but) return;
  localStorage.removeItem(MARK);
  indexedDB.deleteDatabase(ALARM_DB);
}
