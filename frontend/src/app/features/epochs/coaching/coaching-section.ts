import { ChangeDetectionStrategy, Component, inject, input, signal } from '@angular/core';
import { CoachingAppointment } from '../../../../gen/schulkern/epochs/v1/coaching';
import { I18n } from '../../../core/i18n/i18n';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { cardLine } from './coaching';
import { CoachingAppointmentsApi } from './coaching.api';
import { CoachingForm } from './coaching-form';

/**
 * The coaching appointments of one child in the coach's plan (board CoachPlans, slice 2F.9d; UJ-16.S56, E46, E47): the list
 * with *Ändern* and *Entfernen*, and *Coaching eintragen* when the child's grid takes appointments. Someone who only reads
 * (every other teacher) sees the list without the actions. The list follows the live changes of the page.
 */
@Component({
  selector: 'sk-coaching-section',
  imports: [Button, Chip, CoachingForm, Icon],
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
                  @if (a.overrideReason) {
                    <span
                      skChip
                      tone="accent"
                      [attr.title]="i18n.t('plan.coaching.badge.override.label', { reason: a.overrideReason })"
                      data-e2e="coaching.item.override"
                      >{{ i18n.t('plan.coaching.badge.override') }}</span
                    >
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
            <span>{{ i18n.t('plan.coaching.delete.title') }} {{ text(r) }}</span>
            <span class="sk-actions">
              <button
                skButton
                variant="primary"
                type="button"
                [disabled]="busy()"
                (click)="remove(r)"
                data-e2e="coaching.delete.confirm"
              >
                {{ i18n.t('plan.coaching.delete.confirm') }}
              </button>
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

  protected readonly open = signal(false);
  protected readonly editing = signal<CoachingAppointment | undefined>(undefined);
  protected readonly removing = signal<CoachingAppointment | undefined>(undefined);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);

  protected text(a: CoachingAppointment): string {
    return cardLine(this.i18n, a, 'coach');
  }

  protected add(): void {
    this.editing.set(undefined);
    this.open.set(true);
  }

  protected edit(a: CoachingAppointment): void {
    this.editing.set(a);
    this.open.set(true);
  }

  protected close(): void {
    this.open.set(false);
    this.editing.set(undefined);
  }

  protected askRemove(a: CoachingAppointment): void {
    this.failed.set(false);
    this.removing.set(a);
  }

  protected async remove(a: CoachingAppointment): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      await this.api.remove(a.id, crypto.randomUUID());
      this.removing.set(undefined);
    } catch (error) {
      console.warn('the coaching appointment was not removed', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
