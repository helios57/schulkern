import { Injectable, computed, inject, signal } from '@angular/core';
import type { WeekPlan, WeekPlanTable, WeekPlanTask } from '../../../gen/schulkern/weekplans/v1/weekplans';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { WeekPlansApi } from './weekplans.api';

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
  readonly state: 'typed' | 'saving' | 'saved' | 'failed';
  /** The save failed on its way, so it is sent again once the connection is back; a refusal waits for her. */
  readonly again: boolean;
}

const keyOf = (c: CellAt) => `${c.task} ${c.line} ${c.position}`;

/** What stands in a cell of a table; undefined for one the table does not have. */
export function cellOf(table: WeekPlanTable | undefined, line: number, position: number): string | undefined {
  if (!table || line > table.rows || position > table.columns.length) return undefined;
  return table.cells[(line - 1) * table.columns.length + position - 1] ?? '';
}

/** What a refusal of the server is: the same save would be refused again. */
const REFUSED = [
  GrpcStatus.INVALID_ARGUMENT,
  GrpcStatus.NOT_FOUND,
  GrpcStatus.PERMISSION_DENIED,
  GrpcStatus.FAILED_PRECONDITION,
];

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

  readonly dirty = computed(() => [...this.typed().values()].some((t) => t.state === 'typed' || t.state === 'failed'));

  private readonly has = (c: CellAt) => this.canFill() && this.stored(c) !== undefined;

  /** The words without a field: the plan does not have the cell any more, or she may not fill it in any more. */
  readonly homeless = computed(() =>
    [...this.typed().values()].filter((t) => (t.state === 'typed' || t.state === 'failed') && !this.has(t)),
  );

  at(cell: CellAt): Typed | undefined {
    return this.typed().get(keyOf(cell));
  }

  failedIn(task: string): boolean {
    return [...this.typed().values()].some((t) => t.task === task && t.state === 'failed' && this.has(t));
  }

  /** The plan was read: the words of the server take over where they have what was saved. */
  read(plan: WeekPlan | undefined, canFill: boolean): void {
    const tasks = [...(plan?.areas ?? []).flatMap((a) => a.tasks), ...(plan?.loose ?? [])];
    this.tasks.set(new Map(tasks.map((t) => [t.id, t])));
    this.canFill.set(canFill);
    const there = (t: Typed) => t.state === 'failed' && this.stored(t) === t.text; // it was saved, only the answer was lost
    this.typed.update((all) => new Map([...all].filter(([, t]) => t.state !== 'saved' && !there(t))));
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
    this.put({ ...cell, label, text, base, state: 'typed', again: false });
  }

  private put(t: Typed): void {
    this.typed.update((all) => new Map(all).set(keyOf(t), t));
  }

  /** Saves a cell she leaves, when there is something the server does not have. */
  async save(cell: CellAt): Promise<void> {
    const t = this.at(cell);
    if (!t || (t.state !== 'typed' && t.state !== 'failed') || !this.has(cell)) return;
    this.put({ ...t, state: 'saving' });
    // Only what is still the same: a word typed meanwhile waits for its own save.
    const end = (change: Partial<Typed>) => {
      const now = this.at(cell);
      if (now?.state === 'saving' && now.text === t.text) this.put({ ...now, ...change });
      else if (now && change.state === 'saved') this.put({ ...now, base: t.text });
    };
    try {
      await this.api.fill(t.task, t.line, t.position, t.text);
      end({ state: 'saved' });
      this.after();
    } catch (error) {
      console.warn('the cell was not saved', error);
      end({ state: 'failed', again: !(error instanceof GrpcError && REFUSED.includes(error.code)) });
    }
  }

  /** A cell somebody else filled in meanwhile is not written over by itself: it keeps saying that her words are not saved, and she decides. */
  private retry(): void {
    for (const t of this.typed().values()) {
      if (t.state === 'failed' && t.again && this.stored(t) === t.base) void this.save(t);
    }
  }

  forget(cells: readonly CellAt[] = [...this.typed().values()]): void {
    const gone = new Set(cells.map(keyOf));
    this.typed.update((all) => new Map([...all].filter(([key]) => !gone.has(key))));
  }
}
