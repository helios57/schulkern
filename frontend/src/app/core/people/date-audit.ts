import { AuditEntry } from '../../../gen/schulkern/core/v1/people';
import { I18n, I18nKey } from '../i18n/i18n';

const CHANGES: Readonly<Record<string, { added: I18nKey; changed: I18nKey; removed: I18nKey }>> = {
  date: {
    added: 'people.trail.change.dateAdded',
    changed: 'people.trail.change.dateChanged',
    removed: 'people.trail.change.dateRemoved',
  },
  kind: {
    added: 'people.trail.change.dateKindAdded',
    changed: 'people.trail.change.dateKindChanged',
    removed: 'people.trail.change.dateKindRemoved',
  },
};

const AUDIENCES: Readonly<Record<string, I18nKey>> = {
  TEAM: 'people.trail.change.yearPart.TEAM',
  PLACES: 'people.trail.change.yearPart.PLACES',
  PERSONS: 'people.trail.change.yearPart.PERSONS',
};

/** What was given to the team early, by the name of the part in the trail. */
const PARTS: Readonly<Record<string, I18nKey>> = {
  COACHES: 'people.trail.change.yearPart.coaches',
  CLASSES: 'people.trail.change.yearPart.classes',
};

/** "2027/28|PLACES|2|30.04.2027" in words: for whom a part of the next school year is there early, and by when to confirm them (UJ-07.S37). */
function partText(i18n: Pick<I18n, 't'>, stored: string): string {
  const [, audience = '', n = '', day = ''] = stored.split('|');
  const key = AUDIENCES[audience];
  if (!key) return i18n.t('people.trail.change.yearPart.none');
  const who = i18n.t(key, { n });
  return day ? i18n.t('people.trail.change.yearPart.until', { who, day }) : who;
}

/** The entries about the dates of the school year and where the staff work (issue 447); undefined for an entry of anything else. */
export function dateChange(
  i18n: Pick<I18n, 't'>,
  entry: Pick<AuditEntry, 'action' | 'field' | 'before' | 'after'>,
): string | undefined {
  const { before, after } = entry;
  if (entry.action === 'STAFF_PLACES_CHANGED') {
    const all = i18n.t('people.trail.change.staffPlaces.all');
    return i18n.t('people.trail.change.staffPlaces', { before: before || all, after: after || all });
  }
  if (entry.action === 'YEAR_PART_CHANGED')
    return i18n.t(PARTS[entry.field] ?? 'people.trail.change.yearPart', {
      year: (after || before).split('|')[0]!,
      before: partText(i18n, before),
      after: partText(i18n, after),
    });
  if (entry.action !== 'SCHOOL_DATE_CHANGED') return undefined;
  if (entry.field === 'copy') return i18n.t('people.trail.change.datesCopied', { before, after });
  if (entry.field === 'release') return i18n.t('people.trail.change.datesReleased', { after });
  if (entry.field === 'import') return i18n.t('people.trail.change.datesImported', { after });
  if (entry.field === 'letter') return i18n.t('people.trail.change.dateLetter', { after });
  const keys = CHANGES[entry.field];
  return keys && i18n.t(!before ? keys.added : !after ? keys.removed : keys.changed, { before, after });
}
