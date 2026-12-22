import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import type { ScheduleRequest } from '../../../gen/schulkern/schedules/v1/schedules';
import { I18n } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';
import { OfficeTodos } from '../../core/people/office-todos';
import { Icon } from '../../ui/icon';
import { isoDay } from './half-days';
import { SchedulesApi } from './schedules.api';
import { schedulesDictionary } from './schedules.i18n';

/**
 * *2 Gesuche für andere Halbtage* under *Braucht Aufmerksamkeit* (board Dashboard; slice 5B.1; UJ-02.S1): the open requests with the
 * children and the earliest day. The dashboard loads this row only for the school admin and while the feature schedules is on. Live.
 */
@Component({
  selector: 'sk-open-schedule-requests',
  imports: [Icon, RouterLink],
  providers: [SchedulesApi],
  template: `
    @if (ready() && open().length > 0) {
      <a class="sk-row sk-db-row" routerLink="/half-days/requests" data-e2e="people.dashboard.halfDays">
        <sk-icon name="calendar" />
        <span class="sk-grow sk-min0">
          <span class="sk-strong sk-block" data-e2e="people.dashboard.halfDays.title">{{ title() }}</span>
          <span class="sk-xs sk-muted sk-block" data-e2e="people.dashboard.halfDays.hint">{{ hint() }}</span>
        </span>
        <span class="sk-live" role="img" [attr.aria-label]="i18n.t('people.live')"></span>
        <sk-icon name="chevron" />
      </a>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OpenScheduleRequests {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SchedulesApi);
  private readonly todos = inject(OfficeTodos);
  protected readonly ready = signal(false);
  protected readonly open = signal<readonly ScheduleRequest[]>([]);
  protected readonly title = computed(() => {
    const n = this.open().length;
    return this.i18n.t(n === 1 ? 'schedules.todo.one' : 'schedules.todo.other', { n });
  });
  protected readonly hint = computed(() => {
    const names = [...new Set(this.open().map((r) => r.studentName))].join(', ');
    const first = [...this.open()].sort((a, b) => isoDay(a.effectiveFrom).localeCompare(isoDay(b.effectiveFrom)))[0];
    return this.i18n.t('schedules.todo.hint', { names, date: numericDate(first?.effectiveFrom) });
  });

  constructor() {
    void this.i18n.register('schedules', schedulesDictionary).then(() => this.ready.set(true));
    inject(DestroyRef).onDestroy(() => this.todos.set('schedules', 0));
    let latest = 0;
    effect(() => {
      this.api.changes();
      const call = ++latest;
      untracked(() =>
        this.api.requests().then(
          (answer) => {
            if (call !== latest) return;
            this.open.set(answer.open);
            this.todos.set('schedules', answer.open.length);
          },
          (error: unknown) => console.warn('the requests for half-days did not load', error),
        ),
      );
    });
  }
}
