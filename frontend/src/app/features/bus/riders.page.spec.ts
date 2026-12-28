import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  BusDirection,
  ListBusRidersResponse,
  ListBusRoutesResponse,
  SetStudentRidesRequest,
  SetStudentRidesResponse,
} from '../../../gen/schulkern/bus/v1/routes';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { peopleDictionary } from '../../core/people/people.i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { shellDictionary } from '../../core/shell/shell.i18n';
import { BusApi } from './bus.api';
import { busDictionary } from './bus.i18n';
import { busRoutes } from './bus.routes';
import { BusRidersPage } from './riders.page';

// UJ-03.E71: a full trip asks for a reason, and the reason is for the trips that were read.
describe('BusRidersPage', () => {
  async function render(answer: (r: Partial<SetStudentRidesRequest>) => Promise<SetStudentRidesResponse>) {
    const stops = [{ id: 'dorf', name: 'Dorfplatz', outTime: '07:28', homeTime: '16:02' }];
    const days = [1, 2, 3, 4, 5];
    const routes = ListBusRoutesResponse.fromPartial({
      routes: [
        {
          id: 'nord',
          name: 'Route Nord',
          seats: 1,
          timetables: [{ outWeekdays: days, arrivesAt: '07:50', homeWeekdays: days, departsAt: '15:50', stops }],
        },
      ],
    });
    const riders = ListBusRidersResponse.fromPartial({
      riders: [{ studentId: 'leo', studentName: 'Leo Keller', className: '3./4. Klasse' }],
      years: [{ firstDay: { year: 2026, month: 8, day: 17 }, lastDay: { year: 2027, month: 7, day: 2 } }],
    });
    const sent: Partial<SetStudentRidesRequest>[] = [];
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        {
          provide: SessionStore,
          useValue: {
            view: signal(Role.ROLE_SECRETARY),
            features: signal(['bus']),
            chores: signal(false),
            connected: signal(true),
            me: signal({ today: { year: 2027, month: 1, day: 11 } }),
          },
        },
        {
          provide: BusApi,
          useValue: {
            changes: signal(0),
            riders: () => Promise.resolve(riders),
            routes: () => Promise.resolve(routes),
            setRides: (r: Partial<SetStudentRidesRequest>) => {
              sent.push(r);
              return answer(r);
            },
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('people', peopleDictionary);
    await i18n.register('settings', settingsDictionary);
    await i18n.register('shell', shellDictionary);
    await i18n.register('bus', busDictionary);
    const fixture = TestBed.createComponent(BusRidersPage);
    fixture.autoDetectChanges();
    const settle = async () => {
      for (let i = 0; i < 6; i++) await fixture.whenStable();
    };
    await settle();
    const at = <T extends HTMLElement = HTMLElement>(id: string) =>
      (fixture.nativeElement as HTMLElement).querySelector<T>(`[data-e2e="${id}"]`);
    const type = async (id: string, text: string, event = 'input') => {
      const field = at<HTMLInputElement>(id)!;
      field.value = text;
      field.dispatchEvent(new Event(event));
      await settle();
    };
    const click = async (id: string) => {
      at(id)!.click();
      await settle();
    };
    await type('bus.riders.search', 'Leo');
    await click('bus.rider.edit');
    return { at, type, click, sent, settle, page: fixture.componentInstance };
  }

  it('asks before the changed week of a child is lost, by another page or a sign-out', async () => {
    expect(busRoutes[0]!.canDeactivate).toHaveLength(1);
    const { at, type, click, settle, page } = await render(() => Promise.reject(new Error('not saved here')));
    expect(page.mayLeave()).toBe(true);
    await type('bus.rider.message', 'Ab Montag');
    let left = page.mayLeave();
    await settle();
    await click('shell.leave.stay');
    expect(await left).toBe(false);
    expect(at<HTMLInputElement>('bus.rider.message')!.value).toBe('Ab Montag');
    left = page.mayLeave();
    await settle();
    await click('shell.leave.go');
    expect(await left).toBe(true);
    await settle();
    expect(at('bus.rider.form')).toBeNull();
  });

  it('asks again when other trips are full than those the reason was given for', async () => {
    const full = (weekday: number, key: string) =>
      SetStudentRidesResponse.fromPartial({
        overSeats: [
          { routeName: 'Route Nord', weekday, direction: BusDirection.BUS_DIRECTION_OUT, riders: 2, seats: 1 },
        ],
        overKey: key,
      });
    const page = await render((r) =>
      Promise.resolve(
        (r.rides ?? []).length === 1
          ? full(1, 'monday')
          : r.overKey === 'both'
            ? SetStudentRidesResponse.fromPartial({ rider: { studentId: 'leo' } })
            : full(2, 'both'),
      ),
    );
    await page.type('bus.rider.out-1', 'dorf', 'change');
    await page.click('bus.rider.save');
    await page.type('bus.over.reason', 'Geschwister fahren mit');
    await page.type('bus.rider.out-2', 'dorf', 'change');
    await page.click('bus.rider.save');
    expect(page.sent.map((r) => [r.overrideReason, r.overKey])).toEqual([
      ['', ''],
      ['', ''],
    ]);
    expect(page.at<HTMLInputElement>('bus.over.reason')!.value).toBe('');
    await page.type('bus.over.reason', 'Beide Tage');
    await page.click('bus.rider.save');
    expect([page.sent[2]!.overrideReason, page.sent[2]!.overKey]).toEqual(['Beide Tage', 'both']);
    expect(page.at('bus.rider.form')).toBeNull();
  });

  it('says that somebody else has to do it, and not why', async () => {
    const page = await render(() => Promise.reject(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'student')));
    await page.type('bus.rider.out-1', 'dorf', 'change');
    await page.click('bus.rider.save');
    expect(page.at('bus.rider.failed')!.textContent).toContain('jemand anderes im Sekretariat');
  });
});
