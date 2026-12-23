import { ChangeDetectionStrategy, Component, computed, inject, input, linkedSignal, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Button } from '../../ui/button';
import { Card } from '../../ui/card';
import { StepUpCancelled } from '../auth/step-up';
import { I18n, I18nKey } from '../i18n/i18n';
import { PeopleApi } from './people.api';

/**
 * *Wer kann Coach sein* (board Classes; REQ-CUST-GOV-065; UJ-17.E128), for the school admin: every teacher, or only a person with the role
 * *Coach*. Switching the role on asks for the second factor and gives it to everybody who has coachees.
 */
@Component({
  selector: 'sk-coach-setting',
  imports: [Button, Card],
  template: `
    <form skCard class="sk-vstack" novalidate (submit)="$event.preventDefault(); save()" data-e2e="people.coachSetting">
      <fieldset class="sk-pe-set sk-vstack sk-vstack--tight">
        <legend class="sk-h3">{{ i18n.t('people.coachSetting.title') }}</legend>
        @for (o of options; track o.id) {
          <label class="sk-check"
            ><input
              type="radio"
              name="coachSetting"
              [checked]="role() === o.role"
              (change)="role.set(o.role); saved.set(false)"
              [attr.data-e2e]="'people.coachSetting.' + o.id"
            />{{ i18n.t(o.label) }}</label
          >
        }
        <p class="sk-help sk-m0">{{ i18n.t('people.coachSetting.help') }}</p>
      </fieldset>
      <div class="sk-actions">
        <button skButton type="submit" [disabled]="busy() || !changed()" data-e2e="people.coachSetting.save">
          {{ i18n.t('people.new.save') }}
        </button>
        <span class="sk-sm" role="status" data-e2e="people.coachSetting.saved">{{
          saved() ? i18n.t('people.coachSetting.saved') : ''
        }}</span>
      </div>
      @if (problem(); as key) {
        <p class="sk-error sk-m0" role="alert" data-e2e="people.coachSetting.failed">{{ i18n.t(key) }}</p>
      }
    </form>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CoachSetting {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);
  /** What holds, and its version. */
  readonly required = input.required<boolean>();
  readonly version = input.required<bigint>();
  protected readonly options = [
    { id: 'teachers', role: false, label: 'people.coachSetting.teachers' },
    { id: 'role', role: true, label: 'people.coachSetting.role' },
  ] as const;
  /** The choice of the form; a new version of the setting starts it anew, a reload of the same one does not. */
  protected readonly role = linkedSignal({ source: this.version, computation: () => this.required() });
  protected readonly changed = computed(() => this.role() !== this.required());
  protected readonly busy = signal(false);
  protected readonly saved = signal(false);
  protected readonly problem = signal<I18nKey | null>(null);

  protected async save(): Promise<void> {
    if (this.busy() || !this.changed()) return;
    this.busy.set(true);
    this.saved.set(false);
    this.problem.set(null);
    try {
      await this.api.saveCoachSettings(this.role(), this.version());
      this.saved.set(true);
      this.api.changes.update((n) => n + 1);
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      console.warn('who can be a coach was not saved', error);
      const stale = error instanceof GrpcError && error.code === GrpcStatus.ABORTED;
      this.problem.set(stale ? 'people.coachSetting.stale' : 'people.person.actionFailed');
      if (stale) this.api.changes.update((n) => n + 1);
    } finally {
      this.busy.set(false);
    }
  }
}
