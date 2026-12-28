import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Button } from '../../ui/button';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { DailyTab, dailyTabs } from './daily';

/** The tabs of the daily area on each of its pages; nothing while the view has only one of them. */
@Component({
  selector: 'sk-daily-tabs',
  imports: [Button, RouterLink],
  template: `
    @if (tabs().length > 1) {
      <nav class="sk-tabs sk-dl-tabs" [attr.aria-label]="i18n.t('shell.daily.label')" data-e2e="daily.tabs">
        @for (t of tabs(); track t.id) {
          <a
            skButton
            [variant]="t.id === current() ? 'soft' : 'ghost'"
            [type]="null"
            [routerLink]="t.path"
            [attr.aria-current]="t.id === current() ? 'page' : null"
            [attr.data-e2e]="'daily.tab-' + t.id"
          >
            {{ i18n.t(t.label) }}
          </a>
        }
      </nav>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DailyTabs {
  protected readonly i18n = inject(I18n);
  private readonly session = inject(SessionStore);
  readonly current = input.required<DailyTab['id']>();
  protected readonly tabs = computed(() =>
    dailyTabs(this.session.view(), this.session.features(), this.session.chores()),
  );
}
