import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import type { WeekPlanTable } from '../../../gen/schulkern/weekplans/v1/weekplans';
import { I18n } from '../../core/i18n/i18n';
import { Leave } from '../../core/leave';
import { value } from '../../core/people/labels';
import { WeekPlansApi } from './weekplans.api';

interface Typed {
  readonly text: string;
  readonly state: 'typed' | 'saving' | 'saved' | 'failed';
}

/**
 * The small table of a task (board WeekTaskPlan; REQ-CUST-ACAD-097; UJ-15.S92): each cell is saved when it is left. What is typed stays until the answer of
 * the server has it, so a live change takes no word away, and a cell that was not saved says so and keeps its words.
 */
@Component({
  selector: 'sk-week-table',
  template: `
    <div class="sk-wp-scroll">
      <table class="sk-wp-table" [attr.aria-label]="i18n.t('weekplans.table.of', { task: label() })">
        <thead>
          <tr>
            @for (c of table().columns; track $index) {
              <th scope="col">{{ c }}</th>
            }
          </tr>
        </thead>
        <tbody>
          @for (line of lines(); track $index) {
            <tr>
              @for (cell of line; track cell.at) {
                <td>
                  @if (canFill()) {
                    <input
                      class="sk-input"
                      type="text"
                      autocomplete="off"
                      maxlength="100"
                      [attr.aria-label]="i18n.t('weekplans.table.cell', { column: cell.column, n: cell.line })"
                      [attr.aria-invalid]="cell.failed ? 'true' : null"
                      [value]="cell.text"
                      (input)="type(cell.at, value($event))"
                      (change)="save(cell.at)"
                      data-e2e="weekplan.cell"
                    />
                  } @else {
                    <span class="sk-wp-text" data-e2e="weekplan.cell">{{ cell.text }}</span>
                  }
                </td>
              }
            </tr>
          }
        </tbody>
      </table>
    </div>
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="weekplan.cell.failed">{{ i18n.t('weekplans.error.save') }}</p>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WeekTable {
  readonly task = input.required<string>();
  readonly label = input.required<string>();
  readonly table = input.required<WeekPlanTable>();
  readonly canFill = input(false);
  readonly saved = output<void>();
  protected readonly i18n = inject(I18n);
  private readonly api = inject(WeekPlansApi);
  protected readonly value = value;
  private readonly typed = signal<ReadonlyMap<number, Typed>>(new Map());
  protected readonly failed = computed(() => [...this.typed().values()].some((t) => t.state === 'failed'));
  protected readonly lines = computed(() => {
    const { columns, rows, cells } = this.table();
    return Array.from({ length: rows }, (_, line) =>
      columns.map((column, i) => {
        const at = line * columns.length + i;
        const typed = this.typed().get(at);
        return { at, column, line: line + 1, text: typed?.text ?? cells[at] ?? '', failed: typed?.state === 'failed' };
      }),
    );
  });

  constructor() {
    // The server's words take over where they are what was saved, or where nothing is under way.
    effect(() => {
      const { cells } = this.table();
      untracked(() => {
        const left = [...this.typed()].filter(
          ([at, t]) => t.state !== 'saved' && !(t.state === 'saving' && cells[at] === t.text),
        );
        if (left.length < this.typed().size) this.typed.set(new Map(left));
      });
    });
    inject(Leave).watch({
      dirty: () => [...this.typed().values()].some((t) => t.state === 'typed' || t.state === 'failed'),
      discard: () => this.typed.set(new Map()),
    });
  }

  private put(at: number, text: string, state: Typed['state']): void {
    this.typed.update((m) => new Map(m).set(at, { text, state }));
  }

  protected type(at: number, text: string): void {
    this.put(at, text, 'typed');
  }

  protected async save(at: number): Promise<void> {
    const text = this.typed().get(at)?.text;
    if (text === undefined) return;
    this.put(at, text, 'saving');
    const n = this.table().columns.length;
    // Only what is still the same: a word typed meanwhile waits for its own save.
    const end = (state: Typed['state']) => this.typed().get(at)?.text === text && this.put(at, text, state);
    try {
      await this.api.fill(this.task(), Math.floor(at / n) + 1, (at % n) + 1, text);
      end('saved');
      this.saved.emit();
    } catch (error) {
      console.warn('the cell was not saved', error);
      end('failed');
    }
  }
}
