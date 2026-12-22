import { AuditEntry } from '../../../gen/schulkern/core/v1/people';
import { I18n } from '../i18n/i18n';

/** The entries of the shared tablets in the audit trail (slice 3A.5); undefined for an entry of anything else. */
export function deviceChange(
  i18n: Pick<I18n, 't'>,
  entry: Pick<AuditEntry, 'action' | 'field' | 'before' | 'after'>,
): string | undefined {
  switch (entry.action) {
    case 'DEVICE_PAIRED':
      return i18n.t('people.trail.change.devicePaired', { name: nameOf(entry.after) });
    case 'DEVICE_REVOKED':
      return i18n.t('people.trail.change.deviceRevoked', { name: nameOf(entry.before) });
    case 'DEVICE_EXPIRED':
      return i18n.t('people.trail.change.deviceExpired', { name: nameOf(entry.before) });
    case 'DEVICE_DAYS_CHANGED':
      if (entry.field === 'device_person_minutes')
        return i18n.t('people.trail.change.deviceMinutes', { before: entry.before, after: entry.after });
      return i18n.t('people.trail.change.deviceDays', { before: entry.before, after: entry.after });
  }
  return undefined;
}

/** "Küchentablet; kitchen": the name stands before the last semicolon. */
const nameOf = (stored: string) => stored.slice(0, Math.max(0, stored.lastIndexOf('; ')));
