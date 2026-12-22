import { CompletionReminders } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { I18nKey } from '../../../core/i18n/i18n';

/** What the form holds: the version is that of the server's state it is based on. */
export type ReminderDays = Omit<CompletionReminders, 'rowVersion'>;

/** The three reminders in the order they are counted: their name, what their days count from and the help below the field. */
export const REMINDERS: readonly { label: I18nKey; unit: I18nKey; help: I18nKey }[] = [
  { label: 'epochs.rem.1', unit: 'epochs.rem.1.unit', help: 'epochs.rem.1.help' },
  { label: 'epochs.rem.2', unit: 'epochs.rem.2.unit', help: 'epochs.rem.2.help' },
  { label: 'epochs.rem.3', unit: 'epochs.rem.3.unit', help: 'epochs.rem.3.help' },
];

/** The days of the three reminders, also of those the count leaves out. */
export function daysOf(r: ReminderDays): number[] {
  return [r.firstDays, r.secondDays, r.thirdDays];
}

/** A whole number of days from 1 to 99 as typed; undefined for anything else. */
export function parseDays(text: string): number | undefined {
  const t = text.trim();
  return /^\d{1,2}$/.test(t) && Number(t) >= 1 ? Number(t) : undefined;
}

/** What the form saves; undefined while the days of a counted reminder are not valid. A reminder that does not count keeps its days on the server. */
export function remindersOf(count: number, days: readonly string[]): ReminderDays | undefined {
  const parsed = days.map(parseDays);
  if (parsed.slice(0, count).some((d) => d === undefined)) return undefined;
  return { count, firstDays: parsed[0] ?? 0, secondDays: parsed[1] ?? 0, thirdDays: parsed[2] ?? 0 };
}
