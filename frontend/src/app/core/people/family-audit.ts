import { I18n } from '../i18n/i18n';

/** "2026-11-12" as "12.11.2026". */
const day = (iso: string) => iso.split('-').reverse().join('.');

/** What a stored link says beside its six rights: "informed", "from=2027-03-01", "until=2027-07-31" (slice 9B.2). */
export function linkExtras(i18n: Pick<I18n, 't'>, stored: string): string[] {
  return stored.split(',').flatMap((part) => {
    if (part === 'informed') return [i18n.t('people.trail.link.informed')];
    if (part.startsWith('from=')) return [i18n.t('people.trail.link.from', { day: day(part.slice(5)) })];
    if (part.startsWith('until=')) return [i18n.t('people.trail.link.until', { day: day(part.slice(6)) })];
    return [];
  });
}
