import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { ListDevicesResponse } from '../../../gen/schulkern/account/v1/devices';
import { accountDictionary } from '../account/account.i18n';
import { StepUpCancelled } from '../auth/step-up';
import { I18n } from '../i18n/i18n';
import { DevicesApi } from './devices.api';
import { devicesDictionary } from './devices.i18n';
import { DevicesPage } from './devices.page';

const list = (paired: boolean, days = 90, personMinutes = 15): ListDevicesResponse => ({
  devices: paired
    ? [
        {
          id: 'd1',
          name: 'Küchentablet',
          scope: 'kitchen',
          pairedByName: 'Karin Tobler',
          pairedAt: new Date('2026-11-16T09:00:00Z'),
          device: 'IPAD',
          browser: 'SAFARI',
          lastSeenAt: new Date('2026-11-17T06:52:00Z'),
        },
      ]
    : [],
  scopes: ['kitchen'],
  days,
  personMinutes,
});

describe('DevicesPage', () => {
  async function render(pair: () => Promise<ListDevicesResponse>) {
    const api = {
      list: () => Promise.resolve(list(false)),
      pair,
      revoke: () => Promise.resolve(list(false)),
      days: (n: number, minutes: number) => Promise.resolve(list(false, n, minutes)),
    };
    TestBed.configureTestingModule({ providers: [provideRouter([])] });
    TestBed.overrideComponent(DevicesPage, { set: { providers: [{ provide: DevicesApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('devices', devicesDictionary);
    await i18n.register('account', accountDictionary);
    const fixture = TestBed.createComponent(DevicesPage);
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
    const settle = async () => {
      for (let i = 0; i < 20; i++) await Promise.resolve();
      await fixture.whenStable();
    };
    const press = async (id: string) => {
      at(id)!.click();
      await settle();
    };
    const type = async (id: string, text: string) => {
      const input = at(id) as HTMLInputElement;
      input.value = text;
      input.dispatchEvent(new Event('input'));
      await settle();
    };
    await settle();
    return { at, press, type };
  }

  it('pairs with the code, names the device and takes it back', async () => {
    const { at, press, type } = await render(() => Promise.resolve(list(true)));
    expect(at('devices.none')!.textContent).toBe('Noch kein Gerät gekoppelt.');
    await press('devices.pair');
    expect((at('devices.form.name') as HTMLInputElement).value).toBe('Küchentablet');
    // Nobody reads a code out to somebody who asks for it, and whoever pairs knows what the view shows.
    expect(at('devices.form')!.textContent).toContain(
      'Nur einen Code eingeben, den du auf dem Gerät der Schule vor dir siehst.',
    );
    expect(at('devices.form')!.textContent).toContain('Allergiehinweise');
    await type('devices.form.code', 'K7Q-4MXD');
    await press('devices.form.save');
    expect(at('devices.note')!.textContent).toBe('Küchentablet ist gekoppelt.');
    expect(at('devices.row')!.textContent).toContain(
      'Ansicht Küche · iPad, Safari · gekoppelt am 16.11.2026 von Karin Tobler',
    );
    await press('devices.revoke');
    await press('devices.revoke.yes');
    expect(at('devices.note')!.textContent).toBe('Küchentablet ist widerrufen.');
  });

  it('keeps the form after a refused code and after Abbrechen at the second factor', async () => {
    let answer: Error = new GrpcError(GrpcStatus.INVALID_ARGUMENT, 'code');
    const { at, press, type } = await render(() => Promise.reject(answer));
    await press('devices.pair');
    await press('devices.form.save');
    expect(at('devices.form')!.textContent).toContain('Dieser Code gilt nicht oder ist abgelaufen.');
    await type('devices.form.code', 'K7Q-4MXB');
    await press('devices.form.save');
    expect(at('devices.form')!.textContent).toContain('Dieser Code gilt nicht oder ist abgelaufen.');
    expect((at('devices.form.code') as HTMLInputElement).value).toBe('K7Q-4MXB');
    answer = new StepUpCancelled();
    await type('devices.form.code', 'K7Q-4MXD');
    await press('devices.form.save');
    expect(at('devices.form.error')).toBeNull();
    expect(at('devices.form')).not.toBeNull();
  });

  it('takes 1 to 365 days', async () => {
    const { at, press, type } = await render(() => Promise.resolve(list(true)));
    await type('devices.days', '0');
    await press('devices.days.save');
    expect(at('devices.days.note')!.textContent).toBe('');
    await type('devices.days', '30');
    await type('devices.minutes', '4');
    await press('devices.days.save');
    expect(at('devices.days.note')!.textContent).toBe('');
    await type('devices.minutes', '20');
    await press('devices.days.save');
    expect(at('devices.days.note')!.textContent).toBe('Gespeichert.');
    expect((at('devices.minutes') as HTMLInputElement).value).toBe('20');
  });
});
