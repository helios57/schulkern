import { ChangeDetectionStrategy, Component, OnInit, inject, signal } from '@angular/core';
import { I18n } from '../i18n/i18n';
import { Button } from '../../ui/button';
import { Card } from '../../ui/card';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';

type State = 'checking' | 'ready' | 'unavailable';

/**
 * The start page of the empty shell (slice K1): it asks the server whether the installation is
 * ready (GET /readyz: database reachable, schema current) and shows the answer. The login page
 * replaces it in slice K2.
 */
@Component({
  selector: 'sk-start-page',
  imports: [Button, Card, Chip, Icon],
  templateUrl: './start.page.html',
  host: { class: 'sk-narrow' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StartPage implements OnInit {
  protected readonly i18n = inject(I18n);
  protected readonly state = signal<State>('checking');

  ngOnInit(): void {
    void this.check();
  }

  protected async check(): Promise<void> {
    this.state.set('checking');
    try {
      const response = await fetch('/readyz', { cache: 'no-store' });
      this.state.set(response.ok ? 'ready' : 'unavailable');
    } catch {
      this.state.set('unavailable');
    }
  }
}
