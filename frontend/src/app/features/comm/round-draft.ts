import {
  ConferenceGroup,
  ConferencePlan,
  ConferenceRound,
  ConferenceSettings,
} from '../../../gen/schulkern/comm/v1/conference_rounds';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import type { I18nKey } from '../../core/i18n/i18n';
import { numericDate, parseDate } from '../../core/people/labels';
import { parseTime } from './draft';

/** A level at a site in the form, every field as typed. */
export interface GroupDraft {
  groupId: string;
  levelId: string;
  siteId: string;
  dateId: string;
  deadline: string;
  deadlineDays: string;
  minutes: string;
  starts: string;
  forAll: boolean;
  remind: boolean;
  remindDays: string;
  assign: boolean;
  texts: readonly string[];
}

/** A template or a round in the form. */
export interface RoundDraft {
  what: 'plan' | 'round';
  id: string;
  version: bigint;
  open: boolean;
  name: string;
  groups: readonly GroupDraft[];
}

/** The start values of a new level: a conference for everybody, a reminder three days before the deadline, and the assignment. */
export const newGroup = (): GroupDraft => ({
  groupId: '',
  levelId: '',
  siteId: '',
  dateId: '',
  deadline: '',
  deadlineDays: '14',
  minutes: '20',
  starts: '',
  forAll: true,
  remind: true,
  remindDays: '3',
  assign: true,
  texts: ['', '', '', ''],
});

const ofSettings = (s: ConferenceSettings): GroupDraft => ({
  ...newGroup(),
  levelId: s.levelId,
  siteId: s.siteId,
  deadlineDays: String(s.deadlineDays || 14),
  minutes: String(s.minutes),
  starts: s.starts.join(', '),
  forAll: s.forAll,
  remind: s.remind,
  remindDays: String(s.remindDays),
  assign: s.assign,
  texts: s.texts.length === 4 ? s.texts : ['', '', '', ''],
});

export const planDraft = (p?: ConferencePlan): RoundDraft => ({
  what: 'plan',
  id: p?.planId ?? '',
  version: p?.version ?? 0n,
  open: false,
  name: p?.name ?? '',
  groups: p ? p.groups.map(ofSettings) : [newGroup()],
});

/** A new round from a template: only the dates are missing. */
export const roundFrom = (p: ConferencePlan): RoundDraft => ({ ...planDraft(p), what: 'round', id: '', version: 0n });

export const roundDraft = (r: ConferenceRound): RoundDraft => ({
  what: 'round',
  id: r.roundId,
  version: r.version,
  open: r.open,
  name: r.name,
  groups: r.groups.map((g) => ({
    ...ofSettings(g.settings!),
    groupId: g.groupId,
    dateId: g.dateId,
    deadline: numericDate(g.deadline),
  })),
});

/** The day so many days before another: "Tage vor dem Gespräch" of a template. */
export function daysBefore(day: LocalDate, days: number): LocalDate {
  const d = new Date(Date.UTC(day.year, day.month - 1, day.day - days));
  return { year: d.getUTCFullYear(), month: d.getUTCMonth() + 1, day: d.getUTCDate() };
}

const pad = (n: number) => String(n).padStart(2, '0');

/** "08:00, 08:25, …" from the first beginning, the length, the pause and how many; empty while something is missing or the day is too short. */
export function workOut(first: string, minutes: number, pause: number, count: number): string {
  const start = parseTime(first);
  if (!start || !(minutes >= 5) || !(pause >= 0) || !(count >= 1 && count <= 40)) return '';
  const [h, m] = start.split(':').map(Number) as [number, number];
  const at = (i: number) => h * 60 + m + i * (minutes + pause);
  if (at(count - 1) + minutes >= 24 * 60) return '';
  return Array.from({ length: count }, (_, i) => `${pad(Math.floor(at(i) / 60))}:${pad(at(i) % 60)}`).join(', ');
}

/** The times of the field, "08:00", in order; undefined when one of them is no time. */
export function readStarts(text: string): string[] | undefined {
  const parts = text.split(/[,;\s]+/).filter((p) => p);
  const times = parts.map((p) => parseTime(p));
  return times.length > 0 && times.every((t) => t !== undefined) ? (times as string[]).sort() : undefined;
}

export const wholeNumber = (text: string) => (/^\d{1,3}$/.test(text.trim()) ? Number(text) : NaN);

/** What the form sends, or the first thing that is wrong. */
export function readDraft(d: RoundDraft): { groups: ConferenceGroup[]; error?: I18nKey } {
  const groups: ConferenceGroup[] = [];
  if (!d.name.trim()) return { groups, error: 'rounds.error.name' };
  for (const g of d.groups) {
    const starts = readStarts(g.starts);
    const [minutes, remindDays, deadlineDays] = [g.minutes, g.remindDays, g.deadlineDays].map(wholeNumber) as [
      number,
      number,
      number,
    ];
    const deadline = parseDate(g.deadline);
    if (!(minutes >= 5 && minutes <= 240)) return { groups, error: 'rounds.error.minutes' };
    if (!starts) return { groups, error: 'rounds.error.starts' };
    if (!(remindDays >= 1 && remindDays <= 60)) return { groups, error: 'rounds.error.days' };
    if (d.what === 'plan' && !(deadlineDays >= 1 && deadlineDays <= 120)) return { groups, error: 'rounds.error.days' };
    if (d.what === 'round' && !g.dateId && !g.groupId) return { groups, error: 'rounds.error.date' };
    if (d.what === 'round' && !deadline) return { groups, error: 'rounds.error.deadline' };
    groups.push({
      groupId: g.groupId,
      settings: {
        levelId: g.levelId,
        siteId: g.siteId,
        minutes,
        starts,
        forAll: g.forAll,
        deadlineDays: d.what === 'plan' ? deadlineDays : 0,
        remind: g.remind,
        remindDays,
        assign: g.forAll && g.assign,
        texts: [...g.texts],
      },
      dateId: g.dateId,
      day: undefined,
      deadline,
      name: '',
      settled: false,
      movedTo: undefined,
    });
  }
  return { groups };
}
