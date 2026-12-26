import { Injectable, computed, inject, signal } from '@angular/core';
import type { WeekPlan, WeekPlanTable, WeekPlanTask } from '../../../gen/schulkern/weekplans/v1/weekplans';
import { WeekPlansApi, answered, reasonOf } from './weekplans.api';

/** A cell by its task, its line and its column, both from 1 on: it stays the same cell when the table gets wider or longer. */
export interface CellAt {
  readonly task: string;
  readonly line: number;
  readonly position: number;
}

interface Typed extends CellAt {
  readonly label: string;
  readonly text: string;
  /** What the server had in the cell when she began to type. */
  readonly base: string;
  /** stale: somebody else filled in the cell meanwhile, and the server did not write over it. */
  readonly state: 'typed' | 'saving' | 'saved' | 'failed' | 'stale';
  /** The save failed on its way, so it is sent again once the connection is back; a refusal waits for her. */
  readonly again: boolean;
  /** What she sent without getting an answer: it may stand in the cell, and then it is hers. */
  readonly unanswered: readonly string[];
}

const keyOf = (c: CellAt) => `${c.task} ${c.line} ${c.position}`;

/** What stands in a cell of a table; undefined for one the table does not have. */
export function cellOf(table: WeekPlanTable | undefined, line: number, position: number): string | undefined {
  if (!table || line > table.rows || position > table.columns.length) return undefined;
  return table.cells[(line - 1) * table.columns.length + position - 1] ?? '';
}

/**
 * What is typed into the tables of a week plan and is not on the server yet (REQ-CUST-ACAD-097). It belongs to the page, not to a table: when the coach
 * removes a line, a column, the table or the task meanwhile, the words stay in sight to be copied.
 */
@Injectable()
export class TableDrafts {
  private readonly api = inject(WeekPlansApi);
  private readonly typed = signal<ReadonlyMap<string, Typed>>(new Map());
  private readonly tasks = signal<ReadonlyMap<string, WeekPlanTask>>(new Map());
  private readonly canFill = signal(false);
  /** Reads the plan again after a save. */
  after: () => unknown = () => undefined;

  /** The saves that are under way, the last one of each cell. */
  private readonly running = new Map<string, Promise<void>>();

  /** Everything the server has not answered yet counts, also what is on its way: on a dead connection it would be lost. */
  readonly dirty = computed(() => [...this.typed().values()].some((t) => t.state !== 'saved'));

  /** The answers to come, when everything she typed is on its way. */
  settles(): Promise<boolean> | undefined {
    if ([...this.typed().values()].some((t) => t.state !== 'saved' && t.state !== 'saving')) return undefined;
    return Promise.all(this.running.values()).then(() => !this.dirty());
  }

  private readonly has = (c: CellAt) => this.canFill() && this.stored(c) !== undefined;

  /** The words without a field: the plan does not have the cell any more, or she may not fill it in any more. */
  readonly homeless = computed(() =>
    [...this.typed().values()].filter((t) => t.state !== 'saving' && t.state !== 'saved' && !this.has(t)),
  );

  at(cell: CellAt): Typed | undefined {
    return this.typed().get(keyOf(cell));
  }

  failedIn(task: string): boolean {
    return [...this.typed().values()].some(
      (t) => t.task === task && this.has(t) && (t.state === 'failed' || (t.state === 'stale' && this.same(t))),
    );
  }

  /** The cell says what it said when she began to type. */
  private same(t: Typed): boolean {
    return this.stored(t) === t.base;
  }

  /** The cells of a task where somebody else wrote meanwhile, each with the other word: she decides which one stays. */
  conflictsIn(task: string): (Typed & { other: string })[] {
    return [...this.typed().values()]
      .filter((t) => t.task === task && t.state === 'stale' && this.has(t) && !this.same(t))
      .map((t) => ({ ...t, other: this.stored(t)! }));
  }

  /** Her word goes over the one she sees beside it. */
  keep(t: Typed & { other: string }): Promise<void> {
    this.put({ ...t, base: t.other, state: 'typed' });
    return this.save(t);
  }

  /** The plan was read: the words of the server take over where they have what was saved. */
  read(plan: WeekPlan | undefined, canFill: boolean): void {
    const tasks = [...(plan?.areas ?? []).flatMap((a) => a.tasks), ...(plan?.loose ?? [])];
    this.tasks.set(new Map(tasks.map((t) => [t.id, t])));
    this.canFill.set(canFill);
    // It was saved, only the answer was lost; or both wrote the same.
    const there = (t: Typed) => (t.state === 'failed' || t.state === 'stale') && this.stored(t) === t.text;
    const own: Typed[] = [];
    const again = (t: Typed): Typed => {
      const stands = this.stored(t);
      if (stands !== undefined && t.unanswered.includes(stands)) {
        // A save of hers got through, only its answer was lost: what she typed since goes over it.
        const next: Typed = { ...t, base: stands, unanswered: [], state: t.state === 'stale' ? 'typed' : t.state };
        if (t.state === 'stale') own.push(next);
        return next;
      }
      // The other word was taken back: hers can be saved like any other.
      return t.state === 'stale' && this.same(t) ? { ...t, state: 'failed', again: true } : t;
    };
    const left = [...this.typed()].filter(([, t]) => t.state !== 'saved' && !there(t));
    this.typed.set(new Map(left.map(([key, t]) => [key, again(t)])));
    own.forEach((t) => void this.save(t));
    if (this.back) this.retry();
    this.back = false;
  }

  private back = false;
  /** The connection is there again: with the next reading of the plan what failed on its way is sent once more. */
  connected(): void {
    this.back = true;
  }

  private stored(c: CellAt): string | undefined {
    return cellOf(this.tasks().get(c.task)?.table, c.line, c.position);
  }

  type(cell: CellAt, label: string, text: string): void {
    const before = this.at(cell);
    const base = before?.base ?? this.stored(cell) ?? '';
    this.put({ ...cell, label, text, base, state: 'typed', again: false, unanswered: before?.unanswered ?? [] });
  }

  private put(t: Typed): void {
    this.typed.update((all) => new Map(all).set(keyOf(t), t));
  }

  /** Saves a cell, when there is something the server does not have: the one way for a cell she leaves, a new connection and her decision. */
  async save(cell: CellAt): Promise<void> {
    const t = this.at(cell);
    if (!t || (t.state !== 'typed' && t.state !== 'failed') || !this.has(cell)) return;
    this.put({ ...t, state: 'saving' });
    const key = keyOf(cell);
    // One after the other: the next save is based on what the one before wrote.
    const run = (this.running.get(key) ?? Promise.resolve()).then(() => this.send(cell));
    this.running.set(key, run);
    await run;
    if (this.running.get(key) === run) this.running.delete(key);
  }

  /** The server compares what stood in the cell when she began to type, so nobody's word is written over. */
  private async send(cell: CellAt): Promise<void> {
    const t = this.at(cell);
    if (t?.state !== 'saving') return;
    // Only what is still the same: a word typed meanwhile waits for its own save.
    const end = (change: Partial<Typed>) => {
      const now = this.at(cell);
      if (!now) return;
      const facts: Partial<Typed> =
        change.state === 'saved'
          ? { base: t.text, unanswered: [] }
          : change.again
            ? { unanswered: [...now.unanswered, t.text] }
            : {};
      this.put({ ...now, ...(now.state === 'saving' && now.text === t.text ? change : {}), ...facts });
    };
    try {
      await this.api.fill(t.task, t.line, t.position, t.base, t.text);
      end({ state: 'saved' });
      this.after();
    } catch (error) {
      console.warn('the cell was not saved', error);
      if (reasonOf(error) === 'stale') {
        end({ state: 'stale' });
        this.after(); // the other word
      } else end({ state: 'failed', again: !answered(error) });
    }
  }

  private retry(): void {
    for (const t of this.typed().values()) if (t.state === 'failed' && t.again) void this.save(t);
  }

  forget(cells: readonly CellAt[] = [...this.typed().values()]): void {
    const gone = new Set(cells.map(keyOf));
    this.typed.update((all) => new Map([...all].filter(([key]) => !gone.has(key))));
  }
}
