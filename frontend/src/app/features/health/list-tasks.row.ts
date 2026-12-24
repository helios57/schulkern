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
import type { GetEmergencyListTasksResponse } from '../../../gen/schulkern/health/v1/emergency_list';
import { I18n } from '../../core/i18n/i18n';
import { zurichDay } from '../../core/people/labels';
import { OfficeTodos } from '../../core/people/office-todos';
import { Icon } from '../../ui/icon';
import { EmergencyListApi } from './emergency-list.api';
import { healthDictionary } from './health.i18n';
import { outdatedText } from './outdated-lists';

/**
 * What the emergency list asks of the office under *Braucht Aufmerksamkeit* (board Dashboard; slice 9B.16; UJ-06.S81, S84): the changes of the important
 * information that guardians reported, and the printed lists that are out of date. Never what the information says. Live.
 */
@Component({
  selector: 'sk-emergency-list-tasks',
  imports: [Icon, RouterLink],
  providers: [EmergencyListApi],
  template: `
    @if (ready()) {
      @for (t of rows(); track t.id) {
        <a class="sk-row sk-db-row" [routerLink]="t.link" [attr.data-e2e]="t.e2e">
          <sk-icon [name]="t.icon" />
          <span class="sk-grow sk-min0">
            <span class="sk-strong sk-block">{{ t.title }}</span>
            <span class="sk-xs sk-muted sk-block">{{ t.hint }}</span>
          </span>
          <span class="sk-live" role="img" [attr.aria-label]="i18n.t('people.live')"></span>
          <sk-icon name="chevron" />
        </a>
      }
    }
  `,
  host: { class: 'sk-vstack sk-vstack--tight' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EmergencyListTasks {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EmergencyListApi);
  private readonly todos = inject(OfficeTodos);
  protected readonly ready = signal(false);
  private readonly tasks = signal<GetEmergencyListTasksResponse | null>(null);
  protected readonly rows = computed(() => [
    ...(this.tasks()?.reports ?? []).map((r) => ({
      id: r.studentId,
      e2e: 'people.dashboard.importantInfo',
      icon: 'edit' as const,
      link: `/people/${r.studentId}`,
      title: this.i18n.t('health.todo.report', { name: r.studentName }),
      hint: this.i18n.t('health.todo.report.hint', { date: zurichDay(r.reportedAt) }),
    })),
    ...(this.tasks()?.outdated ?? []).map((o) => ({
      id: o.printId,
      e2e: 'people.dashboard.emergencyList',
      icon: 'alert' as const,
      link: '/lists/emergency',
      ...outdatedText(this.i18n, o),
    })),
  ]);

  constructor() {
    void this.i18n.register('health', healthDictionary).then(() => this.ready.set(true));
    inject(DestroyRef).onDestroy(() => this.todos.set('emergencyList', 0));
    let latest = 0;
    effect(() => {
      this.api.changes();
      this.api.prints();
      const call = ++latest;
      untracked(() =>
        this.api.tasks().then(
          (tasks) => {
            if (call !== latest) return;
            this.tasks.set(tasks);
            this.todos.set('emergencyList', tasks.reports.length + tasks.outdated.length);
          },
          (error: unknown) => console.warn('the tasks of the emergency list did not load', error),
        ),
      );
    });
  }
}
