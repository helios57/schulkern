import { ChangeDetectionStrategy, Component, OnInit, computed, inject, input, output, signal } from '@angular/core';
import { ChildListOwnField, ChildListUnit } from '../../../gen/schulkern/core/v1/child_lists';
import { ChildField, ChildValue } from '../../../gen/schulkern/core/v1/family_form';
import { Button } from '../../ui/button';
import { formDictionary } from '../family-form/form.i18n';
import { ValueEdit } from '../family-form/value-edit';
import { I18n } from '../i18n/i18n';
import { cardTexts } from '../lazy-card';
import { ChildListsApi } from './child-lists.api';
import { problemOf } from './problems';

/** The answer that somebody of the team enters, for a child or for one of her families (board ChildListRequest; slice 9B.22; UJ-17.S212). */
@Component({
  selector: 'sk-fill-cell',
  imports: [Button, ValueEdit],
  template: `
    @if (ready()) {
      <div class="sk-vstack" data-e2e="childlists.fill.form">
        @if (unit().name) {
          <span class="sk-help">{{ unit().name }}</span>
        }
        <sk-child-edit [field]="asField()" [(value)]="value" [(noDate)]="noDate" />
        @if (problem()) {
          <p class="sk-error sk-m0" role="alert" data-e2e="childlists.fill.problem">{{ problem() }}</p>
        }
        <div class="sk-actions">
          <button skButton (click)="closed.emit()">{{ i18n.t('childlists.cancel') }}</button>
          <button
            skButton
            variant="primary"
            [disabled]="busy() || noDate()"
            (click)="save()"
            data-e2e="childlists.fill.save"
          >
            {{ i18n.t('childlists.save') }}
          </button>
        </div>
      </div>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FillCell implements OnInit {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ChildListsApi);
  readonly listId = input.required<string>();
  readonly studentId = input.required<string>();
  readonly field = input.required<ChildListOwnField>();
  readonly unit = input.required<ChildListUnit>();
  readonly closed = output<void>();
  protected readonly ready = cardTexts(['form', formDictionary]);
  protected readonly asField = computed(() => {
    const { name, kind, options } = this.field();
    // An option is named by its number.
    return ChildField.fromPartial({ name, kind, options: options.map((o, i) => ({ id: `${i + 1}`, name: o })) });
  });
  protected readonly value = signal<ChildValue | undefined>(undefined);
  protected readonly noDate = signal(false);
  protected readonly busy = signal(false);
  protected readonly problem = signal('');

  ngOnInit(): void {
    this.value.set(this.unit().value);
  }

  protected async save(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.problem.set('');
    try {
      await this.api.fill(this.listId(), this.field().id, this.studentId(), this.unit().id, this.value());
      this.closed.emit();
    } catch (error) {
      console.warn('the answer was not kept', error);
      this.problem.set(this.i18n.t(problemOf(error)));
    } finally {
      this.busy.set(false);
    }
  }
}
