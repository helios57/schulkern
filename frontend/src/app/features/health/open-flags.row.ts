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
import type { SafetyFlag } from '../../../gen/schulkern/health/v1/health';
import { I18n } from '../../core/i18n/i18n';
import { zurichDay } from '../../core/people/labels';
import { OfficeTodos } from '../../core/people/office-todos';
import { Icon } from '../../ui/icon';
import { studentName } from './health';
import { HealthApi } from './health.api';
import { healthDictionary } from './health.i18n';

/**
 * *Mit den Eltern sprechen* under *Braucht Aufmerksamkeit* (board Dashboard; slice 6A.1; UJ-06.E5): the open to-dos after a revoked health
 * consent, with the children and since when, never a health detail. The dashboard loads this row only for the school admin and while the
 * feature health is on. Live.
 */
@Component({
  selector: 'sk-open-safety-flags',
  imports: [Icon, RouterLink],
  providers: [HealthApi],
  template: `
    @if (ready() && open().length > 0) {
      <a class="sk-row sk-db-row" routerLink="/health/flags" data-e2e="people.dashboard.health">
        <sk-icon name="phone" />
        <span class="sk-grow sk-min0">
          <span class="sk-strong sk-block" data-e2e="people.dashboard.health.title">{{ title() }}</span>
          <span class="sk-xs sk-muted sk-block" data-e2e="people.dashboard.health.hint">{{ hint() }}</span>
        </span>
        <span class="sk-live" role="img" [attr.aria-label]="i18n.t('people.live')"></span>
        <sk-icon name="chevron" />
      </a>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OpenSafetyFlags {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(HealthApi);
  private readonly todos = inject(OfficeTodos);
  protected readonly ready = signal(false);
  protected readonly open = signal<readonly SafetyFlag[]>([]);
  protected readonly title = computed(() => {
    const n = this.open().length;
    return this.i18n.t(n === 1 ? 'health.todo.title.one' : 'health.todo.title.other', { n });
  });
  protected readonly hint = computed(() =>
    this.i18n.t('health.todo.hint', {
      names: this.open()
        .map((f) => studentName(f.student))
        .join(', '),
      date: zurichDay(this.open()[0]?.openedAt),
    }),
  );

  constructor() {
    void this.i18n.register('health', healthDictionary).then(() => this.ready.set(true));
    inject(DestroyRef).onDestroy(() => this.todos.set('health', 0));
    let latest = 0;
    effect(() => {
      this.api.health();
      const call = ++latest;
      untracked(() =>
        this.api.flags().then(
          (list) => {
            if (call !== latest) return;
            this.open.set(list);
            this.todos.set('health', list.length);
          },
          (error: unknown) => console.warn('the to-dos after a revoked consent did not load', error),
        ),
      );
    });
  }
}
