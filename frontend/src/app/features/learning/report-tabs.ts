import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';
import { I18n } from '../../core/i18n/i18n';
import { Button } from '../../ui/button';

/** The two pages of whoever writes in the reports (board YearReportTodo): her own fields, and the reports by child. */
@Component({
  selector: 'sk-yr-tabs',
  imports: [Button, RouterLink, RouterLinkActive],
  template: `
    <nav class="sk-tabs" [attr.aria-label]="i18n.t('learning.reports')">
      <a
        skButton
        [variant]="open.isActive ? 'soft' : 'ghost'"
        routerLink="/year-reports/open"
        routerLinkActive
        #open="routerLinkActive"
        ariaCurrentWhenActive="page"
        data-e2e="yr.tab.open"
        >{{ i18n.t('learning.open.title') }}</a
      >
      <a
        skButton
        [variant]="all.isActive ? 'soft' : 'ghost'"
        routerLink="/year-reports"
        routerLinkActive
        [routerLinkActiveOptions]="{ exact: true }"
        #all="routerLinkActive"
        ariaCurrentWhenActive="page"
        data-e2e="yr.tab.all"
        >{{ i18n.t('learning.all.title') }}</a
      >
    </nav>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReportTabs {
  protected readonly i18n = inject(I18n);
}
