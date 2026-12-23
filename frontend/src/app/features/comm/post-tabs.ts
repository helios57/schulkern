import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { PhoneApi } from './phone.api';
import { tabsOf } from './view';

/** The tabs of *Post* (boards Announcements, Conferences, PhoneList): the pages the view has; a view with one page has no tabs. */
@Component({
  selector: 'sk-post-tabs',
  imports: [Button, RouterLink, RouterLinkActive],
  template: `
    @if (tabs().length > 1) {
      <nav class="sk-tabs" [attr.aria-label]="i18n.t('comm.tabs')">
        @for (t of tabs(); track t.path) {
          <a
            skButton
            variant="ghost"
            class="sk-cm-tab"
            [routerLink]="'/post/' + t.path"
            routerLinkActive
            ariaCurrentWhenActive="page"
            [attr.data-e2e]="'comm.tab.' + t.path"
            >{{ i18n.t(t.key) }}</a
          >
        }
      </nav>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PostTabs {
  protected readonly i18n = inject(I18n);
  private readonly session = inject(SessionStore);
  /** The school may offer no phone list, and none of her children may be at the school: then a guardian has no tab for it. */
  private readonly phones = signal(false);
  protected readonly tabs = computed(() =>
    tabsOf(this.session.view()).filter(
      (t) => t.path !== 'phones' || this.phones() || this.session.view() !== Role.ROLE_GUARDIAN,
    ),
  );

  constructor() {
    const api = inject(PhoneApi);
    effect(() => {
      api.changes();
      if (this.session.view() !== Role.ROLE_GUARDIAN) return;
      untracked(() =>
        api.list('').then(
          (s) => this.phones.set(s.offered),
          () => this.phones.set(false),
        ),
      );
    });
  }
}
