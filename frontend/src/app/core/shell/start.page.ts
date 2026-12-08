import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { Card } from '../../ui/card';
import { longDate } from '../format/local-date';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { School } from '../school';

/**
 * The core start page in the signed-in shell (board Home, without the sections of later slices):
 * today on the server's clock, the greeting, the school and the account's address. Its data is
 * WhoAmI; the route is reached only with a session (app.routes.ts).
 */
@Component({
  selector: 'sk-start-page',
  imports: [Card],
  templateUrl: './start.page.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StartPage {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
  protected readonly session = inject(SessionStore);
  protected readonly today = computed(() => {
    const today = this.session.me()?.today;
    return today ? longDate(today, this.i18n.locale()) : '';
  });
}
