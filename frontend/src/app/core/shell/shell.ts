import { ChangeDetectionStrategy, Component, ElementRef, computed, inject, signal, viewChild } from '@angular/core';
import { Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { ConnectionState } from 'nggorpc';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Icon } from '../../ui/icon';
import { AuthService } from '../auth/auth.service';
import { I18n, I18nKey } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { School } from '../school';

/** The label of each role (role switcher, account menu). */
export const ROLE_KEYS: Readonly<Record<Role, I18nKey | undefined>> = {
  [Role.ROLE_UNSPECIFIED]: undefined,
  [Role.UNRECOGNIZED]: undefined,
  [Role.ROLE_GUARDIAN]: 'shell.role.GUARDIAN',
  [Role.ROLE_STUDENT_OS]: 'shell.role.STUDENT_OS',
  [Role.ROLE_TEACHER]: 'shell.role.TEACHER',
  [Role.ROLE_SECRETARY]: 'shell.role.SECRETARY',
  [Role.ROLE_KITCHEN_STAFF]: 'shell.role.KITCHEN_STAFF',
  [Role.ROLE_CARE_STAFF]: 'shell.role.CARE_STAFF',
  [Role.ROLE_BUS_DRIVER]: 'shell.role.BUS_DRIVER',
  [Role.ROLE_FINANCE_ADMIN]: 'shell.role.FINANCE_ADMIN',
  [Role.ROLE_SCHOOL_ADMIN]: 'shell.role.SCHOOL_ADMIN',
  [Role.ROLE_DPO_AUDITOR]: 'shell.role.DPO_AUDITOR',
};

/**
 * The signed-in shell (design/README §5, boards Home and every signed-in board): the brand with the
 * school's name and the account menu (name, role, the role switcher for a person with several roles,
 * sign-out), the navigation (bottom bar < 700 px, icon rail, sidebar ≥ 1024 px with the person at
 * its foot) and the system banner for the connection. Its data is WhoAmI (SessionStore). The
 * navigation holds the destinations that exist: Start; account, appearance and the features'
 * entries come with their slices.
 */
@Component({
  selector: 'sk-shell',
  imports: [RouterOutlet, RouterLink, RouterLinkActive, Icon],
  templateUrl: './shell.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Shell {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
  protected readonly session = inject(SessionStore);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly menu = viewChild<ElementRef<HTMLDetailsElement>>('menu');

  protected readonly leaving = signal(false);
  protected readonly initials = computed(() => {
    const me = this.session.me();
    return me ? (me.firstName.charAt(0) + me.lastName.charAt(0)).toUpperCase() : '';
  });
  protected readonly roleLabel = computed(() => this.label(this.session.view()));
  /** The socket is down and being restored: the system banner says so (live region). */
  protected readonly lost = computed(() => this.session.connection.state() === ConnectionState.Reconnecting);

  protected label(role: Role): string {
    const key = ROLE_KEYS[role];
    return key ? this.i18n.t(key) : '';
  }

  protected choose(role: Role): void {
    this.session.choose(role);
    this.menu()?.nativeElement.removeAttribute('open');
  }

  /** Ends the session; the server closes the socket of every tab with 1008. */
  protected async signOut(): Promise<void> {
    if (this.leaving()) return;
    this.leaving.set(true);
    try {
      await this.auth.signOut();
    } catch (error) {
      // The server did not answer: the page forgets the person anyway, and the login page says where they stand.
      console.warn('Signing out did not reach the server', error);
    } finally {
      await this.router.navigateByUrl('/login');
      this.leaving.set(false);
    }
  }
}
