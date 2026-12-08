import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Card } from '../../ui/card';
import { longDate } from '../format/local-date';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { School } from '../school';
import { MyChildren } from './my-children';

/**
 * The core start page in the signed-in shell (board Home, without the sections of later slices):
 * today on the server's clock, the greeting, a guardian's children (MyChildren), the school and the
 * account's address with the way to the own appearance (board Home, *Konto*). Its data is WhoAmI; the route is reached only with a session (app.routes.ts).
 */
@Component({
  selector: 'sk-start-page',
  imports: [RouterLink, Button, Card, MyChildren],
  templateUrl: './start.page.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StartPage {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
  protected readonly session = inject(SessionStore);
  /** A guardian sees her children (in the guardian's view or with that role among others). */
  protected readonly guardian = computed(() => this.session.roles().includes(Role.ROLE_GUARDIAN));
  protected readonly today = computed(() => {
    const today = this.session.me()?.today;
    return today ? longDate(today, this.i18n.locale()) : '';
  });
}
