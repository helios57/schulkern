import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { SafetySettings } from '../../../gen/schulkern/safety/v1/missing';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { shellDictionary } from '../../core/shell/shell.i18n';
import { MissingApi } from './missing.api';
import { missingDictionary } from './missing.i18n';
import { MissingSettingsPage } from './missing-settings.page';
import { missingSettingsRoutes } from './safety.routes';

// Nothing typed is lost without a question: not by another page, a sign-out or a closed window (core/leave).
describe('who is told of a missing child', () => {
  it('asks before a changed setting is lost', async () => {
    expect(missingSettingsRoutes[0]!.canDeactivate).toHaveLength(1);
    const settings = () => Promise.resolve(SafetySettings.fromPartial({ parentsWait: true, takeOverMinutes: 5 }));
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        {
          provide: SessionStore,
          useValue: {
            view: signal(Role.ROLE_SCHOOL_ADMIN),
            features: signal([]),
            chores: signal(false),
            connected: signal(true),
            me: signal({ today: { year: 2027, month: 1, day: 11 } }),
          },
        },
        { provide: MissingApi, useValue: { changes: signal(0), settings } },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('settings', settingsDictionary);
    await i18n.register('shell', shellDictionary);
    await i18n.register('missing', missingDictionary);
    const fixture = TestBed.createComponent(MissingSettingsPage);
    fixture.autoDetectChanges();
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLInputElement>(`[data-e2e="${id}"]`);
    const settle = async () => {
      for (let i = 0; i < 4; i++) await fixture.whenStable();
    };
    await settle();
    // An open form without a change holds nobody.
    expect(fixture.componentInstance.mayLeave()).toBe(true);
    at('missing.settings.minutes')!.value = '12';
    at('missing.settings.minutes')!.dispatchEvent(new Event('input'));
    await settle();
    for (const [answer, leaves] of [
      ['stay', false],
      ['go', true],
    ] as const) {
      const left = fixture.componentInstance.mayLeave();
      await settle();
      at(`shell.leave.${answer}`)!.click();
      expect(await left).toBe(leaves);
      await settle();
      // What was typed stays, or is given up.
      expect(at('missing.settings.minutes') === null).toBe(leaves);
    }
  });
});
