import { ChangeDetectionStrategy, Component, inject, input, output } from '@angular/core';
import { I18n } from '../i18n/i18n';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';

/** The 10 recovery codes of a new second factor, shown this one time (board Totp, "Codes einmal gezeigt"; UJ-01.S8). */
@Component({
  selector: 'sk-recovery-codes',
  imports: [Button, Icon],
  template: `
    <section class="sk-auth-section" aria-labelledby="sk-codes-title" data-e2e="auth.codes.card">
      <div class="sk-note sk-note--ok sk-sm" role="status" data-e2e="auth.setup.done">
        <sk-icon name="check" /><span>{{ i18n.t('auth.setup.done') }}</span>
      </div>
      <h1 class="sk-h2" id="sk-codes-title" data-e2e="auth.codes.title">{{ i18n.t('auth.setup.codes.title') }}</h1>
      <p class="sk-sm sk-muted sk-m0">{{ i18n.t('auth.setup.codes.once') }}</p>
      <ol class="sk-recovery-codes sk-num" data-e2e="auth.codes.list">
        @for (code of codes(); track code) {
          <li data-e2e="auth.codes.code">{{ code }}</li>
        }
      </ol>
      <button skButton variant="primary" block (click)="kept.emit()" data-e2e="auth.codes.continue">
        {{ i18n.t('auth.setup.continue') }}
      </button>
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RecoveryCodes {
  protected readonly i18n = inject(I18n);
  readonly codes = input.required<string[]>();
  /** She has put them away: the page goes on. */
  readonly kept = output<void>();
}
