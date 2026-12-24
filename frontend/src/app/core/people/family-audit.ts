import { AuditEntry } from '../../../gen/schulkern/core/v1/people';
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

/** "KESB 2027-014 · 2027-01-11|2027-07-31 · Peter Muster" as reference, days and, for somebody without an account, the name. */
function restriction(i18n: Pick<I18n, 't'>, stored: string): { text: string; person: string } {
  const m = /^(.*) · (\d{4}-\d\d-\d\d)\|(\d{4}-\d\d-\d\d)?(?: · (.*))?$/.exec(stored);
  if (!m) return { text: stored, person: '' };
  const until = m[3] ? ` ${i18n.t('people.trail.link.until', { day: day(m[3]) })}` : '';
  return { text: `${m[1]}, ${i18n.t('people.trail.link.from', { day: day(m[2]!) })}${until}`, person: m[4] ?? '' };
}

/** The entries of a change in a family in the audit trail (slice 9B.2); undefined for an entry of anything else. */
export function familyChange(
  i18n: Pick<I18n, 't'>,
  entry: Pick<AuditEntry, 'action' | 'before' | 'after' | 'subjectName' | 'relatedName'>,
): string | undefined {
  const [before, after] = [restriction(i18n, entry.before), restriction(i18n, entry.after)];
  const person = entry.relatedName || after.person || before.person || i18n.t('people.audit.gone');
  switch (entry.action) {
    case 'PICKUP_RESTRICTION_RECORDED':
      return i18n.t('people.trail.change.restrictionRecorded', { person, after: after.text });
    case 'PICKUP_RESTRICTION_CHANGED':
      return i18n.t('people.trail.change.restrictionChanged', { person, before: before.text, after: after.text });
    case 'PICKUP_RESTRICTION_ENDED':
      return i18n.t('people.trail.change.restrictionEnded', { person, before: before.text });
    case 'FAMILY_CHECK_DONE':
      return i18n.t('people.trail.change.familyCheckDone', { child: entry.relatedName, day: day(entry.before) });
  }
  return undefined;
}
