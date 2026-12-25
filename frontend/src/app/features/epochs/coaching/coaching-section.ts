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
import { DateDots } from '../../../ui/date-input';
import { GrpcError } from 'nggorpc';
import { CoachingAppointment } from '../../../../gen/schulkern/epochs/v1/coaching';
import { I18n } from '../../../core/i18n/i18n';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { SessionStore } from '../../../core/rpc/session.store';
import { FIELD_REFUSALS, cardLine, elsewhereLines, exceptionsOf, isoDay, parseIso } from './coaching';
import { CoachingAppointmentsApi } from './coaching.api';
import { CoachingForm } from './coaching-form';

/**
 * The coaching appointments of one child in the coach's plan (board CoachPlans, slice 2F.9d; UJ-16.S56, E46, E47): the list
 * with *Ändern* and *Entfernen*, and *Coaching eintragen* when the child's grid takes appointments. Someone who only reads
 * (every other teacher) sees the list without the actions. The list follows the live changes of the page.
 */
@Component({
  selector: 'sk-coaching-section',
  imports: [DateDots, Button, Chip, CoachingForm, Icon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (enabled() || appointments().length > 0) {
      <section class="sk-card sk-vstack sk-vstack--tight" aria-labelledby="coaching-list-t" data-e2e="coaching.section">
        <h3 class="sk-h3 sk-m0" id="coaching-list-t">{{ i18n.t('plan.coaching.list.title') }}</h3>
        @if (appointments().length === 0) {
          <p class="sk-sm sk-muted sk-m0" data-e2e="coaching.none">{{ i18n.t('plan.coaching.list.none') }}</p>
        } @else {
          <ul class="sk-list">
            @for (a of appointments(); track a.id) {
              <li data-e2e="coaching.item" [attr.data-appointment]="a.id">
                <span class="sk-list-main">
                  <span class="sk-list-title" lang="de" data-e2e="coaching.item.text">{{ text(a) }}</span>
                  @if (a.overlap) {
                    <span skChip tone="warn" data-e2e="coaching.item.overlap"
                      ><sk-icon name="alert" />{{ i18n.t('plan.coaching.mark.overlap') }}</span
                    >
                  }
                  @if (a.inHolidays) {
                    <span skChip tone="warn" data-e2e="coaching.item.holidays">{{
                      i18n.t('plan.coaching.holidays')
                    }}</span>
                  }
                  @for (line of elsewhere(a); track line) {
                    <span class="sk-xs sk-muted sk-block" data-e2e="coaching.item.elsewhere">{{ line }}</span>
                  }
                  @for (x of exceptions(a); track $index) {
                    <span skChip tone="accent" data-e2e="coaching.item.override">{{ x.text }}</span>
                    <span class="sk-xs sk-muted sk-block sk-wrap-anywhere" data-e2e="coaching.item.reason">{{
                      x.reason
                    }}</span>
                  }
                </span>
                @if (!readOnly()) {
                  <span class="sk-actions">
                    <button
                      skButton
                      type="button"
                      (click)="edit(a)"
                      [attr.aria-label]="i18n.t('plan.coaching.edit.label', { text: text(a) })"
                      data-e2e="coaching.item.edit"
                    >
                      {{ i18n.t('plan.coaching.edit') }}
                    </button>
                    <button
                      skButton
                      type="button"
                      (click)="askRemove(a)"
                      [attr.aria-label]="i18n.t('plan.coaching.delete.label', { text: text(a) })"
                      data-e2e="coaching.item.delete"
                    >
                      {{ i18n.t('plan.coaching.delete') }}
                    </button>
                  </span>
                }
              </li>
            }
          </ul>
        }
        @if (removing(); as r) {
          <div
            class="sk-banner"
            role="alertdialog"
            [attr.aria-label]="i18n.t('plan.coaching.delete.title')"
            data-e2e="coaching.delete"
          >
            <sk-icon name="alert" />
            <div class="sk-vstack sk-vstack--tight sk-grow">
              <span>{{ i18n.t('plan.coaching.delete.title') }} {{ text(r) }}</span>
              @if (r.studentIds.length > 1) {
                <span class="sk-sm" data-e2e="coaching.delete.group">{{ i18n.t('plan.coaching.delete.group') }}</span>
              }
              <label class="sk-field">
                <span class="sk-label">{{ i18n.t('plan.coaching.delete.from') }}</span>
                <input
                  skDate
                  class="sk-input sk-num"
                  type="date"
                  [value]="removeFrom()"
                  (input)="setRemoveFrom($event)"
                  data-e2e="coaching.delete.from"
                />
              </label>
              @if (fromRefused()) {
                <div class="sk-error" role="alert" data-e2e="coaching.delete.from.error">
                  {{ i18n.t('plan.coaching.error.fromDay') }}
                </div>
              }
              <span class="sk-actions">
                @if (r.studentIds.length > 1) {
                  <button
                    skButton
                    variant="primary"
                    type="button"
                    [disabled]="busy() || !validFrom()"
                    (click)="removeOne(r)"
                    data-e2e="coaching.delete.one"
                  >
                    {{ i18n.t('plan.coaching.delete.only', { name: studentName() }) }}
                  </button>
                  <button
                    skButton
                    type="button"
                    [disabled]="busy() || !validFrom()"
                    (click)="remove(r)"
                    data-e2e="coaching.delete.confirm"
                  >
                    {{ i18n.t('plan.coaching.delete.all') }}
                  </button>
                } @else {
                  <button
                    skButton
                    variant="primary"
                    type="button"
                    [disabled]="busy() || !validFrom()"
                    (click)="remove(r)"
                    data-e2e="coaching.delete.confirm"
                  >
                    {{ i18n.t('plan.coaching.delete.confirm') }}
                  </button>
                }
                <button
                  skButton
                  type="button"
                  [disabled]="busy()"
                  (click)="removing.set(undefined)"
                  data-e2e="coaching.delete.cancel"
                >
                  {{ i18n.t('plan.coaching.delete.cancel') }}
                </button>
              </span>
            </div>
          </div>
        }
        @if (failed()) {
          <p class="sk-error sk-m0" role="alert" data-e2e="coaching.failed">
            {{ i18n.t('plan.coaching.error.failed') }}
          </p>
        }
        @if (enabled() && !readOnly()) {
          <button
            skButton
            variant="primary"
            type="button"
            class="sk-self-start"
            (click)="add()"
            data-e2e="coaching.add"
          >
            {{ i18n.t('plan.coaching.add') }}
          </button>
        }
      </section>
    }
    @if (open()) {
      <sk-coaching-form
        [studentIds]="[studentId()]"
        [studentNames]="[studentName()]"
        [gridId]="gridId()"
        [appointment]="editing()"
        (saved)="close()"
        (closed)="close()"
      />
    }
  `,
})
export class CoachingSection {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CoachingAppointmentsApi);

  /** The appointments of the child (the page loads them once and draws the cards from the same list). */
  readonly appointments = input.required<readonly CoachingAppointment[]>();
  /** The child's grid takes appointments. */
  readonly enabled = input.required<boolean>();
  readonly studentId = input.required<string>();
  readonly studentName = input.required<string>();
  readonly gridId = input.required<string>();
  /** The caller may not change appointments (every other teacher). */
  readonly readOnly = input(false);
  /** The appointment the coach came for from her own week (UJ-16.S72): its form opens once it is listed, and once only. */
  readonly wanted = input('');
  readonly reached = output();
  /** The form she came for is closed, saved or not: what she came to do is done (UJ-16.S92). */
  readonly finished = output();

  protected readonly open = signal(false);
  protected readonly editing = signal<CoachingAppointment | undefined>(undefined);
  protected readonly removing = signal<CoachingAppointment | undefined>(undefined);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  private readonly session = inject(SessionStore);
  /** The day a removal begins (*ab*), "2026-11-03"; today to begin with. */
  protected readonly removeFrom = signal('');
  protected readonly validFrom = computed(() => !!parseIso(this.removeFrom()));

  /** The server refused the day: before the current week, or after the last day of the appointment. */
  protected readonly fromRefused = signal(false);

  /** The open form is the one she came for. */
  private came = false;

  constructor() {
    effect(() => {
      const id = this.wanted();
      const found = id && !this.readOnly() ? this.appointments().find((a) => a.id === id) : undefined;
      if (!found) return;
      untracked(() => {
        this.edit(found);
        this.came = true;
        this.reached.emit();
      });
    });
  }

  protected setRemoveFrom(event: Event): void {
    this.removeFrom.set((event.target as HTMLInputElement).value);
    this.fromRefused.set(false);
  }

  /** A refused day stands next to its field (the last day too: no day of the appointment is left from it on), anything else below. */
  private fail(error: unknown): void {
    const day = error instanceof GrpcError && ['from', 'last'].includes(FIELD_REFUSALS[error.message]?.field);
    this.fromRefused.set(day);
    this.failed.set(!day);
  }

  protected text(a: CoachingAppointment): string {
    return cardLine(this.i18n, a, 'coach');
  }

  protected exceptions(a: CoachingAppointment) {
    return exceptionsOf(this.i18n, a, 'coach');
  }

  protected elsewhere(a: CoachingAppointment): string[] {
    return elsewhereLines(this.i18n, a);
  }

  protected add(): void {
    this.editing.set(undefined);
    this.open.set(true);
  }

  protected edit(a: CoachingAppointment): void {
    this.came = false;
    this.editing.set(a);
    this.open.set(true);
  }

  protected close(): void {
    this.open.set(false);
    this.editing.set(undefined);
    if (this.came) this.finished.emit();
    this.came = false;
  }

  protected askRemove(a: CoachingAppointment): void {
    this.failed.set(false);
    this.fromRefused.set(false);
    this.removeFrom.set(isoDay(this.session.me()?.today));
    this.removing.set(a);
  }

  /** Takes this child out of a group appointment from the day on: the same appointment without her. */
  protected async removeOne(a: CoachingAppointment): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      await this.api.save(
        crypto.randomUUID(),
        { ...a, overrideReason: '', studentIds: a.studentIds.filter((s) => s !== this.studentId()), studentNames: [] },
        { fromDay: parseIso(this.removeFrom()) },
      );
      this.removing.set(undefined);
    } catch (error) {
      console.warn('the child was not taken out of the coaching appointment', error);
      this.fail(error);
    } finally {
      this.busy.set(false);
    }
  }

  protected async remove(a: CoachingAppointment): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      await this.api.remove(a.id, crypto.randomUUID(), parseIso(this.removeFrom()));
      this.removing.set(undefined);
    } catch (error) {
      console.warn('the coaching appointment was not removed', error);
      this.fail(error);
    } finally {
      this.busy.set(false);
    }
  }
}
