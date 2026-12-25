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
import { GrpcError } from 'nggorpc';
import { Person, SchoolClass } from '../../../gen/schulkern/core/v1/people';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { GRADES, gradePick, value } from './labels';
import { PeopleApi } from './people.api';

/** Whether a grade and a class differ from what the import holds for the child: then the change needs a reason. */
export function differsFromSource(
  p: Pick<Person, 'imported' | 'grade' | 'className' | 'corrections'>,
  classes: readonly SchoolClass[],
  grade: number,
  classId: string,
): boolean {
  if (!p.imported) return false;
  const source = (field: string) => p.corrections.find((c) => c.field === field)?.sourceValue;
  const imported = (c: SchoolClass | undefined) => c?.importName || c?.name;
  const now = imported(classes.find((c) => c.name === p.className));
  return (
    grade !== Number(source('grade') ?? p.grade) ||
    imported(classes.find((c) => c.id === classId)) !== (source('class') ?? now)
  );
}

/**
 * *Klasse ändern* on a child's page (board PersonDetail; REQ-CUST-GOV-069; UJ-17.S149): the office gives her another grade, another class or both from
 * today on. What then differs from the import needs a reason and stays at the next one. Her epoch plans stay; a hint says when some of it lies in the old
 * time grid.
 */
@Component({
  selector: 'sk-student-class',
  imports: [Button, Field, Icon, Input],
  template: `
    <div class="sk-vstack sk-vstack--tight" data-e2e="studentClass">
      <div role="status">
        @if (saved()) {
          <p class="sk-sm sk-m0" data-e2e="studentClass.saved">{{ i18n.t('people.class.saved') }}</p>
        }
        @if (stayed(); as n) {
          <p class="sk-notice-line sk-m0" data-e2e="studentClass.stayed">
            <sk-icon name="alert" /><span>{{
              i18n.t(n === 1 ? 'people.level.stayed.one' : 'people.level.stayed.other', { n })
            }}</span>
          </p>
        }
      </div>
      @if (!open()) {
        <button skButton type="button" class="sk-self-start" (click)="show()" data-e2e="studentClass.change">
          {{ i18n.t('people.class.change') }}
        </button>
      } @else {
        <form class="sk-form" novalidate (submit)="$event.preventDefault(); save()" data-e2e="studentClass.form">
          <sk-field [label]="i18n.t('people.field.grade')">
            <select skInput (change)="grade.set(+value($event))" data-e2e="studentClass.grade">
              @for (g of grades; track g) {
                <option [value]="g" [selected]="grade() === g">{{ pick(g) }}</option>
              }
            </select>
          </sk-field>
          <sk-field [label]="i18n.t('people.field.class')">
            <select skInput (change)="classId.set(value($event))" data-e2e="studentClass.class">
              @for (c of classes(); track c.id) {
                <option [value]="c.id" [selected]="classId() === c.id">{{ c.name }}</option>
              }
            </select>
          </sk-field>
          @if (needsReason()) {
            <sk-field
              [label]="i18n.t('people.correction.reason')"
              [help]="i18n.t('people.class.reasonHelp')"
              [error]="tried() && !reason().trim() ? i18n.t('people.error.reason') : undefined"
            >
              <input
                skInput
                type="text"
                autocomplete="off"
                maxlength="500"
                [value]="reason()"
                (input)="reason.set(value($event))"
                data-e2e="studentClass.reason"
              />
            </sk-field>
          }
          <!-- Right above the button: whoever saves has read who will know of it (#508). -->
          <p class="sk-notice-line sk-m0" data-e2e="studentClass.told">
            <sk-icon name="bell" /><span>{{ i18n.t('people.class.lead') }}</span>
          </p>
          <div class="sk-actions">
            <button skButton type="button" [disabled]="busy()" (click)="open.set(false)" data-e2e="studentClass.cancel">
              {{ i18n.t('people.level.cancel') }}
            </button>
            <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="studentClass.save">
              {{ i18n.t('people.class.save') }}
            </button>
          </div>
        </form>
      }
      @if (failed(); as key) {
        <p class="sk-error sk-m0" role="alert" data-e2e="studentClass.failed">
          <sk-icon name="alert" />{{ i18n.t(key) }}
        </p>
      }
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StudentClassPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);
  protected readonly value = value;
  protected readonly grades = GRADES;
  readonly person = input.required<Person>();
  /** The class was saved: the page loads again at once. */
  readonly changed = output<void>();

  protected readonly open = signal(false);
  protected readonly classes = signal<readonly SchoolClass[]>([]);
  protected readonly grade = signal(0);
  protected readonly classId = signal('');
  protected readonly reason = signal('');
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  protected readonly saved = signal(false);
  /** How many of her enrolments the last save left in the old time grid. */
  protected readonly stayed = signal(0);
  protected readonly failed = signal<I18nKey | null>(null);
  private readonly id = computed(() => this.person().id);
  protected readonly needsReason = computed(() =>
    differsFromSource(this.person(), this.classes(), this.grade(), this.classId()),
  );

  constructor() {
    // The next child on the same page starts with nothing of the one before.
    effect(() => {
      this.id();
      untracked(() => {
        this.open.set(false);
        this.saved.set(false);
        this.stayed.set(0);
        this.failed.set(null);
      });
    });
  }

  protected pick(grade: number): string {
    return gradePick(this.i18n, grade);
  }

  protected async show(): Promise<void> {
    const p = this.person();
    this.saved.set(false);
    this.stayed.set(0);
    this.failed.set(null);
    this.tried.set(false);
    this.reason.set('');
    try {
      const { classes } = await this.api.classes();
      this.classes.set(classes);
      this.grade.set(p.grade);
      this.classId.set(classes.find((c) => c.name === p.className)?.id ?? '');
      this.open.set(true);
    } catch (error) {
      console.warn('the classes did not load', error);
      this.failed.set('people.person.actionFailed');
    }
  }

  protected async save(): Promise<void> {
    this.tried.set(true);
    if (this.busy()) return;
    this.failed.set(null);
    if (this.needsReason() && !this.reason().trim()) return;
    this.busy.set(true);
    try {
      this.stayed.set(await this.api.setClass(this.id(), this.grade(), this.classId(), this.reason().trim()));
      this.open.set(false);
      this.saved.set(true);
      this.changed.emit();
    } catch (error) {
      console.warn('the class was not saved', error);
      const same = error instanceof GrpcError && error.message === 'same_class';
      this.failed.set(same ? 'people.class.same' : 'people.person.actionFailed');
    } finally {
      this.busy.set(false);
    }
  }
}
