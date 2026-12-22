import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';

/** The two pages of *Mittagstisch* (design/AUTHORING §4): *Abo · Menüplan* for a guardian, *Abos · Personal und Gäste* for finance and the office. */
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
        >{{ i18n.t(guardian() ? 'meals.tab.own' : 'meals.tab.all') }}</a
      >
      <a
        skButton
        variant="ghost"
        [type]="null"
        [routerLink]="guardian() ? '/meals/menu' : '/meals/staff'"
        routerLinkActive
        ariaCurrentWhenActive="page"
        data-e2e="meals.tab.second"
        >{{ i18n.t(guardian() ? 'meals.menuplan' : 'meals.tab.staff') }}</a
      >
    </nav>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MealsTabs {
  protected readonly i18n = inject(I18n);
  private readonly session = inject(SessionStore);
  protected readonly guardian = computed(() => this.session.view() === Role.ROLE_GUARDIAN);
}
