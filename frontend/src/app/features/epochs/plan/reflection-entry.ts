import type { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import type { PlanReflections, ReflectionWeek } from '../../../../gen/schulkern/epochs/v1/completions';
import {
  ReflectionCatalog,
  type ReflectionItem,
  type ReflectionModule,
  Satisfaction,
} from '../../../../gen/schulkern/epochs/v1/reflections';
import type { I18n, I18nKey } from '../../../core/i18n/i18n';
import { formatWs } from '../../../core/settings/bands';
import { weekKey } from './plan-notes';

/** The longest answer to a question of the epoch reflection. */
export const MAX_ANSWER = 2000;

/** The four levels of the first part, in their order. */
export const LEVELS: readonly { level: Satisfaction; key: I18nKey }[] = [
  { level: Satisfaction.SATISFACTION_VERY, key: 'reflection.level.1' },
  { level: Satisfaction.SATISFACTION_SATISFIED, key: 'reflection.level.2' },
  { level: Satisfaction.SATISFACTION_LITTLE, key: 'reflection.level.3' },
  { level: Satisfaction.SATISFACTION_NOT, key: 'reflection.level.4' },
];

/** The built-in statements, answers and questions: the key the server stores and its text. */
const BUILT_IN: Readonly<Record<string, I18nKey>> = {
  'scale.1': 'reflection.scale.1',
  'scale.2': 'reflection.scale.2',
  'scale.3': 'reflection.scale.3',
  'scale.4': 'reflection.scale.4',
  'statement.1': 'reflection.statement.1',
  'statement.2': 'reflection.statement.2',
  'statement.3': 'reflection.statement.3',
  'statement.4': 'reflection.statement.4',
  'statement.5': 'reflection.statement.5',
  'statement.6': 'reflection.statement.6',
  'statement.7': 'reflection.statement.7',
  'statement.8': 'reflection.statement.8',
  'statement.9': 'reflection.statement.9',
  'statement.10': 'reflection.statement.10',
  'statement.11': 'reflection.statement.11',
  'statement.12': 'reflection.statement.12',
  'statement.13': 'reflection.statement.13',
  'statement.14': 'reflection.statement.14',
  'statement.15': 'reflection.statement.15',
  'statement.16': 'reflection.statement.16',
  'question.1': 'reflection.question.1',
  'question.2': 'reflection.question.2',
  'question.3': 'reflection.question.3',
  'question.4': 'reflection.question.4',
  'question.5': 'reflection.question.5',
  'question.6': 'reflection.question.6',
};

/** An entry of the school's questions as the reader sees it: a built-in text in her language, or the school's own as written. */
export function itemText(i18n: I18n, item: ReflectionItem): string {
  const builtIn = BUILT_IN[item.key];
  return builtIn ? i18n.t(builtIn) : item.text;
}

/** The version of the questions with the ID; an empty one for none. */
export function catalogOf(r: PlanReflections | undefined, id: string): ReflectionCatalog {
  return r?.catalogs.find((c) => c.catalogId === id) ?? ReflectionCatalog.fromPartial({});
}

/** "1,5", and "–" for a module without weekly hours (study time). */
export function moduleWs(m: ReflectionModule, locale: string): string {
  return m.workloadTenths === undefined ? '–' : formatWs(m.workloadTenths, locale);
}

/** What names a question wherever it stands: its built-in key or the school's text. */
export function itemId(item: ReflectionItem): string {
  return item.key || item.text;
}

/** An answer that was not saved, as the page says it: what was asked and what was answered. */
export interface Lost {
  readonly asked: string;
  readonly answer: string;
}

/** Answers given on the screen and not saved yet, of one week or of the epoch reflection. */
export interface Patch {
  /** The state the answers were given to: it names the modules, statements and questions. */
  readonly source: PlanReflections;
  readonly epochId: string;
  /** The version of the questions that was on the screen. */
  readonly catalogId: string;
  /** Unset for the epoch reflection. */
  readonly weekStart?: LocalDate;
  /** By the ID of the module. */
  readonly modules: Readonly<Record<string, Satisfaction>>;
  /** By the position of the statement, from 1. */
  readonly statements: Readonly<Record<number, number>>;
  /** By the position of the question, from 1. */
  readonly texts: Readonly<Record<number, string>>;
}

/** The week with the answers that wait for their save. */
export function patchedWeek(
  w: ReflectionWeek,
  modules: readonly ReflectionModule[],
  p: Patch | undefined,
): ReflectionWeek {
  if (!p) return w;
  return {
    ...w,
    moduleLevels: modules.map((m, i) => p.modules[m.id] ?? w.moduleLevels[i] ?? Satisfaction.SATISFACTION_UNSPECIFIED),
    statements: w.statements.map((a, i) => p.statements[i + 1] ?? a),
  };
}

/** Whether nothing is left to save. */
export function isEmpty(p: Patch): boolean {
  return [p.modules, p.statements, p.texts].every((part) => Object.keys(part).length === 0);
}

/**
 * Takes the refused answers out of a patch: with `module_gone` the levels of the modules that `now` no longer lists, with
 * `catalog_changed` the answers to statements and questions, with any other reason every one. The rest stays to be saved.
 */
export function withoutRefused(
  i18n: I18n,
  p: Patch,
  reason: string,
  now: PlanReflections | undefined,
): { left: Patch; lost: Lost[] } {
  const listed = Object.keys(p.modules).filter((id) => now?.modules.some((m) => m.id === id));
  // The refusal does not say which module: the ones that are not listed. When all are listed (one just came back) none is kept, so a
  // refused save never runs again unchanged.
  const stay = reason === 'module_gone' && listed.length < Object.keys(p.modules).length ? listed : [];
  const modules = reason === 'catalog_changed' ? p.modules : Object.fromEntries(stay.map((id) => [id, p.modules[id]!]));
  const texts = reason === 'module_gone';
  const left: Patch = { ...p, modules, statements: texts ? p.statements : {}, texts: texts ? p.texts : {} };
  const catalog = catalogOf(p.source, p.catalogId);
  const asked = (item: ReflectionItem | undefined) => (item ? itemText(i18n, item) : '');
  const none = i18n.t('reflection.none');
  const lost: Lost[] = [
    ...Object.entries(p.modules)
      .filter(([id]) => !(id in left.modules))
      .map(([id, level]) => ({
        asked: p.source.modules.find((m) => m.id === id)?.title ?? '',
        answer: i18n.t(LEVELS.find((l) => l.level === level)?.key ?? 'reflection.none'),
      })),
    ...Object.entries(left.statements === p.statements ? {} : p.statements).map(([n, a]) => ({
      asked: asked(catalog.statements[Number(n) - 1]),
      answer: asked(catalog.scale[a - 1]) || none,
    })),
    ...Object.entries(left.texts === p.texts ? {} : p.texts).map(([n, text]) => ({
      asked: asked(catalog.questions[Number(n) - 1]),
      answer: text.trim() || none,
    })),
  ];
  return { left, lost };
}

/** The key of a patch: the epoch and the Monday, or `epoch`. */
export function patchKey(epochId: string, weekStart: LocalDate | undefined): string {
  return `${epochId}/${weekKey(weekStart)}`;
}
