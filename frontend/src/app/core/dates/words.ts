import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import type { NamedPlace, SchoolDate, SchoolPlace } from '../../../gen/schulkern/core/v1/dates';
import { I18n } from '../i18n/i18n';
import { numericDate } from '../people/labels';

type Words = Pick<I18n, 't' | 'locale'>;

/** A day as a number to compare. */
export const order = (d: LocalDate | undefined): number => (d ? d.year * 10_000 + d.month * 100 + d.day : 0);

const asDate = (d: LocalDate) => new Date(Date.UTC(d.year, d.month - 1, d.day));

/** "Do, 04.03.2027" or "Mo, 24.05. – Fr, 28.05.2027". */
export function daysText(i18n: Words, d: Pick<SchoolDate, 'firstDay' | 'lastDay'>): string {
  const [first, last] = [d.firstDay, d.lastDay ?? d.firstDay];
  if (!first || !last) return '';
  const short = new Intl.DateTimeFormat(i18n.locale(), { weekday: 'short', timeZone: 'UTC' });
  const text = (x: LocalDate, year: boolean) =>
    `${short.format(asDate(x)).replace(/\.$/, '')}, ${year ? numericDate(x) : numericDate(x).slice(0, 6)}`;
  if (order(first) === order(last)) return text(first, true);
  return `${text(first, first.year !== last.year)} – ${text(last, true)}`;
}

/** "12.03." or "24.05.–28.05.": the days a moved date was announced for; nothing while it did not move. */
export function movedDays(d: Pick<SchoolDate, 'movedFrom' | 'movedFromLast'>): string {
  if (!d.movedFrom) return '';
  const [first, last] = [d.movedFrom, d.movedFromLast ?? d.movedFrom].map((x) => numericDate(x).slice(0, 6));
  return first === last ? first! : `${first}–${last}`;
}

/** "19:00–21:00", "ab 18:00" or nothing. */
export function timeText(i18n: Words, d: Pick<SchoolDate, 'startsAt' | 'endsAt'>): string {
  if (!d.startsAt) return '';
  return d.endsAt ? `${d.startsAt}–${d.endsAt}` : i18n.t('dates.from', { time: d.startsAt });
}

/** Sites and levels in words: "Lernwil: Mittelstufe, Oberstufe · Spielhausen"; a school with one site names the levels alone. */
export function placesText(
  i18n: Words,
  places: readonly SchoolPlace[],
  sites: readonly NamedPlace[],
  levels: readonly NamedPlace[],
): string {
  const named = (ids: ReadonlySet<string>) => levels.filter((l) => ids.has(l.id)).map((l) => l.name);
  const parts = [{ id: '', name: '' }, ...sites].flatMap((s) => {
    const here = places.filter((p) => !p.gone && p.siteId === s.id);
    if (here.length === 0) return [];
    const of = here.some((p) => !p.levelId) ? [] : named(new Set(here.map((p) => p.levelId)));
    const site = sites.length > 1 ? s.name : '';
    if (of.length === 0) return [site || i18n.t('dates.where.all')];
    return [site ? `${site}: ${of.join(', ')}` : of.join(', ')];
  });
  return [...parts, ...places.flatMap((p) => p.gone ?? [])].join(' · ') || i18n.t('dates.where.all');
}

/** Whether a date holds for the site and the level a list is narrowed to; an empty ID is all. */
export function holdsFor(places: readonly SchoolPlace[], choice: SchoolPlace): boolean {
  const same = (a: string, b: string) => !a || !b || a === b;
  if (!choice.siteId && !choice.levelId) return true;
  return (
    places.length === 0 ||
    places.some((p) => !p.gone && same(p.siteId, choice.siteId) && same(p.levelId, choice.levelId))
  );
}

/** What a changed date says to the team: "Elternabend: Di, 14.09.2027 → Di, 21.09.2027", "Neu: …" or "Entfällt: …" (UJ-07.S38). */
export function changeText(
  i18n: Words,
  before: SchoolDate | undefined,
  after: SchoolDate | undefined,
  names: { sites: readonly NamedPlace[]; levels: readonly NamedPlace[]; kinds: readonly NamedPlace[] },
): string {
  const when = (d: SchoolDate) => [daysText(i18n, d), timeText(i18n, d), d.place].filter(Boolean).join(', ');
  if (!before) return i18n.t('dates.news.new', { title: after?.title ?? '', when: after ? when(after) : '' });
  if (!after) return i18n.t('dates.news.gone', { title: before.title, when: when(before) });
  const kind = (d: SchoolDate) => names.kinds.find((k) => k.id === d.kindId)?.name ?? i18n.t('dates.dayOff');
  const said: readonly ((d: SchoolDate) => string)[] = [
    (d) => d.title,
    (d) => daysText(i18n, d),
    (d) => timeText(i18n, d),
    (d) => d.place,
    (d) => placesText(i18n, d.places, names.sites, names.levels),
    kind,
    (d) => d.note,
  ];
  const parts = said
    .map((say) => [say(before), say(after)] as const)
    .filter(([a, b]) => a !== b)
    .map(([a, b]) => `${a || '–'} → ${b || '–'}`);
  if (before.teamOnly !== after.teamOnly)
    parts.push(i18n.t(after.teamOnly ? 'dates.news.teamOnly' : 'dates.news.forAll'));
  return `${after.title}: ${parts.join('; ')}`.slice(0, MAX_LINE);
}

/** How long a line of the collected notice may be (YearPartLine.text). */
export const MAX_LINE = 300;
