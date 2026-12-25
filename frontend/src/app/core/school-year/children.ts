import type { YearChoice, YearStudent } from '../../../gen/schulkern/core/v1/school_year';
import { YearCoachLost, YearStudentState } from '../../../gen/schulkern/core/v1/school_year';
import type { ChipTone } from '../../ui/chip';
import type { I18n, I18nKey } from '../i18n/i18n';

// The children of a school year in preparation (slice 11A.2b, UJ-07.S6, S20, S21): what stands by hand, what a list shows and what a step changes.

/** "1 Kind", "6 Kinder". */
export const kids = (i18n: I18n, n: number): string =>
  i18n.t(n === 1 ? 'schoolyear.kids.one' : 'schoolyear.kids', { n });

/** The value of a select that follows the proposal. */
export const PROPOSAL = '';
/** The class stays open; no coach of her own, so the class teacher. */
export const NONE = 'none';
/** A step for many children leaves the field as it is. */
export const KEEP = 'keep';

/** What the list shows. */
export const SHOWS = [
  'all',
  'noClass',
  'noCoach',
  'hand',
  'changed',
  'enters',
  'goes',
  'repeats',
  'goUp',
  'level',
] as const;
export type Show = (typeof SHOWS)[number];

export const inYear = (s: YearStudent): boolean =>
  s.state === YearStudentState.YEAR_STUDENT_STATE_STAYS || s.state === YearStudentState.YEAR_STUDENT_STATE_ENTERS;

export const repeats = (s: YearStudent): boolean => !!s.today && inYear(s) && s.next?.grade === s.today.grade;
export const goesUp = (s: YearStudent): boolean => !!s.today && inYear(s) && (s.next?.grade ?? 0) > s.today.grade;
export const changesLevel = (s: YearStudent): boolean =>
  !!s.today && inYear(s) && !!s.next?.levelId && s.next.levelId !== s.today.levelId;

export function byHand(s: YearStudent): boolean {
  const c = s.choice;
  return !!c && [c.goes, c.grade, c.classId, c.levelId, c.coachUserId].some((x) => x !== undefined);
}

const SHOW: Record<Show, (s: YearStudent) => boolean> = {
  all: () => true,
  noClass: (s) => inYear(s) && !s.next?.classId,
  noCoach: (s) => inYear(s) && !s.next?.coachUserId,
  hand: byHand,
  changed: (s) => s.changed,
  enters: (s) => s.state === YearStudentState.YEAR_STUDENT_STATE_ENTERS,
  goes: (s) => !inYear(s),
  repeats,
  goUp: goesUp,
  level: changesLevel,
};

/** Her class in the new year; who goes stands with her class of today. */
const classOf = (s: YearStudent): string => (inYear(s) ? s.next?.className : s.today?.className) ?? '';

/** What the search looks at: the name, the class and the coach. */
export const searched = (s: YearStudent): readonly (string | undefined)[] => [
  s.firstName,
  s.lastName,
  classOf(s),
  s.next?.coachName,
];

/** The children a list shows: classId is a class of the new year, NONE for those without one and '' for every class. Who goes stands with her class of today. */
export function filtered(list: readonly YearStudent[], className: string, show: Show): readonly YearStudent[] {
  return list.filter(
    (s) =>
      SHOW[show](s) &&
      (className === '' || (className === NONE ? inYear(s) && !s.next?.classId : classOf(s) === className)),
  );
}

/** A mark beside a child. */
export interface Mark {
  key: I18nKey;
  params?: Record<string, string>;
  tone: ChipTone;
}

const LOST: Partial<Record<YearCoachLost, I18nKey>> = {
  [YearCoachLost.YEAR_COACH_LOST_EXIT]: 'schoolyear.lost.exit',
  [YearCoachLost.YEAR_COACH_LOST_ROLE]: 'schoolyear.lost.role',
  [YearCoachLost.YEAR_COACH_LOST_LEVEL]: 'schoolyear.lost.level',
};

export function marks(s: YearStudent): Mark[] {
  const out: Mark[] = [];
  if (s.state === YearStudentState.YEAR_STUDENT_STATE_ENTERS) out.push({ key: 'schoolyear.mark.enters', tone: 'ok' });
  if (s.state === YearStudentState.YEAR_STUDENT_STATE_GOES) out.push({ key: 'schoolyear.mark.goes', tone: 'warn' });
  if (s.state === YearStudentState.YEAR_STUDENT_STATE_FINISHES)
    out.push({ key: 'schoolyear.mark.finishes', tone: 'neutral' });
  if (s.changed) out.push({ key: 'schoolyear.mark.changed', tone: 'warn' });
  if (!inYear(s)) return out;
  if (repeats(s)) out.push({ key: 'schoolyear.mark.repeats', tone: 'neutral' });
  if (changesLevel(s))
    out.push({
      key: 'schoolyear.mark.level',
      params: { from: s.today!.levelName, to: s.next!.levelName },
      tone: 'primary',
    });
  if (!s.next?.classId) out.push({ key: 'schoolyear.mark.noClass', tone: 'warn' });
  if (!s.next?.levelId) out.push({ key: 'schoolyear.mark.noLevel', tone: 'warn' });
  if (!s.next?.coachUserId) out.push({ key: 'schoolyear.mark.noCoach', tone: 'warn' });
  const lost = LOST[s.coachLost];
  if (lost) out.push({ key: lost, tone: 'warn' });
  if (s.incomplete) out.push({ key: 'schoolyear.mark.incomplete', tone: 'warn' });
  if (s.levelKept) out.push({ key: 'schoolyear.mark.levelKept', tone: 'neutral' });
  const hand: readonly [boolean, I18nKey][] = [
    [s.choice?.grade !== undefined && !repeats(s), 'schoolyear.hand.grade'],
    [s.choice?.classId !== undefined, 'schoolyear.hand.class'],
    [s.choice?.levelId !== undefined, 'schoolyear.hand.level'],
    [s.choice?.coachUserId !== undefined, 'schoolyear.hand.coach'],
  ];
  for (const [on, key] of hand) if (on) out.push({ key, tone: 'neutral' });
  return out;
}

/** The form of one child: PROPOSAL in a field that follows the proposal. */
export interface ChildDraft {
  stays: boolean;
  grade: string;
  classId: string;
  levelId: string;
  coach: string;
}

export function draftOf(s: YearStudent): ChildDraft {
  const c = s.choice;
  const id = (v: string | undefined) => (v === undefined ? PROPOSAL : v || NONE);
  return {
    stays: inYear(s),
    grade: c?.grade === undefined ? PROPOSAL : String(c.grade),
    classId: id(c?.classId),
    levelId: c?.levelId ?? PROPOSAL,
    coach: id(c?.coachUserId),
  };
}

/** What stands by hand after the form: whether she stays is by hand only when the proposal says something else. */
export function choiceOf(d: ChildDraft, s: YearStudent): YearChoice {
  const id = (v: string) => (v === PROPOSAL ? undefined : v === NONE ? '' : v);
  return {
    goes: d.stays === !s.proposalFinishes ? undefined : !d.stays,
    grade: d.grade === PROPOSAL ? undefined : Number(d.grade),
    classId: id(d.classId),
    levelId: d.levelId === PROPOSAL ? undefined : d.levelId,
    coachUserId: id(d.coach),
  };
}

/** One step for many children: KEEP leaves a field, reset takes everything back to the proposal. */
export interface Step {
  classId: string;
  coach: string;
  stays: 'keep' | 'stays' | 'goes' | 'reset';
}

export function stepped(s: YearStudent, step: Step): YearChoice {
  if (step.stays === 'reset') return emptyChoice();
  const d = draftOf(s);
  if (step.classId !== KEEP) d.classId = step.classId;
  if (step.coach !== KEEP) d.coach = step.coach;
  if (step.stays !== 'keep') d.stays = step.stays === 'stays';
  return choiceOf(d, s);
}

export const emptyChoice = (): YearChoice => ({
  goes: undefined,
  grade: undefined,
  classId: undefined,
  levelId: undefined,
  coachUserId: undefined,
});

/** The grades a child can have: hers again, one up, two up; every grade for a child who enters; what stands there already in any case. */
export function gradesFor(s: YearStudent): readonly number[] {
  const all = Array.from({ length: 13 }, (_, g) => g);
  if (!s.today) return all;
  const from = s.today.grade;
  return all.filter((g) => (g >= from && g <= from + 2) || g === s.choice?.grade);
}
