import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import type {
  GetWeekPlanStartResponse,
  NewWeekPlanArea,
  OpenWeekPlanTask,
  WeekPlan,
  WeekPlanTask,
} from '../../../gen/schulkern/weekplans/v1/weekplans';
import type { I18nKey } from '../../core/i18n/i18n';
import { numericDate, parseDate } from '../../core/people/labels';

/** The limits of a plan (backend weekplans/save.go). */
export const MAX_AREAS = 12;
export const MAX_TASKS = 40;
export const MAX_STEPS = 20;
export const MAX_TEXT = 300;
export const MAX_COLUMNS = 4;
export const MAX_ROWS = 15;
const MAX_DAYS = 31;

export interface StepDraft {
  readonly key: number;
  readonly id: string;
  readonly text: string;
  readonly done: boolean;
}

export interface TaskDraft {
  readonly key: number;
  readonly id: string;
  readonly text: string;
  readonly important: boolean;
  readonly goal: string;
  readonly material: string;
  readonly link: string;
  readonly takenFrom: string;
  /** The picture, and the task it is read through; without one it is of the collection or her own. */
  readonly pictureId: string;
  readonly pictureTask: string;
  /** The headings of the table, and how many lines it has. */
  readonly columns: readonly string[];
  readonly rows: number;
  readonly steps: readonly StepDraft[];
}

export interface AreaDraft {
  readonly key: number;
  readonly id: string;
  readonly name: string;
  readonly tasks: readonly TaskDraft[];
}

export interface PlanDraft {
  readonly first: string;
  readonly last: string;
  readonly areas: readonly AreaDraft[];
  /** The open tasks of the plan before that she leaves out. */
  readonly leftOut: readonly string[];
}

let nextKey = 0;
const key = () => ++nextKey;

export const newStep = (text = ''): StepDraft => ({ key: key(), id: '', text, done: false });
export const newTask = (text = ''): TaskDraft => ({
  key: key(),
  id: '',
  text,
  important: false,
  goal: '',
  material: '',
  link: '',
  takenFrom: '',
  pictureId: '',
  pictureTask: '',
  columns: [],
  rows: 0,
  steps: [],
});
export const newArea = (name = '', tasks: readonly TaskDraft[] = []): AreaDraft => ({
  key: key(),
  id: '',
  name,
  tasks,
});

/** A task as the form holds it: `as` says whether it is the stored one, a copy without ticks, or one taken over from the plan before. */
export function taskDraft(t: WeekPlanTask, as: 'stored' | 'copy' | 'taken'): TaskDraft {
  return {
    key: key(),
    id: as === 'stored' ? t.id : '',
    text: t.text,
    important: t.important,
    goal: t.goal,
    material: t.material,
    link: t.link,
    takenFrom: as === 'taken' ? t.id : '',
    pictureId: t.pictureId,
    pictureTask: t.pictureId && t.id,
    columns: t.table?.columns ?? [],
    rows: t.table?.rows ?? 0,
    steps: t.steps.map((s) => ({
      key: key(),
      id: as === 'stored' ? s.id : '',
      text: s.text,
      done: as === 'taken' && s.done,
    })),
  };
}

const days = (first: LocalDate | undefined, last: LocalDate | undefined) => ({
  first: numericDate(first),
  last: numericDate(last),
});

/** The form of a plan that exists. */
export function draftOf(plan: WeekPlan, leftOut: readonly string[]): PlanDraft {
  const areas = plan.areas.map((a) => ({
    key: key(),
    id: a.id,
    name: a.name,
    tasks: a.tasks.filter((t) => !t.own).map((t) => taskDraft(t, 'stored')),
  }));
  return { ...days(plan.firstDay, plan.lastDay), areas, leftOut };
}

/** A new plan with the areas of the level's template. */
export function fromTemplate(start: GetWeekPlanStartResponse): PlanDraft {
  return { ...days(start.firstDay, start.lastDay), areas: start.areas.map((name) => newArea(name)), leftOut: [] };
}

/** A new plan like the one before: its areas with the tasks that were done, not ticked; what is open she decides about one by one. */
export function fromPrevious(start: GetWeekPlanStartResponse): PlanDraft {
  const areas = (start.previous?.areas ?? []).map((a) =>
    newArea(
      a.name,
      a.tasks.filter((t) => t.done && !t.own).map((t) => taskDraft(t, 'copy')),
    ),
  );
  return { ...days(start.firstDay, start.lastDay), areas, leftOut: [] };
}

const same = (a: string, b: string) => a.trim().toLowerCase() === b.trim().toLowerCase();

/** The draft with a task at the end of the area of the name, which is made when there is none. */
export function withTask(d: PlanDraft, area: string, task: TaskDraft): PlanDraft {
  const at = d.areas.findIndex((a) => same(a.name, area));
  const found = at >= 0 ? at : area ? -1 : 0;
  if (found < 0 || d.areas.length === 0) return { ...d, areas: [...d.areas, newArea(area, [task])] };
  return { ...d, areas: d.areas.map((a, i) => (i === found ? { ...a, tasks: [...a.tasks, task] } : a)) };
}

/** What a task says, without the keys of the form. */
const saysOfTask = (t: TaskDraft): string =>
  JSON.stringify({ ...t, key: 0, steps: t.steps.map((s) => ({ ...s, key: 0 })) });

/** The draft without the tasks taken over that are not open any more; one whose words she has changed stays, as a task of its own. */
export function withoutDecided(
  d: PlanDraft,
  before: readonly OpenWeekPlanTask[],
  now: readonly OpenWeekPlanTask[],
): PlanDraft {
  const open = new Set(now.map((o) => o.task!.id));
  const words = new Map(before.map((o) => [o.task!.id, saysOfTask(taskDraft(o.task!, 'taken'))]));
  const gone = (t: TaskDraft) => !!t.takenFrom && !open.has(t.takenFrom);
  const areas = d.areas.map((a) => ({
    ...a,
    tasks: a.tasks
      .filter((t) => !gone(t) || words.get(t.takenFrom) !== saysOfTask(t))
      .map((t) => (gone(t) ? { ...t, takenFrom: '' } : t)),
  }));
  return { ...d, areas };
}

/** An empty line says nothing; one with a detail needs its text. */
const empty = (t: TaskDraft) =>
  !t.id &&
  !t.text.trim() &&
  !t.goal.trim() &&
  !t.material.trim() &&
  !t.link.trim() &&
  !t.pictureId &&
  t.columns.length === 0 &&
  t.steps.every((s) => !s.text.trim());

const URL = /^https?:\/\/[^\s@/]+(\/\S*)?$/i;

export interface Wrong {
  days?: I18nKey;
  areas?: I18nKey;
  /** By the key of the area or task. */
  readonly at: ReadonlyMap<number, I18nKey>;
}

/** What is wrong with a typed plan; undefined when it can be saved. */
export function wrongIn(d: PlanDraft): Wrong | undefined {
  const at = new Map<number, I18nKey>();
  const out: Wrong = { at };
  const [first, last] = [parseDate(d.first), parseDate(d.last)];
  const day = (x: LocalDate) => Date.UTC(x.year, x.month - 1, x.day) / 86_400_000;
  if (!first || !last) out.days = 'weekplans.error.day';
  else if (day(last) < day(first)) out.days = 'weekplans.error.order';
  else if (day(last) - day(first) > MAX_DAYS) out.days = 'weekplans.error.long';
  if (d.areas.length === 0) out.areas = 'weekplans.error.noArea';
  d.areas.forEach((a, i) => {
    if (!a.name.trim()) at.set(a.key, 'weekplans.error.areaName');
    else if (d.areas.slice(0, i).some((b) => same(a.name, b.name))) at.set(a.key, 'weekplans.error.areaTwice');
    for (const t of a.tasks) {
      if (!empty(t) && !t.text.trim()) at.set(t.key, 'weekplans.error.text');
      else if (t.link.trim() && !URL.test(t.link.trim())) at.set(t.key, 'weekplans.error.link');
      else if (t.columns.some((c) => !c.trim())) at.set(t.key, 'weekplans.error.heading');
    }
  });
  return out.days || out.areas || at.size > 0 ? out : undefined;
}

/** The areas as the server takes them: without the lines that say nothing. */
export function areasOf(d: PlanDraft): NewWeekPlanArea[] {
  return d.areas.map((a) => ({
    id: a.id,
    name: a.name.trim(),
    tasks: a.tasks
      .filter((t) => !empty(t))
      .map((t) => ({
        id: t.id,
        text: t.text.trim(),
        important: t.important,
        goal: t.goal.trim(),
        material: t.material.trim(),
        link: t.link.trim(),
        takenFrom: t.takenFrom,
        pictureId: t.pictureId,
        table: t.columns.length > 0 ? { columns: t.columns.map((c) => c.trim()), rows: t.rows, cells: [] } : undefined,
        steps: t.steps.filter((s) => s.text.trim()).map((s) => ({ id: s.id, text: s.text.trim(), done: s.done })),
      })),
  }));
}

/** What a draft says, to compare it with the one that was opened. */
export const saysOf = (d: PlanDraft): string => JSON.stringify([d.first, d.last, d.leftOut, areasOf(d)]);

/** An item of a list one place up. */
export function up<T>(list: readonly T[], at: number): T[] {
  const out = [...list];
  if (at > 0) [out[at - 1], out[at]] = [out[at]!, out[at - 1]!];
  return out;
}
