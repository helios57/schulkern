import { ChangeDetectionStrategy, Component, OnInit, inject, signal } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { I18n } from '../i18n/i18n';
import { NavigationNote } from '../navigation-note';
import { School } from '../school';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { SchoolLogo } from '../school-logo';
import { Person, homeOf } from './auth.service';
import { SignIn } from './sign-in';

type State = 'checking' | 'confirm' | 'expired' | 'failed';

/**
 * The page a sign-in link opens (board LoginSent, states "link opened" and "link expired"). The
 * token is the fragment of the address, which is never sent to a server by itself. Opening the page
 * only asks whose link it is; the click on "Anmelden" redeems it (UJ-01.S6), so a mail scanner that
 * opens the link cannot use it up. An unknown, used or expired link shows the expired state (UJ-01.E6).
 */
@Component({
  selector: 'sk-login-confirm-page',
  imports: [Button, Icon, RouterLink, SchoolLogo],
  templateUrl: './login-confirm.page.html',
  host: { class: 'sk-auth sk-auth--tight' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LoginConfirmPage implements OnInit {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
  private readonly signIn = inject(SignIn);
  protected readonly navigation = inject(NavigationNote);
  private readonly route = inject(ActivatedRoute).snapshot;
  private readonly token = this.route.fragment ?? '';
  /** The link of a recovery (UJ-11.S3): it says what happened, and an old one leads to the school office. */
  protected readonly recovery = this.route.data['recovery'] === true;

  protected readonly state = signal<State>('checking');
  protected readonly person = signal<Person | null>(null);
  protected readonly signingIn = signal(false);
  protected readonly done = signal(false);

  ngOnInit(): void {
    void this.check();
  }

  private async check(): Promise<void> {
    try {
      const person = this.token ? await this.signIn.checkLink(this.token) : null;
      this.person.set(person);
      this.state.set(person ? 'confirm' : 'expired');
    } catch {
      this.state.set('failed');
    }
  }

  protected async confirm(event: Event): Promise<void> {
    event.preventDefault();
    if (this.signingIn()) return;
    this.signingIn.set(true);
    try {
      const person = await this.signIn.confirmLink(this.token);
      if (person) {
        this.done.set(true);
        // A staff session goes on to its second factor (UJ-01.S3, S9).
        await this.navigation.goTo(homeOf(person), { replaceUrl: true });
      } else {
        // Used or expired between opening the page and the click.
        this.state.set('expired');
      }
    } catch {
      this.state.set('failed');
    } finally {
      this.signingIn.set(false);
    }
  }
}
