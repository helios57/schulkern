import { GrpcError, GrpcStatus } from 'nggorpc';
import type { EmergencyContact } from '../../../gen/schulkern/core/v1/contacts';
import type { Allergy, HealthStudent } from '../../../gen/schulkern/health/v1/health';
import { formatPhone } from '../../core/people/contact';
import { gradeLabel } from '../../core/people/labels';
import type { I18n, I18nKey } from '../../core/i18n/i18n';

/** The ambulance: it stands first wherever a helper looks for a card in an emergency (REQ-CUST-GOV-004). */
export const AMBULANCE = '144';

/** The longest texts, as the server takes them. */
export const MAX_HINT = 300;
export const MAX_NOTE = 1000;
export const MAX_REASON = 200;

/** The 14 allergen groups in the order of the ordinance, each with its name. */
const ALLERGEN_KEYS: Readonly<Record<number, I18nKey>> = {
  1: 'health.allergen.1',
  2: 'health.allergen.2',
  3: 'health.allergen.3',
  4: 'health.allergen.4',
  5: 'health.allergen.5',
  6: 'health.allergen.6',
  7: 'health.allergen.7',
  8: 'health.allergen.8',
  9: 'health.allergen.9',
  10: 'health.allergen.10',
  11: 'health.allergen.11',
  12: 'health.allergen.12',
  13: 'health.allergen.13',
  14: 'health.allergen.14',
};
export const ALLERGENS: readonly number[] = Object.keys(ALLERGEN_KEYS).map(Number);

export function allergenName(i18n: Pick<I18n, 't'>, allergen: number): string {
  const key = ALLERGEN_KEYS[allergen];
  return key ? i18n.t(key) : '';
}

/** *Erdnüsse (Anaphylaxie)* for a life-threatening allergy, else its name. */
export function allergyText(i18n: Pick<I18n, 't'>, a: Allergy): string {
  const name = allergenName(i18n, a.allergen);
  return a.lifeThreatening ? i18n.t('health.allergy.severe', { name }) : name;
}

export function studentName(s: HealthStudent | undefined): string {
  return s ? `${s.firstName} ${s.lastName}` : '';
}

/** *Leo Keller, 3. Klasse*; without a class (in the summer) only the name. */
export function studentLine(i18n: Pick<I18n, 't'>, s: HealthStudent | undefined): string {
  if (!s) return '';
  return s.className ? `${studentName(s)}, ${gradeLabel(i18n, s.grade)}` : studentName(s);
}

/** A phone number as the pages write it, with the address of the call. */
export interface Call {
  text: string;
  href: string;
}

export function callsOf(c: EmergencyContact): Call[] {
  return c.phones.map((number) => ({ text: formatPhone(number), href: `tel:${number}` }));
}

/** The names that hold a text, wherever it stands in them and however it is written. */
export function matches(name: string, search: string): boolean {
  return name.toLocaleLowerCase('de-CH').includes(search.trim().toLocaleLowerCase('de-CH'));
}

/** Whether the server refused with this code and, when given, this message. */
export function refusedWith(error: unknown, code: GrpcStatus, message?: string): boolean {
  return error instanceof GrpcError && error.code === code && (message === undefined || error.message === message);
}
