import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import type { WeekPlanTable } from '../../../gen/schulkern/weekplans/v1/weekplans';
import { I18n } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { CellAt, TableDrafts, cellOf } from './table-drafts';

/**
 * The small table of a task (board WeekTaskPlan; REQ-CUST-ACAD-097; UJ-15.S92): each cell is saved when it is left. What is typed stays until the answer of
 * the server has it, so a live change takes no word away, and a cell that was not saved says so and is saved when it is left again. Where somebody else
 * filled in the cell meanwhile, both words stand below and she decides (TableDrafts).
 */
@Component({
  selector: 'sk-week-table',
  imports: [Button],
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
              @for (cell of line; track cell.position) {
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
                      (input)="drafts.type(cell, label(), value($event))"
                      (blur)="drafts.save(cell)"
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
    @if (drafts.failedIn(task())) {
      <p class="sk-error sk-m0" role="alert" data-e2e="weekplan.cell.failed">{{ i18n.t('weekplans.table.failed') }}</p>
    }
    @for (c of drafts.conflictsIn(task()); track c.line + ' ' + c.position) {
      <div class="sk-banner" role="alert" data-e2e="weekplan.cell.conflict">
        <div class="sk-grow sk-min0 sk-vstack sk-vstack--tight">
          <p class="sk-m0 sk-strong">
            {{ i18n.t('weekplans.table.conflict', { cell: nameOf(c) }) }}
          </p>
          <p class="sk-m0 sk-wrap-anywhere" data-e2e="weekplan.cell.other">
            {{
              c.other
                ? i18n.t('weekplans.table.conflict.other', { text: c.other })
                : i18n.t('weekplans.table.conflict.empty')
            }}
          </p>
          <p class="sk-m0 sk-wrap-anywhere" data-e2e="weekplan.cell.mine">
            {{ i18n.t('weekplans.table.conflict.mine', { text: c.text }) }}
          </p>
          <div class="sk-actions">
            <button skButton (click)="drafts.forget([c])" data-e2e="weekplan.cell.take">
              {{ i18n.t('weekplans.table.conflict.take') }}
            </button>
            <button skButton variant="primary" (click)="drafts.keep(c)" data-e2e="weekplan.cell.keep">
              {{ i18n.t('weekplans.table.conflict.keep') }}
            </button>
          </div>
        </div>
      </div>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WeekTable {
  readonly task = input.required<string>();
  readonly label = input.required<string>();
  readonly table = input.required<WeekPlanTable>();
  readonly canFill = input(false);
  protected readonly i18n = inject(I18n);
  protected readonly drafts = inject(TableDrafts);
  protected readonly value = value;
  protected nameOf(c: CellAt): string {
    return this.i18n.t('weekplans.table.cell', { column: this.table().columns[c.position - 1] ?? '', n: c.line });
  }
  protected readonly lines = computed(() =>
    Array.from({ length: this.table().rows }, (_, i) =>
      this.table().columns.map((column, k) => {
        const cell = { task: this.task(), line: i + 1, position: k + 1 };
        const typed = this.canFill() ? this.drafts.at(cell) : undefined;
        const text = typed?.text ?? cellOf(this.table(), cell.line, cell.position) ?? '';
        return { ...cell, column, text, failed: typed?.state === 'failed' || typed?.state === 'stale' };
      }),
    ),
  );
}
