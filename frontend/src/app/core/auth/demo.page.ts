import { ChangeDetectionStrategy, Component, OnInit, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { SchoolLogo } from '../school-logo';
import { I18n, I18nKey } from '../i18n/i18n';
import { NavigationNote } from '../navigation-note';
import { School } from '../school';
import { AuthError } from './auth.service';
import { DemoProfile, SignIn } from './sign-in';

/** The label of each role name the server sends (the shell's texts, loaded before the first render). */
const ROLE_LABELS: Readonly<Record<string, I18nKey>> = {
  GUARDIAN: 'shell.role.GUARDIAN',
  STUDENT_OS: 'shell.role.STUDENT_OS',
  TEACHER: 'shell.role.TEACHER',
  SECRETARY: 'shell.role.SECRETARY',
  KITCHEN_STAFF: 'shell.role.KITCHEN_STAFF',
  CARE_STAFF: 'shell.role.CARE_STAFF',
  BUS_DRIVER: 'shell.role.BUS_DRIVER',
  FINANCE_ADMIN: 'shell.role.FINANCE_ADMIN',
  SCHOOL_ADMIN: 'shell.role.SCHOOL_ADMIN',
  DPO_AUDITOR: 'shell.role.DPO_AUDITOR',
};

/**
 * The demo start page (board Demo, UJ-13.S11): one profile per role; a click signs the visitor in as
 * that persona, without password, link or code, and opens the start page. The page exists only on a
 * demo instance (SCHULKERN_DEMO=1); the server's routes behind it too.
 */
@Component({
  selector: 'sk-demo-page',
  imports: [Button, Chip, Icon, RouterLink, SchoolLogo],
  templateUrl: './demo.page.html',
  host: { class: 'sk-auth sk-auth--demo' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DemoPage implements OnInit {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
  private readonly signIn = inject(SignIn);
  private readonly navigation = inject(NavigationNote);

  /** The profiles; null while they load. */
  protected readonly profiles = signal<DemoProfile[] | null>(null);
  protected readonly busy = signal<string | null>(null);
  protected readonly failed = signal(false);

  ngOnInit(): void {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      this.profiles.set(await this.signIn.demoProfiles());
    } catch (error) {
      console.warn('The demo profiles could not be loaded', error);
      this.profiles.set([]);
      this.failed.set(true);
    }
  }

  protected roles(profile: DemoProfile): string {
    return profile.roles.map((name) => (ROLE_LABELS[name] ? this.i18n.t(ROLE_LABELS[name]) : name)).join(', ');
  }

  protected initials(profile: DemoProfile): string {
    return profile.name
      .split(' ')
      .map((part) => part.charAt(0))
      .join('')
      .slice(0, 2)
      .toUpperCase();
  }

  protected async pick(profile: DemoProfile): Promise<void> {
    if (this.busy()) return;
    this.busy.set(profile.persona);
    this.failed.set(false);
    try {
      const person = await this.signIn.demoSignIn(profile.persona);
      if (person) {
        await this.navigation.goTo('/');
        return;
      }
      // The profile is gone (a reset is under way): the list is read again.
      this.profiles.set(await this.signIn.demoProfiles());
    } catch (error) {
      this.failed.set(error instanceof AuthError);
    } finally {
      this.busy.set(null);
    }
  }
}
