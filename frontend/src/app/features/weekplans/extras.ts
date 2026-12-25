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
import type { WeekPlanOption } from '../../../gen/schulkern/weekplans/v1/weekplans';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { MAX_COLUMNS, MAX_ROWS, TaskDraft } from './draft';
import { WeekPicture } from './picture';
import { WeekPlansApi, pictureProblem } from './weekplans.api';

/** What the picture and the table of a task in the form are. */
export type Extras = Pick<TaskDraft, 'pictureId' | 'pictureTask' | 'columns' | 'rows'>;

/** The picture and the small table of a task in the form of a plan (board WeekTaskForm; REQ-CUST-ACAD-096; UJ-16.S108). */
@Component({
  selector: 'sk-week-extras',
  imports: [Button, Field, Icon, Input, WeekPicture],
  template: `
    <div class="sk-wp-extra">
      <span class="sk-label">{{ i18n.t('weekplans.picture') }}</span>
      @if (task().pictureId; as id) {
        <sk-week-picture
          [picture]="id"
          [task]="task().pictureTask"
          [label]="i18n.t('weekplans.picture.of', { task: task().text })"
        />
        <button
          skButton
          variant="ghost"
          class="sk-self-start"
          (click)="changed.emit({ pictureId: '', pictureTask: '' })"
          data-e2e="planform.picture.remove"
        >
          <sk-icon name="trash" />{{ i18n.t('weekplans.picture.remove') }}
        </button>
      } @else {
        <p class="sk-help sk-m0" data-e2e="planform.picture.rule">{{ i18n.t('weekplans.picture.rule') }}</p>
        <label class="sk-btn sk-self-start">
          <input
            type="file"
            class="sk-vh"
            accept="image/*"
            [disabled]="busy()"
            (change)="upload($event)"
            data-e2e="planform.picture.upload"
          />
          <sk-icon name="plus" />{{ i18n.t(busy() ? 'weekplans.picture.uploading' : 'weekplans.picture.upload') }}
        </label>
        @if (collection().length > 0) {
          <sk-field [label]="i18n.t('weekplans.picture.collection')">
            <select
              skInput
              (change)="changed.emit({ pictureId: value($event), pictureTask: '' })"
              data-e2e="planform.picture.pick"
            >
              <option value="" selected>{{ i18n.t('weekplans.picture.choose') }}</option>
              @for (p of collection(); track p.id) {
                <option [value]="p.id">{{ p.name }}</option>
              }
            </select>
          </sk-field>
        }
      }
      @if (problem(); as key) {
        <p class="sk-error sk-m0" role="alert" data-e2e="planform.picture.failed">{{ i18n.t(key) }}</p>
      }
    </div>
    <div class="sk-wp-extra">
      <span class="sk-label">{{ i18n.t('weekplans.table') }}</span>
      @if (task().columns.length > 0) {
        <p class="sk-help sk-m0">{{ i18n.t('weekplans.table.help') }}</p>
        @for (c of task().columns; track $index) {
          <div class="sk-wp-edit">
            <input
              class="sk-input"
              type="text"
              autocomplete="off"
              maxlength="40"
              [attr.aria-label]="i18n.t('weekplans.table.column', { n: $index + 1 })"
              [value]="c"
              (input)="heading($index, value($event))"
              data-e2e="planform.table.column"
            />
            @if ($last && !$first) {
              <button
                skButton
                variant="ghost"
                class="sk-btn--icon"
                [attr.aria-label]="
                  i18n.t('weekplans.drop', { name: i18n.t('weekplans.table.column', { n: $index + 1 }) })
                "
                (click)="changed.emit({ columns: task().columns.slice(0, -1) })"
                data-e2e="planform.table.column.remove"
              >
                <sk-icon name="trash" />
              </button>
            }
          </div>
        }
        <div class="sk-actions">
          <button
            skButton
            variant="ghost"
            [disabled]="task().columns.length >= maxColumns"
            (click)="changed.emit({ columns: [...task().columns, ''] })"
            data-e2e="planform.table.column.add"
          >
            <sk-icon name="plus" />{{ i18n.t('weekplans.table.column.add') }}
          </button>
        </div>
        <sk-field [label]="i18n.t('weekplans.table.rows')">
          <select skInput (change)="changed.emit({ rows: +value($event) })" data-e2e="planform.table.rows">
            @for (n of rows; track n) {
              <option [value]="n" [selected]="n === task().rows">{{ n }}</option>
            }
          </select>
        </sk-field>
        <button
          skButton
          variant="ghost"
          class="sk-self-start"
          (click)="changed.emit({ columns: [], rows: 0 })"
          data-e2e="planform.table.remove"
        >
          <sk-icon name="trash" />{{ i18n.t('weekplans.table.remove') }}
        </button>
      } @else {
        <button
          skButton
          class="sk-self-start"
          (click)="changed.emit({ columns: ['', ''], rows: 5 })"
          data-e2e="planform.table.add"
        >
          <sk-icon name="plus" />{{ i18n.t('weekplans.table.add') }}
        </button>
      }
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WeekExtras {
  readonly task = input.required<TaskDraft>();
  readonly collection = input<readonly WeekPlanOption[]>([]);
  readonly changed = output<Partial<Extras>>();
  protected readonly i18n = inject(I18n);
  private readonly api = inject(WeekPlansApi);
  protected readonly value = value;
  protected readonly maxColumns = MAX_COLUMNS;
  protected readonly rows = Array.from({ length: MAX_ROWS }, (_, i) => i + 1);
  protected readonly busy = signal(false);
  protected readonly problem = signal<I18nKey | undefined>(undefined);
  private readonly picture = computed(() => this.task().pictureId);

  constructor() {
    effect(() => {
      this.picture();
      untracked(() => this.problem.set(undefined));
    });
  }

  protected heading(at: number, text: string): void {
    this.changed.emit({ columns: this.task().columns.map((c, i) => (i === at ? text : c)) });
  }

  protected async upload(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file || this.busy()) return;
    this.busy.set(true);
    this.problem.set(undefined);
    try {
      this.changed.emit({ pictureId: await this.api.addPicture(file), pictureTask: '' });
    } catch (error) {
      console.warn('the picture was not added', error);
      this.problem.set(pictureProblem(error));
    } finally {
      this.busy.set(false);
    }
  }
}
