import { GrpcError, GrpcStatus } from 'nggorpc';
import type { I18nKey } from '../i18n/i18n';

/** What the server says about a value or a decision, by its message. */
const REASONS: Readonly<Record<string, I18nKey>> = {
  text: 'form.problem.text',
  number: 'form.problem.number',
  birth_date: 'form.date.wrong',
  ahv_number: 'form.problem.ahv',
  name: 'form.problem.name',
  phones: 'form.problem.phone',
  phone_number: 'form.problem.phone',
  label: 'form.problem.label',
  relationship: 'form.problem.text',
  email: 'form.problem.email',
  role_id: 'form.problem.role',
  full: 'form.problem.full',
  last: 'form.problem.last',
  street: 'form.problem.address',
  building_number: 'form.problem.address',
  postal_code: 'form.problem.address',
  town: 'form.problem.address',
  country_code: 'form.problem.country',
  half_days: 'form.problem.halfDays',
  midday: 'form.problem.halfDays',
  weekdays: 'form.problem.weekdays',
  weekday_not_served: 'form.problem.weekdays',
  unreadable: 'form.problem.unreadable',
  not_enrolled: 'form.problem.notEnrolled',
  open_request: 'form.problem.openRequest',
  no_meals: 'form.problem.noMeals',
  outside_year: 'form.problem.noMeals',
  period_over: 'form.problem.noMeals',
  reason_required: 'form.problem.reasonRequired',
  gone: 'form.problem.gone',
  restricted: 'form.problem.restricted',
  not_offered: 'form.problem.notOffered',
  from_day: 'form.problem.fromDay',
  nobody: 'form.problem.nobody',
  no_midday: 'form.problem.halfDays',
  coming_billed: 'form.problem.billed',
};

/** Why the server refused, as a text of the page; `fallback` for anything it does not explain. */
export function problemKey(error: unknown, fallback: I18nKey): I18nKey {
  if (!(error instanceof GrpcError)) return fallback;
  if (error.code !== GrpcStatus.INVALID_ARGUMENT && error.code !== GrpcStatus.FAILED_PRECONDITION) return fallback;
  if (error.message.startsWith('phone:')) return 'form.problem.phone';
  return REASONS[error.message.split(':')[0] ?? ''] ?? fallback;
}
