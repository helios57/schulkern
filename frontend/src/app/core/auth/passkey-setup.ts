import { ChangeDetectionStrategy, Component, inject, output, signal } from '@angular/core';
import { I18n } from '../i18n/i18n';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { Passkeys } from './passkeys';

/**
 * Setting up a passkey outside the portal (slice 5C.1): the method step of an invitation (board Invite,
 * *Passkey*) and *Lieber einen Passkey einrichten* of the second factor's set-up (board Totp). It asks for a
 * name, lets the device do the rest and hands on the recovery codes a staff member gets with it.
 */
@Component({
  selector: 'sk-passkey-setup',
  imports: [Button, Field, Icon, Input],
  template: `
    <div class="sk-vstack sk-vstack--tight">
      <h1 class="sk-h1" data-e2e="auth.passkey.title">{{ i18n.t('auth.setup.passkey.title') }}</h1>
      <p class="sk-muted sk-m0">{{ i18n.t('auth.setup.passkey.lead') }}</p>
    </div>
    <form class="sk-auth-group" novalidate (submit)="save($event)">
      <sk-field
        [label]="i18n.t('auth.setup.passkey.label')"
        [help]="i18n.t('auth.setup.passkey.label.help')"
        [error]="problem() === 'label' ? i18n.t('auth.setup.passkey.label.missing') : undefined"
      >
        <input
          #name
          skInput
          type="text"
          name="passkey-label"
          autocomplete="off"
          [value]="label()"
          (input)="label.set(name.value)"
          data-e2e="auth.passkey.label"
        />
      </sk-field>
      @if (problem(); as p) {
        @if (p !== 'label') {
          <p class="sk-error sk-m0" role="alert" data-e2e="auth.passkey.problem">
            <sk-icon name="alert" />
            {{
              i18n.t(
                p === 'refused'
                  ? 'auth.setup.passkey.refused'
                  : p === 'known'
                    ? 'auth.setup.passkey.known'
                    : p === 'expired'
                      ? 'auth.passkey.expired'
                      : 'auth.failed'
              )
            }}
          </p>
        }
      }
      <button
        skButton
        variant="primary"
        type="submit"
        block
        [disabled]="busy()"
        [attr.aria-busy]="busy() ? 'true' : null"
        data-e2e="auth.passkey.save"
      >
        {{ i18n.t('auth.setup.passkey.save') }}
      </button>
    </form>
  `,
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PasskeySetup {
  protected readonly i18n = inject(I18n);
  private readonly passkeys = inject(Passkeys);

  /** The passkey is stored; the recovery codes of a staff member's set-up, empty for everyone else. */
  readonly stored = output<string[]>();

  protected readonly label = signal('');
  protected readonly busy = signal(false);
  protected readonly problem = signal<'label' | 'refused' | 'known' | 'expired' | 'failed' | null>(null);

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    if (this.busy()) return;
    const label = this.label().trim();
    if (label === '' || [...label].length > 60) {
      this.problem.set('label');
      return;
    }
    this.busy.set(true);
    this.problem.set(null);
    try {
      const answer = await this.passkeys.add(label);
      if (answer.ok) this.stored.emit(answer.codes);
      else if (answer.problem === 'unverified') this.problem.set('refused');
      else if (answer.problem === 'known' || answer.problem === 'expired') this.problem.set(answer.problem);
      else this.problem.set('failed');
    } catch {
      this.problem.set('failed');
    } finally {
      this.busy.set(false);
    }
  }
}
