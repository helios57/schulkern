import { DayPart } from '../../../gen/schulkern/core/v1/staff_plan';
import { EvacuationState } from '../../../gen/schulkern/safety/v1/evacuation';
import { MissingCase, MissingSource } from '../../../gen/schulkern/safety/v1/missing';
import type { I18n } from '../../core/i18n/i18n';

type Texts = Pick<I18n, 't' | 'locale'>;

/** "nach der Übung in Lernwil", "am Vormittag ohne Meldung, Mittelstufe Lernwil". */
export function afterText(i18n: Texts, c: MissingCase): string {
  if (c.source === MissingSource.MISSING_SOURCE_ROLL_CALL || c.source === MissingSource.MISSING_SOURCE_GONE) {
    const gone = c.source === MissingSource.MISSING_SOURCE_GONE;
    const when = i18n.t(
      gone ? 'missing.gone' : c.part === DayPart.DAY_PART_MORNING ? 'missing.notArrived.am' : 'missing.notArrived.pm',
    );
    // A guardian knows the level of her child.
    const where = c.asParent ? '' : [c.levelName, c.site].filter(Boolean).join(' ');
    return [when, where].filter(Boolean).join(', ');
  }
  if (!c.site) return i18n.t(c.drill ? 'missing.after.drill' : 'missing.after.emergency');
  return i18n.t(c.drill ? 'missing.after.drill.at' : 'missing.after.emergency.at', { site: c.site });
}

/** "Schulleitung, Sekretariat und Daniel Ryser (Coach)". */
export function toldText(i18n: Texts, c: MissingCase): string {
  const who = [
    ...(c.team ? [i18n.t('missing.told.team')] : []),
    i18n.t('missing.told.admin'),
    ...(c.office ? [i18n.t('missing.told.office')] : []),
    ...(c.coach ? [i18n.t('missing.told.coach', { name: c.coach })] : []),
  ];
  return new Intl.ListFormat(i18n.locale(), { type: 'conjunction' }).format(who);
}

/** "Gesehen am Sammelplatz um 14:12, von Lukas Meier, erst jetzt übertragen (14:31)"; empty for nobody. */
export function seenText(i18n: Texts, c: MissingCase): string {
  if (!c.seen) return '';
  const there = c.seen.state === EvacuationState.EVACUATION_STATE_PRESENT;
  if (c.seenHere) return i18n.t('missing.here', { time: c.seen.clock, name: c.seen.by });
  return i18n.t(there ? 'missing.seen' : 'missing.left', {
    time: c.seen.clock,
    name: c.seen.by,
    received: c.seenReceived,
  });
}

/** One line about a case in a list: "Die Eltern wissen es noch nicht", with the police and a late tick before it. */
export function stateText(i18n: Texts, c: MissingCase): string {
  const there = c.seen?.state === EvacuationState.EVACUATION_STATE_PRESENT;
  const seen = c.seen && i18n.t(there ? 'missing.group.seen' : 'missing.group.left', { time: c.seen.clock });
  return [
    ...(seen ? [c.seenHere ? `${seenText(i18n, c)}.` : seen] : []),
    ...(c.police ? [i18n.t('missing.police.since', { time: c.police })] : []),
    c.nobodyReached
      ? i18n.t('missing.group.unreached')
      : c.parentsWait
        ? i18n.t('missing.group.waits')
        : i18n.t('missing.parentsTold', { time: c.parentsTold }),
    ...(c.takenBy ? [i18n.t('missing.taken', { name: c.takenBy, time: c.taken })] : []),
  ].join(' ');
}
