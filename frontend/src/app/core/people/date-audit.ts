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
  if (entry.action !== 'SCHOOL_DATE_CHANGED') return undefined;
  if (entry.field === 'copy') return i18n.t('people.trail.change.datesCopied', { before, after });
  if (entry.field === 'release') return i18n.t('people.trail.change.datesReleased', { after });
  if (entry.field === 'import') return i18n.t('people.trail.change.datesImported', { after });
  if (entry.field === 'letter') return i18n.t('people.trail.change.dateLetter', { after });
  const keys = CHANGES[entry.field];
  return keys && i18n.t(!before ? keys.added : !after ? keys.removed : keys.changed, { before, after });
}
