import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { of, throwError } from 'rxjs';
import { GuardianFlags } from '../../../gen/schulkern/core/v1/people';
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from '../people/people.i18n';
import { GuardianDefaultsCard } from './guardian-defaults-card';
import { settingsDictionary } from './settings.i18n';

// UJ-10.S52: the rights the school proposes for a new person.
describe('GuardianDefaultsCard', () => {
  it('saves what was ticked, and keeps it when another admin was faster', async () => {
    const store = { flags: {} as Partial<GuardianFlags>, stale: true, down: false };
    const sent: { flags: GuardianFlags; opened: GuardianFlags; idempotencyKey: string }[] = [];
    const transport = {
      request: (
        _service: unknown,
        method: { name: string },
        request: { flags: GuardianFlags; opened: GuardianFlags; idempotencyKey: string },
      ) => {
        if (method.name !== 'SaveGuardianDefaults') return of({ flags: GuardianFlags.fromPartial(store.flags) });
        sent.push(request);
        if (store.down) return throwError(() => new GrpcError(GrpcStatus.UNAVAILABLE, 'down'));
        return store.stale ? throwError(() => new GrpcError(GrpcStatus.ABORTED, 'stale')) : of({});
      },
    };
    TestBed.configureTestingModule({
      providers: [{ provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } }],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('people', peopleDictionary);
    await i18n.register('settings', settingsDictionary);
    const fixture = TestBed.createComponent(GuardianDefaultsCard);
    fixture.autoDetectChanges();
    const el: HTMLElement = fixture.nativeElement;
    const at = <T extends HTMLElement = HTMLElement>(id: string) =>
      el.querySelector<T>(`[data-e2e="settings.guardianDefaults.${id}"]`)!;
    const settle = async () => {
      for (let i = 0; i < 4; i++) await fixture.whenStable();
    };
    const save = async () => {
      el.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }));
      await settle();
    };
    await settle();
    expect(at('now').textContent).toBe('keine');
    at('edit').click();
    await settle();
    at('pickup').click();
    store.flags = { billing: true };
    await save();
    expect(at<HTMLInputElement>('pickup').checked).toBe(true);
    expect(at<HTMLButtonElement>('save').disabled).toBe(true);
    expect(at('failed').textContent).not.toBe('');
    [...el.querySelectorAll('button')].find((b) => b.textContent.includes('Neuen Stand laden'))!.click();
    await settle();
    expect([at<HTMLInputElement>('pickup').checked, at<HTMLInputElement>('billing').checked]).toEqual([false, true]);
    store.stale = false;
    at('pickup').click();
    await save();
    expect(at('now').textContent).toBe('Rechnungen, Abholen');
    expect(sent.map((s) => s.opened.billing)).toEqual([false, true]);
    // The answer is lost: the same again is the same command, another tick another one, so it is never answered with what was saved before.
    store.down = true;
    at('edit').click();
    await settle();
    await save();
    await save();
    at('custody').click();
    await save();
    const keys = sent.slice(2).map((s) => s.idempotencyKey);
    expect([keys[0] === keys[1], keys[1] === keys[2]]).toEqual([true, false]);
  });
});
