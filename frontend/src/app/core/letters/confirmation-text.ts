import { Confirmation, ConfirmationKind } from '../../../gen/schulkern/core/v1/communes';
import type { I18n } from '../i18n/i18n';

export const isExit = (c: Confirmation) => c.kind === ConfirmationKind.CONFIRMATION_KIND_EXIT;
/** She came or leaves during the school year: the office is asked about her alone. */
export const isHint = (c: Confirmation) => c.entry || isExit(c);

/** The question about a child who came or leaves during the school year. */
export function hintText(i18n: Pick<I18n, 't'>, c: Confirmation): string {
  const exit = isExit(c);
  const name = c.childName;
  if (!c.communeName) return i18n.t(exit ? 'communes.ask.exit.open' : 'communes.ask.school.open', { name });
  return i18n.t(exit ? 'communes.ask.exit' : 'communes.ask.school', { name, commune: c.communeName });
}
