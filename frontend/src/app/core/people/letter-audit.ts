import { AuditEntry } from '../../../gen/schulkern/core/v1/people';
import { I18n, I18nKey } from '../i18n/i18n';

const LETTERS = ['LETTER_CHANGED', 'LETTER_SETTINGS_CHANGED', 'TRIAL_CHILD_CHANGED', 'COMMUNES_CHANGED'];
const FIELDS: Readonly<Record<string, I18nKey>> = {
  letter_written: 'people.trail.change.letter_written',
  letter_sent: 'people.trail.change.letter_sent',
  letter_removed: 'people.trail.change.letter_removed',
  letter_over: 'people.trail.change.letter_over',
  letter_template: 'people.trail.change.letter_template',
  letter_signers: 'people.trail.change.letter_signers',
  letter_trial_months: 'people.trail.change.letter_trial_months',
  letter_years: 'people.trail.change.letter_years',
  letter_signature: 'people.trail.change.letter_signature',
  trial_added: 'people.trail.change.trial_added',
  trial_changed: 'people.trail.change.trial_changed',
  trial_removed: 'people.trail.change.trial_removed',
  trial_over: 'people.trail.change.trial_over',
  trial_enrolled: 'people.trail.change.trial_enrolled',
  commune: 'people.trail.change.commune',
  commune_day: 'people.trail.change.commune_day',
  confirmations_prepared: 'people.trail.change.confirmations_prepared',
  confirmations_sent: 'people.trail.change.confirmations_sent',
  confirmations_by_hand: 'people.trail.change.confirmations_by_hand',
  confirmations_failed: 'people.trail.change.confirmations_failed',
  confirmations_opened: 'people.trail.change.confirmations_opened',
  child_commune: 'people.trail.change.child_commune',
  confirmation_finished: 'people.trail.change.confirmation_finished',
  confirmation_opened: 'people.trail.change.confirmation_opened',
  confirmation_discarded: 'people.trail.change.confirmation_discarded',
  confirmation_restored: 'people.trail.change.confirmation_restored',
};

const WINDOW_LEFT: I18nKey = 'people.trail.change.letter_window_left';
const WINDOW_RIGHT: I18nKey = 'people.trail.change.letter_window_right';

/** The entries about the letters of the school in the audit trail (slices 9B.49, 9B.50), which never hold a text; undefined for an entry of anything else. */
export function letterChange(
  i18n: Pick<I18n, 't'>,
  entry: Pick<AuditEntry, 'action' | 'field' | 'before' | 'after'>,
): string | undefined {
  const window = entry.after === 'left' ? WINDOW_LEFT : WINDOW_RIGHT;
  const known = entry.field === 'letter_window' ? window : FIELDS[entry.field];
  const key = LETTERS.includes(entry.action) ? known : undefined;
  return key && i18n.t(key, { before: entry.before || '–', after: entry.after || '–' });
}
