import type { Locale } from './i18n/i18n';

/** The start pages whose files the build lists (frontend/scripts/starts.mjs); `shell` is what everyone signed in needs. */
export type Start = 'shell' | 'home' | 'overview' | 'pickup' | 'teacher' | 'week' | 'kitchen';
/** What an enabled feature or her role adds to a start page, listed there too. */
export type StartPart =
  'yearTodo' | 'halfDays' | 'safetyFlags' | 'emergencyTasks' | 'openFields' | 'phoneHint' | 'alarmBar';
/** A start page with its parts, in one text: "overview halfDays emergencyTasks". */
export type StartFiles = Start | `${Start} ${string}`;

/** Which start page this device opened last; public/boot.js loads its files before the app runs. It says no more than which page that was. */
export const START_KEY = 'sk.start';

/** Loads the files of a start page side by side (public/boot.js), so nothing waits for the one before it. A file is asked for once. */
export function loadStart(start: StartFiles, locale: Locale): void {
  (window as { skLoadStart?: (start: string, locale: string) => void }).skLoadStart?.(start, locale);
}

/** Remembers the start page of who is signed in; null forgets it, so nobody loads the pages of somebody who has left. */
export function keepStart(start: StartFiles | null): void {
  try {
    if (start) localStorage.setItem(START_KEY, start);
    else localStorage.removeItem(START_KEY);
  } catch {
    // Without storage the files come once the app knows who is signed in.
  }
}
