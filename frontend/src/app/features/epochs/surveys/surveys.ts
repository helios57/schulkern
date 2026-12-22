import {
  MySurvey,
  OfferingAnswer,
  SurveyFormOffering,
  SurveyKind,
  SurveyScore,
  SurveyState,
  SurveyText,
} from '../../../../gen/schulkern/epochs/v1/surveys';
import type { I18nKey, Locale } from '../../../core/i18n/i18n';

/** The longest comment of an answer, as the server takes it (surveys.proto). */
export const MAX_COMMENT = 500;
/** The ratings, from the best to the worst, as the results list them. */
export const STARS = [5, 4, 3, 2, 1] as const;

export const KIND_KEY: Readonly<Record<SurveyKind, I18nKey>> = {
  [SurveyKind.SURVEY_KIND_UNSPECIFIED]: 'survey.title',
  [SurveyKind.UNRECOGNIZED]: 'survey.title',
  [SurveyKind.SURVEY_KIND_OFFERING]: 'survey.kind.offering',
  [SurveyKind.SURVEY_KIND_COACH]: 'survey.kind.coach',
};

export const STATE_KEY: Readonly<Record<SurveyState, I18nKey>> = {
  [SurveyState.SURVEY_STATE_UNSPECIFIED]: 'survey.state.planned',
  [SurveyState.UNRECOGNIZED]: 'survey.state.planned',
  [SurveyState.SURVEY_STATE_PLANNED]: 'survey.state.planned',
  [SurveyState.SURVEY_STATE_OPEN]: 'survey.state.open',
  [SurveyState.SURVEY_STATE_CLOSED]: 'survey.state.closed',
};

/** The languages of a text of the school, in the order that decides what a missing one shows. */
export const LANGUAGES = ['de', 'fr', 'it', 'en'] as const;
export type Language = (typeof LANGUAGES)[number];

/** A text of the school in the language of the reader, else in the first language that has one. */
export function textIn(text: SurveyText | undefined, locale: Locale): string {
  if (!text) return '';
  const own = text[locale.slice(0, 2) as Language];
  return own || LANGUAGES.map((l) => text[l]).find((t) => t) || '';
}

/** "4,5", "4,0", "4,25" ("4.5" in English): hundredths with one decimal or two. */
export function averageText(hundredths: number, locale: Locale): string {
  const text = (hundredths / 100).toFixed(2).replace(/0$/, '');
  return locale === 'en' ? text : text.replace('.', ',');
}

/** How many gave a rating, and how much of the bar that is. */
export function starRows(score: SurveyScore | undefined): { star: number; n: number; share: number }[] {
  const most = Math.max(1, ...(score?.distribution ?? []));
  return STARS.map((star) => {
    const n = score?.distribution[star - 1] ?? 0;
    return { star, n, share: Math.round((n / most) * 100) };
  });
}

/** What somebody typed about one offering; rating 0 is left open. */
export interface Draft {
  readonly rating: number;
  readonly comment: string;
}

export const EMPTY: Draft = { rating: 0, comment: '' };

/** The characters of a text as the server counts them, without the spaces at its ends. */
export function length(text: string): number {
  return [...text.replaceAll('\r\n', '\n').trim()].length;
}

/** Why a comment cannot be sent: it needs a rating. */
export function commentError(d: Draft): 'rate' | undefined {
  return d.rating === 0 && length(d.comment) > 0 ? 'rate' : undefined;
}

/** The rated offerings as they are sent: only those the form still shows. */
export function answersOf(
  offerings: readonly SurveyFormOffering[],
  drafts: ReadonlyMap<string, Draft>,
): OfferingAnswer[] {
  return offerings.flatMap(({ offeringId }) => {
    const d = drafts.get(offeringId) ?? EMPTY;
    return d.rating > 0 ? [{ offeringId, rating: d.rating, comment: d.comment.trim() }] : [];
  });
}

/** The surveys that still wait for an answer of the reader. */
export function openOnes(list: readonly MySurvey[]): MySurvey[] {
  return list.filter((s) => !s.answered);
}
