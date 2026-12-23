import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  GetTimetableRequest,
  GetTimetableResponse,
  ListFreeStudentsResponse,
  TimetableParticipant,
} from '../../../../gen/schulkern/epochs/v1/timetable';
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

// REQ-CUST-ACAD-059, UJ-16.S67: the open names follow a live enrolment like the number beside them.
describe('the timetable: the names of an open offering', () => {
  it('reads them again when the timetable loads again, and drops an answer that is late', async () => {
    const changes = signal(0);
    let enrolled = ['Nora Keller'];
    const asked: { id: string; answer: (names: string[]) => void }[] = [];
    const offering = (id: string, moduleTitle: string) => ({
      id,
      moduleTitle,
      enrolled: enrolled.length,
      fields: { weekday: 1 },
    });
    const api = {
      changes,
      get: () =>
        Promise.resolve(
          GetTimetableResponse.fromPartial({
            gridId: 'own',
            participants: true,
            offerings: [offering('clay', 'Töpfern'), offering('wood', 'Holzwerkstatt')],
            slots: [{ weekday: 1, position: 1, startsAt: '08:30', endsAt: '09:30', offeringIds: ['clay', 'wood'] }],
          }),
        ),
      participants: (id: string) =>
        new Promise((resolve) =>
          asked.push({
            id,
            answer: (names) => resolve(names.map((name) => TimetableParticipant.fromPartial({ name }))),
          }),
        ),
    };
    TestBed.configureTestingModule({ providers: [provideRouter([])] });
    TestBed.overrideComponent(TimetableView, { set: { providers: [{ provide: TimetableApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('plan', planDictionary);
    const fixture = TestBed.createComponent(TimetableView);
    fixture.componentRef.setInput('link', '/modules/offerings');
    const settle = async () => {
      for (let round = 0; round < 6; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
        for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      }
    };
    await settle();
    const all = (id: string) => [
      ...(fixture.nativeElement as HTMLElement).querySelectorAll<HTMLElement>(`[data-e2e="timetable.${id}"]`),
    ];
    const names = () => all('detail.name').map((e) => e.textContent!.trim());
    all('slot')[0]!.click();
    await settle();
    all('detail.showNames')[0]!.click();
    asked[0]!.answer(enrolled);
    await settle();
    expect(names()).toEqual(['Nora Keller']);

    // Two students enrol, one after the other; the first answer comes last.
    enrolled = ['Nora Keller', 'Tim Aebi'];
    changes.update((n) => n + 1);
    await settle();
    enrolled = ['Nora Keller', 'Tim Aebi', 'Leo Keller'];
    changes.update((n) => n + 1);
    await settle();
    expect(asked.map((a) => a.id)).toEqual(['clay', 'clay', 'clay']);
    asked[2]!.answer(enrolled);
    await settle();
    asked[1]!.answer(['Nora Keller', 'Tim Aebi']);
    await settle();
    expect(names()).toEqual(enrolled);

    // Another offering is open: nobody asks for its names before the click, and those of the first are gone.
    all('slot')[1]!.click();
    changes.update((n) => n + 1);
    await settle();
    expect(asked).toHaveLength(3);
    expect(names()).toEqual([]);
  });
});

// REQ-CUST-ACAD-089: the numbers of one grid never stand in the windows of another one while its own are on their way.
describe('the timetable: who is free after a change of the grid', () => {
  it('shows no number until the one of the new grid is there', async () => {
    const waiting: (() => void)[] = [];
    const slot = { weekday: 1, position: 1, row: 1, startsAt: '08:00', endsAt: '09:00', offeringIds: ['o'] };
    const api = {
      changes: signal(0),
      get: (r: GetTimetableRequest) =>
        Promise.resolve(
          GetTimetableResponse.fromPartial({
            epoch: { id: 'e2' },
            gridId: r.gridId || 'own',
            participants: true,
            slots: [slot],
            offerings: [{ id: 'o', moduleTitle: 'Chor', fields: {} }],
          }),
        ),
      free: (_: string, gridId: string) => {
        const answer = ListFreeStudentsResponse.fromPartial({
          students: [{ name: 'Nora Keller' }],
          windows: [{ weekday: 1, position: 1, free: gridId === 'own' ? [{ student: 0 }] : [] }],
        });
        return gridId === 'own' ? Promise.resolve(answer) : new Promise((done) => waiting.push(() => done(answer)));
      },
    };
    TestBed.configureTestingModule({ providers: [provideRouter([])] });
    TestBed.overrideComponent(TimetableView, { set: { providers: [{ provide: TimetableApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('plan', planDictionary);
    const fixture = TestBed.createComponent(TimetableView);
    fixture.componentRef.setInput('link', '/plan/offerings');
    const settle = async () => {
      for (let round = 0; round < 6; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
        for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      }
    };
    const row = () =>
      (fixture.nativeElement as HTMLElement).querySelector('[data-e2e="free.row"]')?.textContent?.trim();
    await settle();
    expect(row()).toBe('Frei: 1');
    fixture.componentRef.setInput('gridId', 'far');
    await settle();
    expect(row()).toBeUndefined();
    waiting.forEach((done) => done());
    await settle();
    expect(row()).toBe('Frei: 0');
  });
});
