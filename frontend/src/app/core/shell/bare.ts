import { ChangeDetectionStrategy, Component } from '@angular/core';
import { RouterOutlet } from '@angular/router';

/** The bare shell of the pages before sign-in (Login, LoginSent, Invite, Totp): one main region. */
@Component({
  selector: 'sk-bare',
  imports: [RouterOutlet],
  template: `
    <div class="sk-app sk-app--bare">
      <main class="sk-main" data-e2e="shell.main">
        <router-outlet />
      </main>
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Bare {}
