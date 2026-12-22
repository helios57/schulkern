import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { NEVER } from 'rxjs';
import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { Coachee, ListCoacheesResponse } from '../../../../gen/schulkern/epochs/v1/coach';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { RequestsApi } from '../../../core/requests/requests.api';
import { DecideApi } from '../decide/decide.api';
import { CoachingAppointmentsApi } from '../coaching/coaching.api';
import { epochsDictionary } from '../epochs.i18n';
import { SchoolGrids } from '../plan/school-grids';
import { planDictionary } from '../plan/plan.i18n';
import { CoachApi } from './coach.api';
import { CoachPage } from './coach.page';

// *Auswählen* in *Coachees* (slice 2F.9e; REQ-CUST-ACAD-054): who can be given one coaching appointment, and what the filter
// *ohne Coaching* does to the ticked ones.

const coachee = (studentId: string, extra: Partial<Coachee> = {}): Coachee =>
  Coachee.fromPartial({
    studentId,
    name: studentId,
    gridId: 'g1',
    coachingEnabled: true,
    coachingMissing: true,
    ...extra,
  });

const answer = (own: Coachee[], deputy: Coachee[] = []): ListCoacheesResponse =>
  ListCoacheesResponse.fromPartial({
    epoch: { id: 'e2', number: 2 },
    epochs: [{ epoch: { id: 'e2', number: 2 }, currentYear: true }],
    coachees: own,
    deputyFor: deputy.length > 0 ? [{ coachUserId: 'c2', coachName: 'Lukas Meier', coachees: deputy }] : [],
  });

async function open(list: ListCoacheesResponse) {
  const changes = signal(0);
  const current = { list };
  const saved: string[][] = [];
  const coaching = {
    changes: signal(0),
    appointments: signal(0),
    windows: () => Promise.resolve([]),
    list: () => Promise.resolve({ appointments: [], enabled: true, markedWindowIds: [] }),
    save: (_key: string, a: { studentIds: string[] }, opts: { checkOnly?: boolean }) => {
      if (!opts.checkOnly) saved.push(a.studentIds);
      return Promise.resolve({ warnings: [] });
    },
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: SessionStore, useValue: { me: signal({ today: { year: 2026, month: 11, day: 2 } }) } },
      // The texts of the plan (issue #426) are not asked for here.
      { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request: () => NEVER }) } },
      { provide: CoachApi, useValue: { changes, list: () => Promise.resolve(current.list) } },
      { provide: CoachingAppointmentsApi, useValue: coaching },
      { provide: DecideApi, useValue: {} },
      { provide: RequestsApi, useValue: { changes: signal(0), list: () => Promise.resolve([]) } },
      { provide: SchoolGrids, useValue: { many: () => false } },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('epochs', epochsDictionary);
  await i18n.register('plan', planDictionary);
  const fixture = TestBed.createComponent(CoachPage);
  const settle = async () => {
    for (let round = 0; round < 6; round++) {
      fixture.detectChanges();
      await fixture.whenStable();
      for (let tick = 0; tick < 5; tick++) await Promise.resolve();
    }
    fixture.detectChanges();
  };
  await settle();
  const el: HTMLElement = fixture.nativeElement;
  const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
  return {
    at,
    saved,
    settle,
    press: async (id: string) => {
      at(id)!.click();
      await settle();
    },
    tick: async (student: string) => {
      el.querySelector<HTMLElement>(`[data-student="${student}"] input`)!.click();
      await settle();
    },
    names: () => [...el.querySelectorAll('[data-e2e="coach.select.name"]')].map((n) => n.textContent.trim()),
    set: async (id: string, text: string, event = 'input') => {
      const field = at(id) as HTMLInputElement;
      field.value = text;
      field.dispatchEvent(new Event(event));
      await settle();
    },
    becomes: async (next: ListCoacheesResponse) => {
      current.list = next;
      changes.update((n) => n + 1);
      await settle();
    },
  };
}

describe('several coachees for one coaching appointment (slice 2F.9e)', () => {
  it('offers Coaching eintragen only where the grid has Coaching-Termine on', async () => {
    const off = await open(answer([coachee('Nora', { coachingEnabled: false, coachingMissing: false })]));
    await off.press('coach.select');
    await off.tick('Nora');
    expect(off.at('coach.select.unlock')!.textContent).toContain('1');
    expect(off.at('coach.select.coaching')).toBeNull();
    await off.becomes(answer([coachee('Nora')]));
    expect(off.at('coach.select.coaching')!.textContent.trim()).toBe('Coaching eintragen (1)');
  });

  it('keeps a ticked coachee in sight under the filter ohne Coaching and saves exactly the ticked ones shown', async () => {
    const page = await open(answer([coachee('Nora', { coachingMissing: false }), coachee('Tim'), coachee('Elin')]));
    await page.press('coach.select');
    await page.tick('Nora');
    await page.tick('Tim');
    await page.press('coach.filter.nocoaching');
    expect(page.names()).toEqual(['Nora', 'Tim', 'Elin']);
    await page.press('coach.select.coaching');
    await page.set('coaching.form.weekday', '2', 'change');
    await page.set('coaching.form.start', '13:30');
    await page.set('coaching.form.end', '14:00');
    await page.set('coaching.form.first', '2026-11-03');
    await page.press('coaching.form.save');
    expect(page.saved).toEqual([['Nora', 'Tim']]);
    // Back in the list the filter hides Nora again.
    await page.press('coach.select');
    expect(page.names()).toEqual(['Tim', 'Elin']);
  });

  it('says so when the filter ohne Coaching leaves no one', async () => {
    const page = await open(answer([coachee('Tim')]));
    await page.press('coach.filter.nocoaching');
    expect(page.at('coach.filter.empty')).toBeNull();
    await page.becomes(answer([coachee('Tim', { coachingMissing: false })]));
    expect(page.at('coach.filter.empty')!.textContent.trim()).toBe('Alle Coachees haben ein Coaching.');
    expect(page.at('coach.empty')).toBeNull();
  });

  it('lets a deputy choose the coachees of the coach, but not together with her own', async () => {
    const page = await open(answer([coachee('Noah')], [coachee('Nora'), coachee('Tim')]));
    await page.press('coach.select');
    expect(page.names()).toEqual(['Noah', 'Nora', 'Tim']);
    await page.tick('Nora');
    await page.tick('Tim');
    expect(page.at('coach.select.coaching')!.textContent.trim()).toBe('Coaching eintragen (2)');
    await page.tick('Noah');
    expect(page.at('coach.select.coaching')).toBeNull();
    expect(page.at('coach.select.coaches')!.textContent.trim()).toBe(
      'Die ausgewählten Coachees haben verschiedene Coaches.',
    );
  });
});
