import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';
import { I18n } from '../../core/i18n/i18n';
import { Button } from '../../ui/button';

/** The two pages of *Mittagstisch* for finance and the office (design/AUTHORING §4): *Abos · Personal und Gäste*. */
@Component({
  selector: 'sk-meals-tabs',
  imports: [Button, RouterLink, RouterLinkActive],
  template: `
    <nav class="sk-tabs" [attr.aria-label]="i18n.t('meals.title')">
      <a
        skButton
        variant="ghost"
        [type]="null"
        routerLink="/meals"
        routerLinkActive
        ariaCurrentWhenActive="page"
        [routerLinkActiveOptions]="{ exact: true }"
        data-e2e="meals.tab.subscriptions"
        >{{ i18n.t('meals.tab.all') }}</a
      >
      <a
        skButton
        variant="ghost"
        [type]="null"
        routerLink="/meals/staff"
        routerLinkActive
        ariaCurrentWhenActive="page"
        data-e2e="meals.tab.second"
        >{{ i18n.t('meals.tab.staff') }}</a
      >
    </nav>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MealsTabs {
  protected readonly i18n = inject(I18n);
}
