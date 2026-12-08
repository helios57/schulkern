import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { Router } from '@angular/router';
import { AuthService } from '../auth/auth.service';
import { I18n } from '../i18n/i18n';
import { School } from '../school';
import { Button } from '../../ui/button';
import { Card } from '../../ui/card';
import { Icon } from '../../ui/icon';

/**
 * What a signed-in person sees at "/" in slice K2: who is signed in, and the way out. The
 * signed-in shell with its navigation and the role's start page replace it in slice K3. The route
 * is guarded: without a session the login page opens instead (app.routes.ts).
 */
@Component({
  selector: 'sk-start-page',
  imports: [Button, Card, Icon],
  templateUrl: './start.page.html',
  host: { class: 'sk-narrow' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StartPage {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
  protected readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  protected readonly leaving = signal(false);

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
