import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Card } from '../../ui/card';
import { Icon } from '../../ui/icon';
import { longDate } from '../format/local-date';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { School } from '../school';
import { ReportSlot } from '../people/report-slot';
import { MyChildren } from './my-children';

/**
 * The core start page in the signed-in shell (board Home, without the sections of later slices):
 * today on the server's clock, the greeting, a guardian's children (MyChildren), her open fields of the year reports for whoever writes in them, the school and the
 * account's address with the way to the own appearance (board Home, *Konto*). Its data is WhoAmI; the route is reached only with a session (app.routes.ts).
 */
@Component({
  selector: 'sk-start-page',
  imports: [RouterLink, Button, Card, Icon, MyChildren, ReportSlot],
  templateUrl: './start.page.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StartPage {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
  protected readonly session = inject(SessionStore);
  /** A guardian sees her children; with several roles in the guardian's view only (UJ-11.S5). */
  protected readonly guardian = computed(() => this.session.view() === Role.ROLE_GUARDIAN);
  /** A student has the way to her own health data here (UJ-06.S61); a guardian has it at each child. */
  protected readonly health = computed(
    () => this.session.view() === Role.ROLE_STUDENT_OS && this.session.features().includes('health'),
  );
  protected readonly today = computed(() => {
    const today = this.session.me()?.today;
    return today ? longDate(today, this.i18n.locale()) : '';
  });
}
