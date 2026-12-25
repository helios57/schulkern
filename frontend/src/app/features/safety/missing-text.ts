import { EvacuationState } from '../../../gen/schulkern/safety/v1/evacuation';
import { MissingCase } from '../../../gen/schulkern/safety/v1/missing';
import type { I18n } from '../../core/i18n/i18n';

type Texts = Pick<I18n, 't' | 'locale'>;

/** "nach der Übung in Lernwil". */
export function afterText(i18n: Texts, c: MissingCase): string {
  if (!c.site) return i18n.t(c.drill ? 'missing.after.drill' : 'missing.after.emergency');
  return i18n.t(c.drill ? 'missing.after.drill.at' : 'missing.after.emergency.at', { site: c.site });
}

/** "Schulleitung, Sekretariat und Daniel Ryser (Coach)". */
export function toldText(i18n: Texts, c: MissingCase): string {
  const who = [
    i18n.t('missing.told.admin'),
    ...(c.office ? [i18n.t('missing.told.office')] : []),
    ...(c.coach ? [i18n.t('missing.told.coach', { name: c.coach })] : []),
  ];
  return new Intl.ListFormat(i18n.locale(), { type: 'conjunction' }).format(who);
}

/** "Gesehen am Sammelplatz um 14:12, von Lukas Meier, erst jetzt übertragen (14:31)"; empty for no late tick. */
export function seenText(i18n: Texts, c: MissingCase): string {
  if (!c.seen) return '';
  const there = c.seen.state === EvacuationState.EVACUATION_STATE_PRESENT;
  return i18n.t(there ? 'missing.seen' : 'missing.left', {
    time: c.seen.clock,
    name: c.seen.by,
    received: c.seenReceived,
  });
}
