import { ChangeDetectionStrategy, Component } from '@angular/core';
import { RouterOutlet } from '@angular/router';

/** The bare shell (not signed in): one main region. The signed-in shell with navigation follows in slice K3. */
@Component({
  selector: 'sk-root',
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
export class App {}
