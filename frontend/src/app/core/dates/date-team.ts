import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import type { DateStaff, SchoolDate } from '../../../gen/schulkern/core/v1/dates';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { DatesApi } from './dates.api';
import { StaffPicker } from './staff-picker';

/**
 * *Vom Team dabei* on a date (board Dates; REQ-CUST-COMM-030; UJ-17.S183, S184): who of the team is there. Everybody of the team enters and leaves herself with one click, the
 * office chooses anybody. A family never gets this part of the page, nor the names.
 */
@Component({
  selector: 'sk-date-team',
  imports: [Button, Icon, StaffPicker],
  template: `
    @if (date().team.length > 0) {
      <p class="sk-sm sk-m0" data-e2e="date.there">
        <span class="sk-strong">{{ i18n.t('dates.there') }}:</span> {{ names() }}
      </p>
    }
    @if (open()) {
      <div class="sk-cluster">
        <button
          skButton
          [variant]="there() ? 'soft' : 'ghost'"
          [attr.aria-pressed]="there()"
          [disabled]="busy()"
          (click)="self()"
          data-e2e="date.me"
        >
          <sk-icon [name]="there() ? 'check' : 'plus'" />{{ i18n.t('dates.there.me')
          }}<span class="sk-vh">: {{ date().title }}</span>
        </button>
        @if (staff().length > 0 && !chosen()) {
          <button skButton variant="ghost" (click)="edit()" data-e2e="date.there.edit">
            <sk-icon name="people" />{{ i18n.t('dates.there.edit') }}<span class="sk-vh">: {{ date().title }}</span>
          </button>
        }
      </div>
      @if (chosen(); as list) {
        <form class="sk-sheet sk-vstack" (submit)="$event.preventDefault(); save(list)" data-e2e="date.there.form">
          <sk-staff-picker
            [legend]="i18n.t('dates.there')"
            [staff]="staff()"
            [chosen]="list"
            (picked)="chosen.set($event)"
          />
          <p class="sk-help sk-m0">{{ i18n.t(quiet() ? 'dates.there.quiet' : 'dates.there.tells') }}</p>
          <div class="sk-actions">
            <button skButton type="button" (click)="chosen.set(undefined)" data-e2e="date.there.cancel">
              {{ i18n.t('dates.cancel') }}
            </button>
            <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="date.there.save">
              {{ i18n.t('dates.save') }}
            </button>
          </div>
        </form>
      }
    }
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="date.there.failed">{{ i18n.t('dates.failed') }}</p>
    }
  `,
  host: { class: 'sk-vstack sk-vstack--tight' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DateTeam {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DatesApi);
  private readonly session = inject(SessionStore);
  readonly date = input.required<SchoolDate>();
  /** The people the office chooses from; empty for everybody else, who enters herself alone. */
  readonly staff = input.required<readonly DateStaff[]>();
  /** The year of the date is not over. */
  readonly open = input.required<boolean>();
  /** The date is a draft or of a year in preparation: whoever does not see it yet hears of it when she does. */
  readonly quiet = input(false);
  /** Something changed; with how many people were told and the names of those left out, because they are not of the staff any more. */
  readonly changed = output<{ told: number; left: string }>();

  protected readonly chosen = signal<string[] | undefined>(undefined);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  private readonly was = computed(() => this.date().team.map((m) => m.userId));
  /** Who was there when the form opened: only what she changes against that is sent, so whoever came or went meanwhile stays as she is. */
  private opened: readonly string[] = [];
  protected readonly names = computed(() =>
    this.date()
      .team.map((m) => m.name)
      .join(', '),
  );
  private readonly me = computed(() => this.session.me()?.userId ?? '');
  protected readonly there = computed(() => this.was().includes(this.me()));

  /** Herself alone: a form that is open stays as it is, with what is ticked in it. */
  protected async self(): Promise<void> {
    await (this.there() ? this.change([], [this.me()]) : this.change([this.me()], []));
  }

  protected edit(): void {
    this.opened = this.was();
    this.chosen.set([...this.opened]);
  }

  protected async save(list: readonly string[]): Promise<void> {
    const was = this.opened;
    const add = list.filter((id) => !was.includes(id));
    const remove = was.filter((id) => !list.includes(id));
    if (add.length + remove.length === 0) return this.chosen.set(undefined);
    if (!(await this.change(add, remove))) return;
    // What she ticked meanwhile stays, against what is saved now.
    if (this.chosen() === list) this.chosen.set(undefined);
    else this.opened = list;
  }

  /** Whether it was saved. */
  private async change(add: string[], remove: string[]): Promise<boolean> {
    if (this.busy()) return false;
    this.busy.set(true);
    this.failed.set(false);
    const names = new Map(this.staff().map((x) => [x.userId, x.name]));
    try {
      const { told, leftOutUserIds } = await this.api.team(this.date().id, add, remove);
      this.changed.emit({ told, left: leftOutUserIds.map((id) => names.get(id) ?? '–').join(', ') });
      return true;
    } catch (error) {
      console.warn('who is there was not changed', error);
      this.failed.set(true);
      return false;
    } finally {
      this.busy.set(false);
    }
  }
}
