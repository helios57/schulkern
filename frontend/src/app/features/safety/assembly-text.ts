import {
  Evacuation,
  EvacuationCount,
  EvacuationKind,
  EvacuationPerson,
  EvacuationState,
  EvacuationTick,
  EvacuationWho,
} from '../../../gen/schulkern/safety/v1/evacuation';
import type { I18n, I18nKey } from '../../core/i18n/i18n';
import { noteText } from './attendance-text';

type Texts = Pick<I18n, 't' | 'locale'>;

export const emergency = (e: Pick<Evacuation, 'kind'>): boolean => e.kind === EvacuationKind.EVACUATION_KIND_EMERGENCY;

const kindText = (i18n: Texts, e: Evacuation) => i18n.t(emergency(e) ? 'alarm.emergency' : 'alarm.drill');

/** "Ernstfall in Lernwil", "Übung" in a school without sites. */
export function alarmText(i18n: Texts, e: Evacuation): string {
  const kind = kindText(i18n, e);
  return e.site?.name ? i18n.t('alarm.at', { kind, site: e.site.name }) : kind;
}

/** "Ernstfall in Lernwil seit 14:05". */
export const sinceText = (i18n: Texts, e: Evacuation): string =>
  i18n.t('alarm.since', { alarm: alarmText(i18n, e), time: e.since });

/** "1 Kind und 1 Besuch"; empty for nobody. */
export function whoText(i18n: Texts, n: EvacuationCount): string {
  const words = (count: number, what: 'child' | 'adult' | 'visit') =>
    count > 0 ? [i18n.t(`attendance.${what}.${count === 1 ? 'one' : 'other'}`, { n: count })] : [];
  return new Intl.ListFormat(i18n.locale(), { type: 'conjunction' }).format([
    ...words(n.children, 'child'),
    ...words(n.adults, 'adult'),
    ...words(n.visits, 'visit'),
  ]);
}

export const sum = (n: EvacuationCount | undefined): number => (n ? n.children + n.adults + n.visits : 0);

/** "1 Kind fehlt", "1 Kind und 1 Besuch fehlen". */
export const missingText = (i18n: Texts, n: EvacuationCount): string =>
  i18n.t(sum(n) === 1 ? 'alarm.misses.one' : 'alarm.misses.other', { who: whoText(i18n, n) });

/** "Julia Widmer, 5./6. Klasse", "Sara W., Besuch": as somebody is named who is missing. */
export function fullText(i18n: Texts, p: EvacuationPerson): string {
  const visit = p.who === EvacuationWho.EVACUATION_WHO_VISITOR && i18n.t('attendance.visits');
  return [p.fullName, p.className, visit].filter(Boolean).join(', ');
}

/** The class of a child or the level of an adult; a visitor is one. */
function placeOf(i18n: Texts, p: EvacuationPerson): string {
  if (p.who === EvacuationWho.EVACUATION_WHO_VISITOR)
    return [i18n.t('attendance.visits'), p.remark].filter(Boolean).join(', ');
  if (p.who === EvacuationWho.EVACUATION_WHO_ADULT)
    return [i18n.t('attendance.adult'), p.level].filter(Boolean).join(', ');
  return p.className || p.level;
}

/** "Petra Lang und Lukas Meier, 14:07". */
const tickedText = (i18n: Texts, ticks: readonly EvacuationTick[]): string => {
  const by = [...new Set(ticks.map((t) => t.by).filter(Boolean))];
  return [new Intl.ListFormat(i18n.locale(), { type: 'conjunction' }).format(by), ticks[0]?.clock]
    .filter(Boolean)
    .join(', ');
};

/** What stands below a name: "5./6. Klasse, am Vormittag abgemeldet", "OS 8/9, Petra Lang, 14:07". */
export function metaText(i18n: Texts, p: EvacuationPerson): string {
  const counts = p.ticks.filter((t) => t.state === p.state && t.state !== EvacuationState.EVACUATION_STATE_OPEN);
  return [
    placeOf(i18n, p),
    noteText(i18n, p, true),
    p.reported && i18n.t('alarm.reported'),
    p.hint && i18n.t('alarm.hint', { time: p.hint }),
    p.missed && p.state === EvacuationState.EVACUATION_STATE_OPEN && i18n.t('alarm.missed.drill'),
    counts.length > 0 && tickedText(i18n, counts),
  ]
    .filter(Boolean)
    .join(', ');
}

/** What the server said about something that could not be taken. */
export const REFUSED: Readonly<Record<string, I18nKey>> = {
  not_counting: 'alarm.error.notCounting',
  quiet: 'alarm.error.quiet',
  ended: 'alarm.error.ended',
  ask_office: 'alarm.error.askOffice',
  stale: 'alarm.error.stale',
};
