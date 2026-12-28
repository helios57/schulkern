import { Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Route, provideRouter } from '@angular/router';
import { ListCareOffersResponse } from '../../../gen/schulkern/care/v1/offers';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { shellDictionary } from '../../core/shell/shell.i18n';
import { CareApi } from './care.api';
import { careDictionary } from './care.i18n';
import { careSettingsRoutes } from './care.routes';
import { CareOffersPage } from './offers.page';

// Nothing typed is lost without a question: not by another page, a sign-out or a closed window (core/leave).
describe('the groups of the care', () => {
  async function asks(
    route: Route,
    page: Type<{ mayLeave(): Promise<boolean> | boolean }>,
    api: object,
    opener: string,
    field: string,
  ) {
    expect(route.canDeactivate).toHaveLength(1);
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
        { provide: CareApi, useValue: { changes: signal(0), ...api } },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('settings', settingsDictionary);
    await i18n.register('shell', shellDictionary);
    await i18n.register('care', careDictionary);
    const fixture = TestBed.createComponent(page);
    fixture.autoDetectChanges();
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLInputElement>(`[data-e2e="${id}"]`);
    const settle = async () => {
      for (let i = 0; i < 4; i++) await fixture.whenStable();
    };
    await settle();
    at(opener)!.click();
    await settle();
    // An open form without a change holds nobody.
    expect(fixture.componentInstance.mayLeave()).toBe(true);
    at(field)!.value = 'Neu';
    at(field)!.dispatchEvent(new Event('input'));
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
      expect(at(field) === null).toBe(leaves);
    }
  }

  it('asks before a typed group is lost', async () => {
    const offers = () => Promise.resolve(ListCareOffersResponse.fromPartial({}));
    await asks(careSettingsRoutes[0]!, CareOffersPage, { offers }, 'care.offer.add', 'care.offer.name');
  });
});
