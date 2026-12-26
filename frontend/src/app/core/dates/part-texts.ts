import { YearPart, YearPartChange, YearPartChild } from '../../../gen/schulkern/core/v1/year_parts';
import type { NamedPlace } from '../../../gen/schulkern/core/v1/dates';
import { I18n, I18nKey } from '../i18n/i18n';
import { MAX_LINE, changeText } from './words';

type Names = { sites: readonly NamedPlace[]; levels: readonly NamedPlace[]; kinds: readonly NamedPlace[] };

/** The parts of a school year whose entries are children, by their name in the address of the page. */
export const CHILD_PARTS = { coaches: YearPart.YEAR_PART_COACHES, classes: YearPart.YEAR_PART_CLASSES } as const;

/** What a text is about when it is another one for the children than for the dates. */
export type PartText =
  'title' | 'lead' | 'sentence' | 'whole' | 'help' | 'quiet' | 'there' | 'ask' | 'missing' | 'link' | 'none' | 'not';

const DATES: Readonly<Record<PartText, I18nKey>> = {
  title: 'dates.preview.title',
  lead: 'dates.preview.lead',
  sentence: 'dates.early.sentence',
  whole: 'dates.early.whole',
  help: 'dates.news.help',
  quiet: 'dates.preview.quiet',
  there: 'dates.preview.there',
  ask: 'dates.preview.withdraw.ask',
  missing: 'dates.preview.missing.one',
  link: 'dates.preview.missing.link',
  none: 'dates.preview.missing.none',
  not: 'dates.preview.missing.not',
};

/** The text of a part: the coaches and the classes have a title and a lead of their own and share the rest. */
export function partText(part: YearPart, text: PartText): I18nKey {
  if (part === YearPart.YEAR_PART_DATES) return DATES[text];
  if (text !== 'title' && text !== 'lead') return `dates.children.${text}`;
  return part === YearPart.YEAR_PART_COACHES ? `dates.coaches.${text}` : `dates.classes.${text}`;
}

/** What a change says to the team: of a date its days, of a child "Timo B.: Ruth Ammann → Simon Hunziker" (UJ-07.S38, S43). */
export function partLine(i18n: Pick<I18n, 't' | 'locale'>, part: YearPart, c: YearPartChange, names: Names): string {
  if (part === YearPart.YEAR_PART_DATES) return changeText(i18n, c.dateBefore, c.dateAfter, names);
  const says = (x: YearPartChild): readonly string[] =>
    part === YearPart.YEAR_PART_COACHES
      ? [x.coachName || i18n.t('dates.children.noCoach')]
      : [x.className || i18n.t('dates.children.noClass'), x.levelName || '–'];
  const [before, after] = [c.childBefore, c.childAfter];
  if (!after) return i18n.t('dates.children.gone', { name: before?.name ?? '' });
  if (!before) return i18n.t('dates.news.new', { title: after.name, when: says(after)[0]! });
  const now = says(after);
  const parts = says(before).flatMap((was, i) => (was === now[i] ? [] : [`${was} → ${now[i]}`]));
  return `${after.name}: ${parts.join('; ')}`.slice(0, MAX_LINE);
}
