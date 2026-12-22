import { SurveyQuestions, SurveySettings, SurveyText } from '../../../../gen/schulkern/epochs/v1/surveys';
import type { I18nKey } from '../../../core/i18n/i18n';
import { LANGUAGES, Language } from './surveys';

/** A text of the settings card: where it is stored, its label and its longest text (surveys.proto). */
export interface TextField {
  readonly name: 'offering' | 'surroundings' | 'scaleLow' | 'scaleHigh' | 'agreeLow' | 'agreeHigh';
  readonly label: I18nKey;
  readonly longest: number;
  /** What to say when no language has a text; without it the text may be empty (the question is not asked). */
  readonly missing?: I18nKey;
}

export const TEXTS: readonly TextField[] = [
  { name: 'offering', label: 'survey.set.offering', longest: 200, missing: 'survey.set.e.offering' },
  { name: 'surroundings', label: 'survey.set.surroundings', longest: 200 },
  { name: 'scaleLow', label: 'survey.set.low', longest: 40, missing: 'survey.set.e.scale' },
  { name: 'scaleHigh', label: 'survey.set.high', longest: 40, missing: 'survey.set.e.scale' },
  { name: 'agreeLow', label: 'survey.set.agreeLow', longest: 40, missing: 'survey.set.e.scale' },
  { name: 'agreeHigh', label: 'survey.set.agreeHigh', longest: 40, missing: 'survey.set.e.scale' },
];

/** A statement about the coach, and how many a survey has at most. */
export const STATEMENT = { longest: 200, missing: 'survey.set.e.statement' } as const;
export const MAX_STATEMENTS = 8;

export const LANGUAGE_KEY: Readonly<Record<Language, I18nKey>> = {
  de: 'survey.set.lang.de',
  fr: 'survey.set.lang.fr',
  it: 'survey.set.lang.it',
  en: 'survey.set.lang.en',
};

export const NO_TEXT: SurveyText = { de: '', fr: '', it: '', en: '' };

/** The settings with every text present, so the form can write into them. */
export function draftOf(s: SurveySettings | undefined): SurveySettings {
  const q = s?.questions;
  return {
    questions: {
      offering: { ...NO_TEXT, ...q?.offering },
      surroundings: { ...NO_TEXT, ...q?.surroundings },
      scaleLow: { ...NO_TEXT, ...q?.scaleLow },
      scaleHigh: { ...NO_TEXT, ...q?.scaleHigh },
      statements: (q?.statements ?? []).map((t) => ({ ...NO_TEXT, ...t })),
      agreeLow: { ...NO_TEXT, ...q?.agreeLow },
      agreeHigh: { ...NO_TEXT, ...q?.agreeHigh },
    },
    students: s?.students ?? true,
    guardians: s?.guardians ?? true,
    weeks: s?.weeks || 1,
    reminderDays: s?.reminderDays ?? 0,
    showMissing: s?.showMissing ?? true,
  };
}

/** What is wrong with a text: no language has one, or the one of a language is too long. */
export interface TextProblem {
  readonly kind: 'missing' | 'long';
  readonly language?: Language;
}

const letters = (t: string) => [...t.split(/\s+/).filter(Boolean).join(' ')].length;

export function textProblem(
  field: Pick<TextField, 'longest' | 'missing'>,
  text: SurveyText | undefined,
): TextProblem | undefined {
  const t = text ?? NO_TEXT;
  const long = LANGUAGES.find((l) => letters(t[l]) > field.longest);
  if (long) return { kind: 'long', language: long };
  return field.missing && LANGUAGES.every((l) => letters(t[l]) === 0) ? { kind: 'missing' } : undefined;
}

/** The languages in which a text is missing that another language has. */
export function missingLanguages(q: SurveyQuestions | undefined): Language[] {
  const texts = [...TEXTS.map(({ name }) => q?.[name] ?? NO_TEXT), ...(q?.statements ?? [])].filter((t) =>
    LANGUAGES.some((l) => letters(t[l]) > 0),
  );
  return LANGUAGES.filter((l) => texts.some((t) => letters(t[l]) === 0));
}
