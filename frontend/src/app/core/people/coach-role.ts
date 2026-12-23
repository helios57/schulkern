import { ChangeDetectionStrategy, Component, computed, inject, input, linkedSignal, signal } from '@angular/core';
import { Person } from '../../../gen/schulkern/core/v1/people';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { PeopleApi } from './people.api';

/**
 * The role *Coach* on the page of a teacher (board PersonDetail; REQ-CUST-GOV-065; UJ-17.E128): it stands beside her other roles and gives no right.
 * The school admin gives it or takes it away; before it goes from somebody with coachees the page says how many keep her.
 */
@Component({
  selector: 'sk-coach-role',
  imports: [Button, Chip, Icon],
  template: `
    <div class="sk-row sk-pd-role">
      <span class="sk-grow sk-min0">
        <span class="sk-strong sk-block">{{ i18n.t('people.coachRole.name') }}</span>
        <span class="sk-xs sk-muted sk-block" data-e2e="people.coachRole.hint">{{
          i18n.t(person().coachRoleRequired ? 'people.coachRole.required' : 'people.coachRole.notRequired')
        }}</span>
      </span>
      <span skChip [tone]="person().coachRole ? 'ok' : 'neutral'" data-e2e="people.coachRole.state"
        ><sk-icon [name]="person().coachRole ? 'check' : 'minus'" />{{
          i18n.t(person().coachRole ? 'people.role.assigned' : 'people.role.notAssigned')
        }}</span
      >
      @if (admin() && !asking()) {
        <button skButton type="button" [disabled]="busy()" (click)="change()" data-e2e="people.coachRole.change">
          {{ i18n.t(person().coachRole ? 'people.coachRole.take' : 'people.coachRole.give') }}
        </button>
      }
    </div>
    @if (asking()) {
      <div class="sk-note sk-vstack sk-vstack--tight" role="alert" data-e2e="people.coachRole.ask">
        <span>{{ warning() }}</span>
        <div class="sk-actions">
          <button skButton type="button" (click)="asking.set(false)" data-e2e="people.coachRole.cancel">
            {{ i18n.t('people.new.cancel') }}
          </button>
          <button
            skButton
            variant="danger"
            type="button"
            [disabled]="busy()"
            (click)="set(false)"
            data-e2e="people.coachRole.take"
          >
            {{ i18n.t('people.coachRole.take') }}
          </button>
        </div>
      </div>
    }
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="people.coachRole.failed">
        {{ i18n.t('people.person.actionFailed') }}
      </p>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CoachRole {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);
  readonly person = input.required<Person>();
  readonly admin = input(false);
  private readonly id = computed(() => this.person().id);
  protected readonly asking = linkedSignal({ source: this.id, computation: () => false });
  protected readonly failed = linkedSignal({ source: this.id, computation: () => false });
  protected readonly busy = signal(false);
  protected readonly warning = computed(() => {
    const n = this.person().coachees;
    return this.i18n.t(n === 1 ? 'people.coachRole.keepsOne' : 'people.coachRole.keeps', {
      n,
      name: this.person().firstName,
    });
  });

  protected async change(): Promise<void> {
    if (this.person().coachRole && this.person().coachees > 0) this.asking.set(true);
    else await this.set(!this.person().coachRole);
  }

  protected async set(coach: boolean): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      await this.api.setCoachRole(this.id(), coach);
      this.asking.set(false);
      this.api.changes.update((n) => n + 1);
    } catch (error) {
      console.warn('the role coach was not changed', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
