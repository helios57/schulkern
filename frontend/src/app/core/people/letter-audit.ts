import { AuditEntry } from '../../../gen/schulkern/core/v1/people';
import { I18n, I18nKey } from '../i18n/i18n';

const LETTERS = ['LETTER_CHANGED', 'LETTER_SETTINGS_CHANGED', 'TRIAL_CHILD_CHANGED'];
const FIELDS: Readonly<Record<string, I18nKey>> = {
  letter_written: 'people.trail.change.letter_written',
  letter_sent: 'people.trail.change.letter_sent',
  letter_removed: 'people.trail.change.letter_removed',
  letter_template: 'people.trail.change.letter_template',
  letter_signers: 'people.trail.change.letter_signers',
  letter_trial_months: 'people.trail.change.letter_trial_months',
  letter_signature: 'people.trail.change.letter_signature',
  trial_added: 'people.trail.change.trial_added',
  trial_changed: 'people.trail.change.trial_changed',
  trial_removed: 'people.trail.change.trial_removed',
  trial_over: 'people.trail.change.trial_over',
  trial_enrolled: 'people.trail.change.trial_enrolled',
};

/** The entries about the letters of the school in the audit trail (slice 9B.49), which never hold a text; undefined for an entry of anything else. */
export function letterChange(
  i18n: Pick<I18n, 't'>,
  entry: Pick<AuditEntry, 'action' | 'field' | 'before' | 'after'>,
): string | undefined {
  const key = LETTERS.includes(entry.action) ? FIELDS[entry.field] : undefined;
  return key && i18n.t(key, { before: entry.before || '–', after: entry.after || '–' });
}
