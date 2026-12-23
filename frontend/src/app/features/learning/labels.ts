import { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';
import {
  YearReportBegin,
  YearReportBlock,
  YearReportBlockKind,
  YearReportResponsible,
  YearReportSection,
  YearReportStart,
  YearReportTemplate,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import {
  FamilyYearReport,
  YearReportFeedbackMark,
  YearReportField,
  YearReportFieldPart,
  YearReportFieldState,
  YearReportVersion,
} from '../../../gen/schulkern/learning/v1/year_report';
import type { Refusal } from './learning.api';

/** The languages of a template by their own names. */
const LANGUAGES: Readonly<Record<string, I18nKey>> = {
  'de-CH': 'learning.language.de',
  'fr-CH': 'learning.language.fr',
  'it-CH': 'learning.language.it',
  en: 'learning.language.en',
};

export function languageName(i18n: I18n, tag: string): string {
  const key = LANGUAGES[tag];
  return key ? i18n.t(key) : tag;
}

export const KIND_KEYS: Readonly<Partial<Record<YearReportBlockKind, I18nKey>>> = {
  [YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SENTENCE]: 'learning.kind.sentence',
  [YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_STANDARD_TEXT]: 'learning.kind.standard',
  [YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_FREE_TEXT]: 'learning.kind.free',
  [YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_RUNNING_TEXT]: 'learning.kind.running',
  [YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_MODULES]: 'learning.kind.modules',
  [YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_OFFERINGS]: 'learning.kind.offerings',
  [YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SELF_MODULES]: 'learning.kind.self',
};

export const BEGINS: readonly { value: YearReportBegin; key: I18nKey }[] = [
  { value: YearReportBegin.YEAR_REPORT_BEGIN_FIRST_NAME, key: 'learning.begin.firstName' },
  { value: YearReportBegin.YEAR_REPORT_BEGIN_PRONOUN, key: 'learning.begin.pronoun' },
  { value: YearReportBegin.YEAR_REPORT_BEGIN_NOTHING, key: 'learning.begin.nothing' },
];

export const RESPONSIBLES: readonly { value: YearReportResponsible; key: I18nKey }[] = [
  { value: YearReportResponsible.YEAR_REPORT_RESPONSIBLE_COACH, key: 'learning.by.coach' },
  { value: YearReportResponsible.YEAR_REPORT_RESPONSIBLE_CLASS_TEACHER, key: 'learning.by.classTeacher' },
  { value: YearReportResponsible.YEAR_REPORT_RESPONSIBLE_PEOPLE, key: 'learning.by.people' },
];

export const STARTS: Readonly<Partial<Record<YearReportStart, { title: I18nKey; text: I18nKey }>>> = {
  [YearReportStart.YEAR_REPORT_START_SENTENCES]: {
    title: 'learning.start.sentences',
    text: 'learning.start.sentences.text',
  },
  [YearReportStart.YEAR_REPORT_START_SUBJECTS]: {
    title: 'learning.start.subjects',
    text: 'learning.start.subjects.text',
  },
  [YearReportStart.YEAR_REPORT_START_RUNNING_TEXT]: {
    title: 'learning.start.running',
    text: 'learning.start.running.text',
  },
};

const STAGE_KEYS: readonly I18nKey[] = ['learning.stage.1', 'learning.stage.2', 'learning.stage.3', 'learning.stage.4'];

/** The school's name of a stage, or the one in the reader's language; `n` is its number, from 1. */
export function stageName(i18n: I18n, n: number, name = ''): string {
  const key = STAGE_KEYS[n - 1];
  return name || (key ? i18n.t(key) : '');
}

/** "Mittelstufe · Lernwil", "Mittelstufe · Alle Standorte": whom a template is for. */
export function scopeText(i18n: I18n, t: { levelName: string; siteName: string }): string {
  return `${t.levelName || i18n.t('learning.allLevels')} · ${t.siteName || i18n.t('learning.allSites')}`;
}

/** The sections that are not taken out, and the blocks of one. */
export function liveSections(t: YearReportTemplate): YearReportSection[] {
  return t.sections.filter((s) => !s.archived);
}
export function liveBlocks(s: YearReportSection): YearReportBlock[] {
  return s.blocks.filter((b) => !b.archived);
}

/** What is wrong with a text of a template, as the server says it: "unknown:{Vornahme}:{Vorname}". */
export function lineProblem(i18n: I18n, problem: string): string {
  const [what, found = '', nearest = '', sample = ''] = problem.split(':');
  switch (what) {
    case '':
      return '';
    case 'unknown':
      return i18n.t('learning.problem.unknown', { found, nearest });
    case 'third_form':
      return i18n.t('learning.problem.thirdForm', { forms: found.replace(/}$/, '/…}') });
    case 'first_word':
      // "first_word:{ihre/seine/Vornames}:Vorname:{ihre/seine/die}": the word, and a form that works.
      return i18n.t('learning.problem.firstWord', { word: nearest, sample });
    case 'opening_only':
      return i18n.t('learning.problem.openingOnly', { found });
    case 'brace':
      return i18n.t('learning.problem.brace');
    case 'empty':
      return i18n.t('learning.problem.empty');
    case 'too_long':
      return i18n.t('learning.problem.tooLong');
  }
  return i18n.t('learning.failed.save');
}

/** Why a text was not saved, next to its field; empty for a refusal that is shown another way (two people at once, no connection). */
export function problemText(i18n: I18n, refusal: Refusal): string {
  if (refusal.message.startsWith('text:')) return lineProblem(i18n, refusal.message.slice('text:'.length));
  const long = /^too_long:\d+:(\d+)$/.exec(refusal.message);
  if (long) return i18n.t('learning.draft.tooLong', { n: Number(long[1]) });
  if (refusal.message === 'sentence') return i18n.t('learning.sentence.exists');
  if (refusal.message === 'title' || refusal.message === 'name') return i18n.t('learning.problem.empty');
  return '';
}

/** "Satz aus einer Liste · 3 Sätze · Coach": what a block is, in the list of a template. */
export function blockMeta(i18n: I18n, b: YearReportBlock): string {
  const parts = [KIND_KEYS[b.kind] ? i18n.t(KIND_KEYS[b.kind]!) : ''];
  if (b.kind === YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SENTENCE) {
    const n = b.sentences.filter((s) => !s.archived).length;
    parts.push(i18n.t(n === 1 ? 'learning.sentences.one' : 'learning.sentences.other', { n }));
  }
  if (ofModules(b) && b.kind !== YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SELF_MODULES)
    parts.push(i18n.t('learning.by.teachers'));
  else if (b.responsible === YearReportResponsible.YEAR_REPORT_RESPONSIBLE_PEOPLE)
    parts.push(b.people.map((p) => p.name).join(', ') || i18n.t('learning.by.nobody'));
  else {
    const by = RESPONSIBLES.find((r) => r.value === b.responsible);
    if (by) parts.push(i18n.t(by.key));
  }
  if (b.optional) parts.push(i18n.t('learning.optional'));
  return parts.filter((p) => p !== '').join(' · ');
}

/** The text of a field as it stands. */
export function fieldText(f: YearReportField): string {
  return f.spans.map((s) => s.text).join('');
}

/** Whether somebody still has to do something about a field: write it, or look at its draft. */
export function isOpen(f: YearReportField): boolean {
  return (
    f.state === YearReportFieldState.YEAR_REPORT_FIELD_STATE_OPEN ||
    f.state === YearReportFieldState.YEAR_REPORT_FIELD_STATE_DRAFT
  );
}

/** How many parts of a field still wait: the text itself, and each feedback beside it that the coach did nothing with. */
export function openIn(f: YearReportField): number {
  const none = YearReportFeedbackMark.YEAR_REPORT_FEEDBACK_MARK_UNSPECIFIED;
  return (isOpen(f) ? 1 : 0) + f.feedback.filter((x) => x.mark === none).length;
}

/** A block of modules: it rests while the modules are switched off. */
export function ofModules(b: { kind: YearReportBlockKind }): boolean {
  return (
    b.kind === YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_MODULES ||
    b.kind === YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SELF_MODULES ||
    b.kind === YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_OFFERINGS
  );
}

const PARTS: Readonly<Partial<Record<YearReportFieldPart, I18nKey>>> = {
  [YearReportFieldPart.YEAR_REPORT_FIELD_PART_OPENING]: 'learning.part.opening',
  [YearReportFieldPart.YEAR_REPORT_FIELD_PART_GENERAL]: 'learning.part.general',
  [YearReportFieldPart.YEAR_REPORT_FIELD_PART_PERSONAL]: 'learning.part.personal',
};

/** "Theater Mittelstufe: Allgemeine Beschreibung"; a field that is the only one of its block has just the name. */
export function fieldName(i18n: I18n, f: Pick<YearReportField, 'key' | 'name'>): string {
  const part = PARTS[f.key?.part ?? YearReportFieldPart.YEAR_REPORT_FIELD_PART_UNSPECIFIED];
  return part ? i18n.t('learning.part.of', { name: f.name, part: i18n.t(part) }) : f.name;
}

/** The key of a field as text, for lists and element ids. */
export function keyText(k: YearReportField['key']): string {
  return [k?.blockId, k?.itemId, k?.part || ''].filter((x) => x).join('-');
}

/** Whether two keys name the same field. */
export function sameKey(a: YearReportField['key'], b: YearReportField['key']): boolean {
  return keyText(a) === keyText(b);
}

/** A paragraph of a report as it is printed. */
export interface Paragraph {
  readonly heading: string;
  readonly text: string;
}

export interface Part {
  readonly heading: string;
  readonly text: string;
  /** A chosen sentence: those that follow each other are one paragraph. */
  readonly sentence: boolean;
}

/** The paragraphs of a section: sentences that follow each other run on, everything else begins a new one; what is empty is left out. */
export function paragraphs(parts: readonly Part[]): Paragraph[] {
  const out: { heading: string; text: string; sentence: boolean }[] = [];
  for (const p of parts) {
    if (!p.text) continue;
    const last = out.at(-1);
    if (p.sentence && !p.heading && last?.sentence) last.text += ` ${p.text}`;
    else out.push({ ...p });
  }
  return out.map(({ heading, text }) => ({ heading, text }));
}

/** A tick, a choice or a number the server refused goes back to what is saved: the page's own value did not change, so nothing else sets it. */
export function untick(event: Event, saved: boolean): void {
  (event.target as HTMLInputElement).checked = saved;
}

/** "Nicole Kaufmann und Peter Kaufmann". */
export function namesText(i18n: I18n, names: readonly string[]): string {
  return new Intl.ListFormat(i18n.locale(), { type: 'conjunction' }).format(names);
}

/** Two names and how many more: "Marco Bieri, Laura Dubach und 4 weitere"; three names stand in full. */
export function andMore(i18n: I18n, names: readonly string[]): string {
  if (names.length <= 3) return namesText(i18n, names);
  return namesText(i18n, [...names.slice(0, 2), i18n.t('learning.more', { n: names.length - 2 })]);
}

/** "Jahresbericht 2026/27": a finished report in the list of a family. */
export function reportName(r: FamilyYearReport): string {
  return `${r.title} ${r.yearName}`;
}

/** "Fertig am 25.06.2027", or "Version 2, berichtigt am 01.07.2027". */
export function versionText(i18n: I18n, v: YearReportVersion): string {
  const date = numericDate(v.finishedOn);
  return v.version > 1
    ? i18n.t('learning.docs.corrected', { n: v.version, date })
    : i18n.t('learning.docs.finished', { date });
}
