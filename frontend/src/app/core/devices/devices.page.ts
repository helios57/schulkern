import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject, linkedSignal, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError } from 'nggorpc';
import { ListDevicesResponse, PairedDevice } from '../../../gen/schulkern/account/v1/devices';
import { BackLink } from '../back-link';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { browserName, deviceName } from '../account/device-names';
import { StepUpCancelled } from '../auth/step-up';
import { I18n, I18nKey } from '../i18n/i18n';
import { value, zurichDateTime, zurichDay } from '../people/labels';
import { SaveNote } from '../settings/save-note';
import { DevicesApi } from './devices.api';

/** The names of the views a device can show, and what each shows. */
const VIEWS: Readonly<Record<string, { name: I18nKey; help: I18nKey; device: I18nKey }>> = {
  kitchen: { name: 'devices.view.kitchen', help: 'devices.view.kitchen.help', device: 'devices.view.kitchen.device' },
};

/**
 * *Geräte* of the school settings (board Devices; slice 3A.5, UJ-11.S6, E26, E27): pairing a tablet with the code it shows, the list
 * with a revocation, and the days without use after which a pairing ends. A refused code leaves the form as it is.
 */
@Component({
  selector: 'sk-devices-page',
  imports: [Button, Field, Icon, Input, RouterLink, SaveNote, BackLink],
  providers: [DevicesApi],
  templateUrl: './devices.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DevicesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DevicesApi);
  protected readonly value = value;
  protected readonly address = inject(DOCUMENT).location.host + '/device';

  protected readonly data = signal<ListDevicesResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly form = signal(false);
  protected readonly code = signal('');
  protected readonly name = signal('');
  protected readonly scope = signal('');
  protected readonly codeError = signal(false);
  protected readonly nameError = signal(false);
  protected readonly busy = signal(false);
  private readonly note = signal('');
  private readonly error = signal('');
  /** Whose button the note belongs to: the pairing form, the list or the days. */
  private readonly at = signal<'form' | 'list' | 'days'>('list');
  /** The device whose revocation is being confirmed. */
  protected readonly asking = signal('');
  protected readonly days = linkedSignal(() => String(this.data()?.days ?? ''));
  protected readonly daysError = signal(false);
  protected readonly minutes = linkedSignal(() => String(this.data()?.personMinutes ?? ''));
  protected readonly minutesError = signal(false);

  constructor() {
    this.api.list().then(
      (list) => this.data.set(list),
      () => this.failed.set(true),
    );
  }

  protected noteAt(at: string): string {
    return this.at() === at ? this.note() : '';
  }

  protected errorAt(at: string): string {
    return this.at() === at ? this.error() : '';
  }

  protected viewName(scope: string): string {
    const view = VIEWS[scope];
    return view ? this.i18n.t(view.name) : scope;
  }

  protected viewHelp(scope: string): string {
    const view = VIEWS[scope];
    return view ? this.i18n.t(view.help) : '';
  }

  protected meta(d: PairedDevice): string {
    const paired = this.i18n.t('devices.paired', { day: zurichDay(d.pairedAt), name: d.pairedByName || '–' });
    return [
      this.i18n.t('devices.viewOf', { view: this.viewName(d.scope) }),
      this.i18n.t('devices.on', {
        device: deviceName(this.i18n, d.device),
        browser: browserName(this.i18n, d.browser),
      }),
      paired,
      this.i18n.t('devices.seen', { at: zurichDateTime(d.lastSeenAt) }),
    ].join(' · ');
  }

  protected open(): void {
    const scope = this.data()?.scopes[0] ?? '';
    const view = VIEWS[scope];
    this.scope.set(scope);
    this.name.set(view ? this.i18n.t(view.device) : '');
    this.code.set('');
    this.codeError.set(false);
    this.nameError.set(false);
    this.note.set('');
    this.form.set(true);
  }

  protected async pair(event: Event): Promise<void> {
    event.preventDefault();
    const name = this.name().trim();
    this.nameError.set(name === '');
    this.codeError.set(this.code().trim() === '');
    if (this.nameError() || this.codeError()) return;
    await this.run(
      'form',
      () => this.api.pair(this.code(), name, this.scope()),
      () => {
        this.form.set(false);
        this.at.set('list');
        this.note.set(this.i18n.t('devices.done.paired', { name }));
      },
    );
  }

  protected revoke(d: PairedDevice): Promise<void> {
    return this.run(
      'list',
      () => this.api.revoke(d.id),
      () => {
        this.asking.set('');
        this.note.set(this.i18n.t('devices.done.revoked', { name: d.name }));
      },
    );
  }

  protected async save(): Promise<void> {
    const days = Number(this.days());
    this.daysError.set(!Number.isInteger(days) || days < 1 || days > 365);
    const minutes = Number(this.minutes());
    this.minutesError.set(!Number.isInteger(minutes) || minutes < 5 || minutes > 240);
    if (this.daysError() || this.minutesError()) return;
    await this.run(
      'days',
      () => this.api.days(days, minutes),
      () => this.note.set(this.i18n.t('devices.done.saved')),
    );
  }

  private async run(
    at: 'form' | 'list' | 'days',
    work: () => Promise<ListDevicesResponse>,
    done: () => void,
  ): Promise<void> {
    if (this.busy()) return;
    this.at.set(at);
    this.busy.set(true);
    this.error.set('');
    this.note.set('');
    try {
      this.data.set(await work());
      done();
    } catch (e) {
      if (e instanceof StepUpCancelled) return;
      if (e instanceof GrpcError && e.message === 'code') this.codeError.set(true);
      else if (e instanceof GrpcError && e.message === 'too_many_codes') this.error.set(this.i18n.t('devices.tooMany'));
      else this.error.set(this.i18n.t('devices.failed'));
    } finally {
      this.busy.set(false);
    }
  }
}
