import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { RouterOutlet } from '@angular/router';
import { AuthService } from '../auth/auth.service';
import { OtherAccount } from './other-account';

/** The bare shell of the pages before sign-in (Login, LoginSent, Invite, Totp): one main region. */
@Component({
  selector: 'sk-bare',
  imports: [OtherAccount, RouterOutlet],
  template: `
    <div class="sk-app sk-app--bare">
      <main class="sk-main" data-e2e="shell.main">
        <sk-other-account [name]="auth.person()?.name ?? ''" />
        <router-outlet />
      </main>
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Bare {
  protected readonly auth = inject(AuthService);
}
