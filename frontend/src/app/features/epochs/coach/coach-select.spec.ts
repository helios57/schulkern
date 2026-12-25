import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { NEVER } from 'rxjs';
import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { Coachee, GetCoacheePlanResponse, ListCoacheesResponse } from '../../../../gen/schulkern/epochs/v1/coach';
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

/** Another page, which opens once its guard has its answer. */
const guard = { passed: Promise.resolve(true) };

async function open(
  list: ListCoacheesResponse,
  api: object = {},
  pending: () => Promise<[]> = () => Promise.resolve([]),
) {
  const changes = signal(0);
  const current = { list };
  const saved: string[][] = [];
  /** What the appointments were asked for. */
  const asked: object[] = [];
  const coaching = {
    changes: signal(0),
    appointments: signal(0),
    windows: () => Promise.resolve([]),
    list: (by: object) => {
      asked.push(by);
      return Promise.resolve({ appointments: [], enabled: true, markedWindowIds: [], ownWindows: [] });
    },
    save: (_key: string, a: { studentIds: string[] }, opts: { checkOnly?: boolean }) => {
      if (!opts.checkOnly) saved.push(a.studentIds);
      return Promise.resolve({ warnings: [] });
    },
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([{ path: 'other', canMatch: [() => guard.passed], children: [] }]),
      { provide: SessionStore, useValue: { view: () => 0, me: signal({ today: { year: 2026, month: 11, day: 2 } }) } },
      // The texts of the plan (issue 426) are not asked for here.
      {
        provide: NG_GO_RPC_CLIENT,
        useValue: { connectionState$: NEVER, createTransport: () => ({ request: () => NEVER }) },
      },
      { provide: CoachApi, useValue: { changes, list: () => Promise.resolve(current.list), ...api } },
      { provide: CoachingAppointmentsApi, useValue: coaching },
      { provide: DecideApi, useValue: { changes: signal(0), pending } },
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
    asked,
    row: (student: string) => el.querySelector<HTMLElement>(`[data-e2e="coach.row"][data-student="${student}"]`)!,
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

// UJ-15.E29, UJ-16.S30: the plan on the page is the one of the chosen epoch and student, whichever answer comes last.
describe('the plan while another one is on its way', () => {
  async function slow() {
    const plans = new Map<string, (plan: GetCoacheePlanResponse) => void>();
    const fails = new Map<string, (error: Error) => void>();
    const lists: ((list: ListCoacheesResponse) => void)[] = [];
    const of = (n: number) =>
      ListCoacheesResponse.fromPartial({
        epoch: { id: `e${n}`, number: n },
        epochs: [2, 4].map((k) => ({ epoch: { id: `e${k}`, number: k }, currentYear: true })),
        coachees: [coachee('Nora'), coachee('Tim')],
      });
    const page = await open(of(2), {
      list: (epoch: string) =>
        epoch === 'e4' ? new Promise((resolve) => lists.push(resolve)) : Promise.resolve(of(2)),
      plan: (student: string, epoch: string) =>
        new Promise<GetCoacheePlanResponse>((resolve, reject) => {
          plans.set(`${student} ${epoch}`, resolve);
          fails.set(`${student} ${epoch}`, reject);
        }),
    });
    const fail = async (key: string) => {
      fails.get(key)!(new Error('offline'));
      await page.settle();
    };
    const land = async (key: string, readOnly = true) => {
      const [studentId, epoch] = key.split(' ') as [string, string];
      plans.get(key)?.(
        GetCoacheePlanResponse.fromPartial({
          studentId,
          name: studentId,
          firstName: studentId,
          readOnly,
          hasPlan: epoch === 'e4',
          grid: { epoch: { id: epoch } },
          plan: { coachNote: epoch },
        }),
      );
      await page.settle();
    };
    return { page, plans, land, fail, listed: () => lists.forEach((answer) => answer(of(4))) };
  }

  it('asks for the chosen epoch, also while its list is on the way', async () => {
    const { page, plans, land, listed } = await slow();
    await page.set('coach.epoch', 'e4', 'change');
    page.row('Nora').click();
    await page.settle();
    expect([...plans.keys()]).toEqual(['Nora e4']);
    listed();
    await page.settle();
    await land('Nora e4');
    expect(page.at('coach.detail.name')!.textContent).toContain('Nora');
  });

  it('leads to the epoch of the plan on the page, not to the one of the list beside it', async () => {
    const { page, land } = await slow();
    await page.set('coach.epoch', 'e4', 'change');
    page.row('Nora').click();
    await page.settle();
    await land('Nora e4', false);
    expect(page.at('coach.enrol')!.getAttribute('href')).toContain('epoch=e4');
    expect(page.asked.at(-1)).toEqual({ studentId: 'Nora', epochId: 'e4' });
  });

  it('keeps the error of the newest load when an older one ends after it', async () => {
    const { page, land, fail } = await slow();
    page.row('Nora').click();
    await page.settle();
    page.row('Tim').click();
    await page.settle();
    await fail('Tim e2');
    expect(page.at('coach.error')).not.toBeNull();
    await land('Nora e2');
    expect(page.at('coach.error')).not.toBeNull();
  });

  it('drops the answer for a student who was left', async () => {
    const { page, land } = await slow();
    page.row('Nora').click();
    await page.settle();
    page.row('Tim').click();
    await page.settle();
    await land('Tim e2');
    await land('Nora e2');
    expect(page.at('coach.detail.name')!.textContent).toContain('Tim');
    page.row('Nora').click();
    await page.settle();
    await page.press('coach.back');
    await land('Nora e2');
    expect(page.at('coach.detail.name')).toBeNull();
  });
});

// UJ-16.S81: the list writes the epoch into the address when it arrives; a link clicked before that still leads to its page.
describe('the address while a link is on its way', () => {
  it('waits for the page that was clicked, and is written when that one does not open', async () => {
    for (const opens of [true, false]) {
      let list: (answer: ListCoacheesResponse) => void = () => undefined;
      let pass: (opens: boolean) => void = () => undefined;
      guard.passed = new Promise((resolve) => (pass = resolve));
      const page = await open(answer([]), { list: () => new Promise((resolve) => (list = resolve)) });
      const router = TestBed.inject(Router);
      const clicked = router.navigateByUrl('/other').catch(() => false);
      list(answer([coachee('Nora')]));
      // Not `settle`: the page is not stable before the navigation has ended.
      for (let turn = 0; turn < 20; turn++) {
        await Promise.resolve();
        TestBed.tick();
      }
      expect(page.row('Nora')).not.toBeNull();
      pass(opens);
      expect(await clicked).toBe(opens);
      if (opens) expect(router.url.split('?')[0]).toBe('/other');
      else {
        await page.settle();
        expect(router.url).toBe('/?epoch=e2');
      }
      TestBed.resetTestingModule();
    }
  });
});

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
    // Back in the list of all coachees (issue 468): the filter has gone, and the page says what was entered.
    expect(page.at('coaching.form')).toBeNull();
    expect(page.at('coach.coachingMany.done')!.textContent.trim()).toBe('Coaching für 2 Coachees eingetragen.');
    expect(page.at('coach.filter.nocoaching')!.getAttribute('aria-pressed')).toBe('false');
    await page.press('coach.select');
    expect(page.at('coach.coachingMany.done')).toBeNull();
    expect(page.names()).toEqual(['Nora', 'Tim', 'Elin']);
  });

  it('says so when the filter ohne Coaching leaves no one', async () => {
    const page = await open(answer([coachee('Tim')]));
    await page.press('coach.filter.nocoaching');
    expect(page.at('coach.filter.empty')).toBeNull();
    await page.becomes(answer([coachee('Tim', { coachingMissing: false })]));
    expect(page.at('coach.filter.empty')!.textContent.trim()).toBe('Alle Coachees haben ein Coaching.');
    expect(page.at('coach.empty')).toBeNull();
  });

  it('keeps a ticked coachee of a deputy in sight whatever is searched for, and counts only whom it finds', async () => {
    const page = await open(answer([coachee('Noah')], [coachee('Nora'), coachee('Tim')]));
    await page.press('coach.select');
    await page.tick('Nora');
    await page.set('search', 'tim');
    expect(page.names()).toEqual(['Nora', 'Tim']);
    expect(page.at('search.found')!.textContent.trim()).toBe('1 von 3');
    expect((page.at('coach.overview.pdf') as HTMLButtonElement).disabled).toBe(true);
    await page.set('search', 'noah');
    expect((page.at('coach.overview.pdf') as HTMLButtonElement).disabled).toBe(false);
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
