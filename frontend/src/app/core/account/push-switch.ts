import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { PushDevice } from './push-device';

const HURDLES: Readonly<Record<string, I18nKey>> = {
  none: 'account.push.unsupported',
  denied: 'account.push.denied',
};

/** The switch *Push auf diesem Gerät* in *Benachrichtigungen* (board Account; UJ-04.S11). */
@Component({
  selector: 'sk-push-switch',
  imports: [Icon],
  template: `
    <label class="sk-switch">
      <input
        #box
        type="checkbox"
        [checked]="device.on()"
        [disabled]="busy() || (!!device.hurdle() && !device.on())"
        (change)="toggle(box)"
        data-e2e="account.push"
      /><span></span
      ><span class="sk-ac-device-text"
        ><span class="sk-strong sk-sm">{{ i18n.t('account.push.title') }}</span
        ><span class="sk-xs sk-muted">{{ i18n.t('account.push.text') }}</span></span
      >
    </label>
    <p class="sk-xs sk-muted sk-m0" data-e2e="account.push.apple">{{ i18n.t('account.push.apple') }}</p>
    @if (hurdle(); as text) {
      <p class="sk-help sk-m0" role="note" data-e2e="account.push.hurdle">{{ text }}</p>
    }
    @if (device.refused() && !device.on()) {
      <p class="sk-help sk-m0" role="note" data-e2e="account.push.refused">{{ i18n.t('account.push.refused') }}</p>
    }
    <div class="sk-sm" role="status" data-e2e="account.push.status">{{ status() }}</div>
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="account.push.failed">
        <sk-icon name="alert" />{{ i18n.t('account.push.failed') }}
      </p>
    }
  `,
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PushSwitch {
  protected readonly i18n = inject(I18n);
  protected readonly device = inject(PushDevice);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  protected readonly status = signal('');
  protected readonly hurdle = computed(() => {
    const key = HURDLES[this.device.hurdle() ?? ''];
    return key ? this.i18n.t(key) : '';
  });

  protected async toggle(box: HTMLInputElement): Promise<void> {
    const on = box.checked;
    this.busy.set(true);
    this.failed.set(false);
    this.status.set('');
    try {
      if (!on) await this.device.switchOff();
      // Without a yes there is a hurdle that says so, or she has only closed the browser's question.
      else if (!(await this.device.switchOn()) && !this.device.hurdle())
        this.status.set(this.i18n.t('account.push.dismissed'));
      if (this.device.on() === on)
        this.status.set(this.i18n.t(on ? 'account.push.saved.on' : 'account.push.saved.off'));
    } catch (error) {
      console.warn('push was not switched', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
      // The switch shows what is, not what was clicked.
      box.checked = this.device.on();
    }
  }
}
