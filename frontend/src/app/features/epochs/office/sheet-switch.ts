import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { CanActivateFn, Router, RouterLink } from '@angular/router';
import { I18n } from '../../../core/i18n/i18n';
import { officeView } from '../../../core/people/office';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../../../core/rpc/session.store';

type SheetView = 'children' | 'team';

/** Which sheet was open last on this device. */
const VIEW = 'sk.daysheet.view';

export function kept(key: string): string {
  try {
    return localStorage.getItem(key) ?? '';
  } catch {
    return '';
  }
}

export function keep(key: string, value: string): void {
  try {
    localStorage.setItem(key, value);
  } catch {
    // A browser that keeps nothing begins with the default again.
  }
}

/** *Tagblatt* opens on the sheet chosen last; an address with `view` means the children. */
export const lastSheet: CanActivateFn = (route) =>
  kept(VIEW) === 'team' && !route.queryParamMap.has('view') ? inject(Router).parseUrl('/modules/daysheet/team') : true;

/** *Kinder* and *Team* of *Tagblatt* (issue 565; UJ-17.S245); nothing for whoever has only the team. */
@Component({
  selector: 'sk-sheet-switch',
  imports: [RouterLink],
  template: `
    @if (both()) {
      <nav class="sk-seg" [attr.aria-label]="i18n.t('epochs.td.view')" data-e2e="td.view">
        <a
          routerLink="/modules/daysheet"
          [queryParams]="{ view: 'children' }"
          [attr.aria-current]="current() === 'children' ? 'page' : null"
          (click)="choose('children')"
          data-e2e="td.view.children"
          >{{ i18n.t('epochs.td.children') }}</a
        >
        <a
          routerLink="/modules/daysheet/team"
          [attr.aria-current]="current() === 'team' ? 'page' : null"
          (click)="choose('team')"
          data-e2e="td.view.team"
          >{{ i18n.t('epochs.td.team') }}</a
        >
      </nav>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SheetSwitch {
  protected readonly i18n = inject(I18n);
  private readonly session = inject(SessionStore);
  readonly current = input.required<SheetView>();
  protected readonly both = computed(
    () => officeView(this.session.view()) || this.session.view() === Role.ROLE_TEACHER,
  );

  protected choose(view: SheetView): void {
    keep(VIEW, view);
  }
}
