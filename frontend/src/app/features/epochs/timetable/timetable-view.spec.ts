import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { GetTimetableRequest, GetTimetableResponse } from '../../../../gen/schulkern/epochs/v1/timetable';
import { I18n } from '../../../core/i18n/i18n';
import { planDictionary } from '../plan/plan.i18n';
import { TimetableApi } from './timetable.api';
import { TimetableView } from './timetable-view';

// REQ-CUST-ACAD-059, UJ-15.S58: the choice of the time grid when a timetable does not load. The grid a student picked stops being hers
// when the coach takes the unlock back, and a dropped connection must not leave her without the way to another grid.

describe('the timetable: a grid that does not load', () => {
  async function render(fail: (r: GetTimetableRequest) => unknown) {
    const changes = signal(0);
    const api = {
      changes,
      get: (r: GetTimetableRequest) => {
        const error = fail(r);
        return error
          ? Promise.reject(error as Error)
          : Promise.resolve(
              GetTimetableResponse.fromPartial({
                gridId: r.gridId || 'own',
                grids: [
                  { id: 'own', name: 'Oberstufe' },
                  { id: 'far', name: 'Mittelstufe' },
                ],
              }),
            );
      },
    };
    TestBed.configureTestingModule({ providers: [provideRouter([])] });
    TestBed.overrideComponent(TimetableView, { set: { providers: [{ provide: TimetableApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('plan', planDictionary);
    const fixture = TestBed.createComponent(TimetableView);
    fixture.componentRef.setInput('link', '/plan/offerings');
    fixture.componentRef.setInput('family', true);
    fixture.componentInstance.gridPicked.subscribe((id) => fixture.componentRef.setInput('gridId', id));
    const settle = async () => {
      for (let round = 0; round < 6; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
        for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      }
    };
    await settle();
    const host = fixture.nativeElement as HTMLElement;
    return {
      settle,
      changes,
      grid: () => host.querySelector<HTMLSelectElement>('[data-e2e="timetable.grid"]'),
      failed: () => !!host.querySelector('[data-e2e="timetable.failed"]'),
      pick: async (id: string) => {
        const select = host.querySelector<HTMLSelectElement>('[data-e2e="timetable.grid"]')!;
        select.value = id;
        select.dispatchEvent(new Event('change'));
        await settle();
      },
    };
  }

  it('goes back to her own grid when the picked one is not hers any more', async () => {
    let hidden = false;
    const t = await render((r) =>
      hidden && r.gridId === 'far' ? new GrpcError(GrpcStatus.NOT_FOUND, 'grid') : undefined,
    );
    await t.pick('far');
    expect(t.grid()!.value).toBe('far');
    hidden = true;
    t.changes.update((n) => n + 1);
    await t.settle();
    expect(t.grid()!.value).toBe('own');
    expect(t.failed()).toBe(false);
  });

  it('keeps the choice of the grid beside the error, and another grid loads', async () => {
    const t = await render((r) => (r.gridId === 'far' ? new GrpcError(GrpcStatus.UNAVAILABLE, 'gone') : undefined));
    await t.pick('far');
    expect(t.failed()).toBe(true);
    expect(t.grid()!.value).toBe('far');
    await t.pick('own');
    expect(t.failed()).toBe(false);
    expect(t.grid()!.value).toBe('own');
  });
});
