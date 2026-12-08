import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { AccountServiceDefinition } from '../../../gen/schulkern/account/v1/account';
import { Button } from '../../ui/button';
import { Card } from '../../ui/card';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { Appearance, Contrast, Prefs, Scheme, TextSize } from '../appearance/appearance';
import { LanguageSwitch } from '../appearance/language-switch';
import { toWire } from '../appearance/wire';
import { I18n, I18nKey, Locale } from '../i18n/i18n';

const MODES: readonly { value: Scheme; key: I18nKey }[] = [
  { value: 'device', key: 'account.appearance.mode.device' },
  { value: 'light', key: 'account.appearance.mode.light' },
  { value: 'dark', key: 'account.appearance.mode.dark' },
];

const SIZES: readonly { value: TextSize; key: I18nKey }[] = [
  { value: '100', key: 'account.appearance.text.100' },
  { value: '112', key: 'account.appearance.text.112' },
  { value: '125', key: 'account.appearance.text.125' },
];

/**
 * Darstellung (board Appearance; UJ-11.S8, S13, E9): scheme, high contrast, text size and language.
 * A choice applies at once on this device and is then saved with the person
 * (AccountService.SetAppearance), so her other devices follow live and every new one starts with it.
 * Choices made while a save runs are sent together afterwards; the last one wins.
 */
@Component({
  selector: 'sk-appearance-page',
  imports: [Button, Card, Chip, Icon, LanguageSwitch],
  templateUrl: './appearance.page.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AppearancePage {
  protected readonly i18n = inject(I18n);
  protected readonly appearance = inject(Appearance);
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();

  protected readonly modes = MODES;
  protected readonly sizes = SIZES;
  protected readonly status = signal<'idle' | 'saved' | 'failed'>('idle');
  private saving = false;
  private dirty = false;

  protected scheme(scheme: Scheme): Promise<void> {
    return this.set({ scheme });
  }

  protected contrast(high: boolean): Promise<void> {
    const contrast: Contrast = high ? 'high' : 'normal';
    return this.set({ contrast });
  }

  protected text(text: TextSize): Promise<void> {
    return this.set({ text });
  }

  protected locale(locale: Locale): Promise<void> {
    return this.set({ locale });
  }

  private async set(change: Partial<Prefs>): Promise<void> {
    await this.appearance.choose(change);
    await this.save();
  }

  /** Saves what applies now; a save that is running sends the newest choice when it is done. */
  private async save(): Promise<void> {
    if (this.saving) {
      this.dirty = true;
      return;
    }
    this.saving = true;
    try {
      do {
        this.dirty = false;
        const answer = await firstValueFrom(
          this.transport.request(
            AccountServiceDefinition,
            AccountServiceDefinition.methods.setAppearance,
            toWire(this.appearance.prefs()),
          ),
        );
        this.appearance.hold(answer.saved?.version ?? 0n);
      } while (this.dirty);
      this.status.set('saved');
    } catch (error) {
      console.warn('The appearance was not saved', error);
      this.status.set('failed');
    } finally {
      this.saving = false;
    }
  }
}
