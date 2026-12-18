import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { MyGoal, PlanReflections, TimeLog } from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { MyGoalField } from './my-goal';
import { PlanApi } from './plan.api';
import { PlanNotesApi } from './plan-notes.api';
import { duration, initialWeek, weekKey, weekRange } from './plan-notes';
import { planDictionary } from './plan.i18n';
import { ReflectionsPage } from './reflections.page';
import { TimeLogCard } from './time-log';

// Slice 2F.4: what the pages of the weekly reflection, *Mein Ziel* and the time log do when a save fails or is refused (UJ-15.S32, S33,
// S35, E18, E19). The client queues calls while it reconnects, so a save rejects only when the server refuses it or the connection drops
// with the call in flight; the pages are judged here with an API that rejects.

const day = (year: number, month: number, d: number) => ({ year, month, day: d });
const week = (start: number, filled = false, answers = ['', '', '']) => ({
  weekStart: day(2026, 11, start),
  weekEnd: day(2026, 11, start + 4),
  answers,
  filled,
});

async function settle(fixture: { detectChanges(): void; whenStable(): Promise<unknown> }) {
  // The pages load and save through promises: let them run, and draw after each round.
  for (let round = 0; round < 6; round++) {
    fixture.detectChanges();
    await fixture.whenStable();
    for (let tick = 0; tick < 5; tick++) await Promise.resolve();
  }
  fixture.detectChanges();
}

async function setup(api: object, component: unknown) {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: SessionStore, useValue: { me: signal({ today: day(2026, 11, 13) }) } },
      {
        provide: PlanApi,
        useValue: { ensureChildren: () => Promise.resolve(), child: signal(''), children: signal([]) },
      },
      { provide: ActivatedRoute, useValue: { snapshot: { queryParamMap: convertToParamMap({}) } } },
    ],
  });
  const providers = { set: { providers: [{ provide: PlanNotesApi, useValue: api }] } };
  TestBed.overrideComponent(component as never, providers);
  // The reflection page holds the field *Mein Ziel*, which reads the goal through the same API.
  TestBed.overrideComponent(MyGoalField, providers);
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('plan', planDictionary);
}

function at(el: HTMLElement, id: string) {
  return el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
}

function type(field: HTMLElement, text: string) {
  (field as HTMLTextAreaElement | HTMLInputElement).value = text;
  field.dispatchEvent(new Event('input'));
}

describe('the weekly reflection: a save that fails', () => {
  const notes = (over: Partial<PlanReflections> = {}) =>
    PlanReflections.fromPartial({
      studentId: 's1',
      epochId: 'e2',
      epochNumber: 2,
      canEdit: true,
      weeks: [week(9), week(16)],
      epochAnswers: ['', '', ''],
      ...over,
    });

  async function render(server: () => PlanReflections) {
    const changes = signal(0);
    const calls = { reads: 0, saves: [] as { week: boolean; answers: string[] }[] };
    const outcome: { fail: unknown; gate?: Promise<void> } = { fail: undefined };
    const api = {
      changes,
      goal: () => Promise.resolve(MyGoal.fromPartial({ canEdit: true })),
      reflections: () => {
        calls.reads += 1;
        return Promise.resolve(server());
      },
      saveReflection: async (_s: string, _e: string, start: unknown, answers: string[]) => {
        calls.saves.push({ week: !!start, answers: [...answers] });
        await outcome.gate;
        if (outcome.fail !== undefined) throw outcome.fail as Error;
        return notes({ weeks: [week(9, true, answers), week(16)] });
      },
    };
    await setup(api, ReflectionsPage);
    const fixture = TestBed.createComponent(ReflectionsPage);
    await settle(fixture);
    const el: HTMLElement = fixture.nativeElement;
    return {
      api,
      settle: () => settle(fixture),
      at: (id: string) => at(el, id),
      calls,
      outcome,
      type: async (id: string, text: string) => {
        type(at(el, id)!, text);
        await settle(fixture);
      },
      reload: async () => {
        changes.update((n) => n + 1);
        await settle(fixture);
      },
    };
  }

  it('opens on the week that holds today and lists the weeks as ausgefüllt or leer', async () => {
    const page = await render(() => notes({ weeks: [week(9, true, ['Gebaut.', '', '']), week(16)] }));
    expect(page.at('nt.week.card')!.textContent).toContain('09.–13.11.');
    const states = [...document.querySelectorAll('[data-e2e="nt.week.state"]')].map((s) => s.textContent!.trim());
    expect(states).toEqual(['ausgefüllt', 'leer']);
    expect(page.at('nt.answer.1')).toBeTruthy();
  });

  it('keeps what is typed and says Nicht gespeichert, and saves it again on the next snapshot', async () => {
    let saved = '';
    const page = await render(() => notes({ weeks: [week(9, true, [saved, '', '']), week(16)] }));
    const saveReflection = page.api.saveReflection;
    page.api.saveReflection = (s: string, e: string, start: unknown, answers: string[]) => {
      if (page.outcome.fail === undefined) saved = answers[0]!;
      return saveReflection(s, e, start, answers);
    };
    page.outcome.fail = new Error('connection closed');
    await page.type('nt.answer.1', 'Gebaut.');
    expect(page.at('nt.answer.1')!.tagName).toBe('TEXTAREA');
    expect((page.at('nt.answer.1') as HTMLTextAreaElement).value).toBe('Gebaut.');
    expect(page.at('nt.status')!.textContent).toContain('Nicht gespeichert');
    expect(page.calls.reads).toBe(1);

    page.outcome.fail = undefined;
    await page.reload();
    expect(page.calls.saves.at(-1)).toEqual({ week: true, answers: ['Gebaut.', '', ''] });
    expect((page.at('nt.answer.1') as HTMLTextAreaElement).value).toBe('Gebaut.');
    expect(page.at('nt.status')!.textContent).toContain('Gespeichert');
  });

  it('does not let a load that began before a save overwrite the saved text', async () => {
    let saved = '';
    const page = await render(() => notes({ weeks: [week(9, true, [saved, '', '']), week(16)] }));
    let release!: () => void;
    const held = new Promise<void>((r) => (release = r));
    const read = page.api.reflections;
    page.api.reflections = async () => {
      const old = await read();
      await held;
      return old;
    };
    await page.reload();
    await page.type('nt.answer.1', 'Gebaut.');
    saved = 'Gebaut.';
    release();
    await page.settle();
    expect((page.at('nt.answer.1') as HTMLTextAreaElement).value).toBe('Gebaut.');
  });

  it('reads once, not once per entry, when a held-back load is dropped', async () => {
    const page = await render(() => notes());
    const click = async (id: string, nth = 0) => {
      document.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)[nth]!.click();
      await page.settle();
    };
    // Two entries have been saved and are idle: the first week and the answers of the epoch.
    await page.type('nt.answer.1', 'Gebaut.');
    await click('nt.tab.epoch');
    await page.type('nt.epoch.answer.1', 'Gelernt.');
    await click('nt.tab.weeks');
    await click('nt.week', 1);
    // A read is held back; the second week is typed meanwhile, so the read is dropped when it answers.
    let release!: () => void;
    const held = new Promise<void>((r) => (release = r));
    const read = page.api.reflections;
    let first = true;
    page.api.reflections = async () => {
      const old = await read();
      if (first) {
        first = false;
        await held;
      }
      return old;
    };
    const before = page.calls.reads;
    await page.reload();
    await page.type('nt.answer.1', 'Gesägt.');
    release();
    await page.settle();
    // The held read, and at most one more when nothing is pending: not one read per entry.
    expect(page.calls.reads - before).toBeLessThanOrEqual(2);
  });

  it('reads once more when a second entry starts saving after the read was held back and the first one finishes first', async () => {
    const page = await render(() => notes());
    const click = async (id: string) => {
      document.querySelector<HTMLElement>(`[data-e2e="${id}"]`)!.click();
      await page.settle();
    };
    // A (the first week) saves slowly; a read answers meanwhile and cannot be filled in.
    let releaseA!: () => void;
    page.outcome.gate = new Promise<void>((r) => (releaseA = r));
    await page.type('nt.answer.1', 'Gebaut.');
    await page.reload();
    // B (the answers of the epoch) starts saving afterwards.
    let releaseB!: () => void;
    page.outcome.gate = new Promise<void>((r) => (releaseB = r));
    await click('nt.tab.epoch');
    await page.type('nt.epoch.answer.1', 'Gelernt.');
    const before = page.calls.reads;
    releaseA();
    await page.settle();
    releaseB();
    await page.settle();
    expect(page.calls.reads - before).toBe(1);
  });

  it('drops what is typed and loads again when the epoch ended meanwhile (epoch_over)', async () => {
    let over = false;
    const page = await render(() =>
      over ? notes({ over: true, canEdit: false, weeks: [week(9, true, ['Alt.', '', '']), week(16)] }) : notes(),
    );
    over = true;
    page.outcome.fail = new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'epoch_over');
    await page.type('nt.answer.1', 'Zu spät.');
    expect(page.calls.reads).toBe(2);
    expect(page.at('nt.answer.1')!.tagName).not.toBe('TEXTAREA');
    expect(page.at('nt.answer.1')!.textContent).toContain('Alt.');
  });
});

describe('the field Mein Ziel', () => {
  async function render(server: () => MyGoal) {
    const changes = signal(0);
    const calls = { saves: [] as string[] };
    const outcome: { fail: unknown } = { fail: undefined };
    const api = {
      changes,
      goal: () => Promise.resolve(server()),
      saveGoal: (_s: string, _e: string, goal: string) => {
        calls.saves.push(goal);
        return outcome.fail === undefined
          ? Promise.resolve(MyGoal.fromPartial({ goal, canEdit: true }))
          : Promise.reject(outcome.fail as Error);
      },
    };
    await setup(api, MyGoalField);
    const fixture = TestBed.createComponent(MyGoalField);
    fixture.componentRef.setInput('epochId', 'e2');
    await settle(fixture);
    const el: HTMLElement = fixture.nativeElement;
    return {
      api,
      settle: () => settle(fixture),
      at: (id: string) => at(el, id),
      calls,
      outcome,
      type: async (text: string) => {
        type(at(el, 'goal.input')!, text);
        await settle(fixture);
      },
      reload: async () => {
        changes.update((n) => n + 1);
        await settle(fixture);
      },
    };
  }

  it('shows Höchstens 200 Zeichen. for 201 characters and saves nothing (UJ-15.E19)', async () => {
    const page = await render(() => MyGoal.fromPartial({ goal: 'Früher.', canEdit: true }));
    await page.type('ä'.repeat(201));
    expect(page.calls.saves).toEqual([]);
    expect(page.at('goal')!.textContent).toContain('Höchstens 200 Zeichen.');
    await page.type('ä'.repeat(200));
    expect(page.calls.saves).toEqual(['ä'.repeat(200)]);
    expect(page.at('goal')!.textContent).not.toContain('Zeichen.Höchstens');
  });

  it('keeps what is typed when a save fails and saves it again on the next snapshot', async () => {
    let saved = '';
    const page = await render(() => MyGoal.fromPartial({ goal: saved, canEdit: true }));
    const saveGoal = page.api.saveGoal;
    page.api.saveGoal = (s: string, e: string, goal: string) => {
      if (page.outcome.fail === undefined) saved = goal;
      return saveGoal(s, e, goal);
    };
    page.outcome.fail = new Error('connection closed');
    await page.type('Das Werkstück.');
    expect((page.at('goal.input') as HTMLTextAreaElement).value).toBe('Das Werkstück.');
    expect(page.at('goal.status')!.textContent).toContain('Nicht gespeichert');
    page.outcome.fail = undefined;
    await page.reload();
    expect(page.calls.saves.at(-1)).toBe('Das Werkstück.');
    expect((page.at('goal.input') as HTMLTextAreaElement).value).toBe('Das Werkstück.');
  });

  it('does not let a load that began before a save overwrite the saved goal', async () => {
    let saved = '';
    const page = await render(() => MyGoal.fromPartial({ goal: saved, canEdit: true }));
    let release!: () => void;
    const held = new Promise<void>((r) => (release = r));
    const read = page.api.goal;
    page.api.goal = async () => {
      const old = await read();
      await held;
      return old;
    };
    await page.reload();
    await page.type('Das Werkstück.');
    saved = 'Das Werkstück.';
    release();
    await page.settle();
    expect((page.at('goal.input') as HTMLTextAreaElement).value).toBe('Das Werkstück.');
  });

  it('is read-only for someone who may not write and after the epoch', async () => {
    const page = await render(() => MyGoal.fromPartial({ goal: 'Mein Ziel.', canEdit: false, over: true }));
    expect(page.at('goal.input')).toBeNull();
    expect(page.at('goal.text')!.textContent).toContain('Mein Ziel.');
    expect(page.at('goal.status')!.textContent).toContain('Epoche ist zu Ende');
  });

  it('shows nothing to someone who may not read it', async () => {
    const page = await render(() => {
      throw new GrpcError(GrpcStatus.PERMISSION_DENIED, 'student');
    });
    expect(page.at('goal')).toBeNull();
  });
});

describe('the time log', () => {
  const log = (over: Partial<TimeLog> = {}) =>
    TimeLog.fromPartial({
      selfModuleId: 'sm1',
      plannedTenths: 15,
      canEdit: true,
      weekMinutes: 125,
      totalMinutes: 125,
      entries: [{ id: 'a', workedOn: day(2026, 11, 13), minutes: 30, note: 'Messwerte notiert' }],
      ...over,
    });

  async function render(server: () => TimeLog) {
    const changes = signal(0);
    const calls = { reads: 0, saves: [] as { entry: string; minutes: number; note: string }[] };
    const outcome: { fail: unknown } = { fail: undefined };
    const api = {
      changes,
      timeLog: () => {
        calls.reads += 1;
        return Promise.resolve(server());
      },
      saveEntry: (_m: string, entry: string, _d: unknown, minutes: number, note: string) => {
        calls.saves.push({ entry, minutes, note });
        return outcome.fail === undefined ? Promise.resolve(log()) : Promise.reject(outcome.fail as Error);
      },
      deleteEntry: () => Promise.resolve(log({ entries: [] })),
    };
    await setup(api, TimeLogCard);
    const fixture = TestBed.createComponent(TimeLogCard);
    fixture.componentRef.setInput('selfModuleId', 'sm1');
    await settle(fixture);
    const el: HTMLElement = fixture.nativeElement;
    return {
      at: (id: string) => at(el, id),
      calls,
      outcome,
      fill: (id: string, text: string) => type(at(el, id)!, text),
      save: async () => {
        at(el, 'tl.save')!.click();
        await settle(fixture);
      },
    };
  }

  it('shows the totals and the entries newest first', async () => {
    const page = await render(() => log());
    expect(page.at('tl.summary')!.textContent).toContain(
      'Diese Woche 2 h 5 min · insgesamt 2 h 5 min · geplant 1,5 WS',
    );
    expect(page.at('tl.entry.day')!.textContent).toContain('13.11.2026');
  });

  it('shows the field error of the server and keeps the rest of the input (UJ-15.E18)', async () => {
    const page = await render(() => log());
    page.fill('tl.minutes', '700');
    page.fill('tl.note', 'Test');
    page.outcome.fail = new GrpcError(GrpcStatus.INVALID_ARGUMENT, 'minutes');
    await page.save();
    expect(page.at('tl')!.textContent).toContain('Zwischen 5 und 600 Minuten.');
    expect((page.at('tl.minutes') as HTMLInputElement).value).toBe('700');
    expect((page.at('tl.note') as HTMLInputElement).value).toBe('Test');
    for (const [message, text] of [
      ['date_future', 'Das Datum liegt in der Zukunft.'],
      ['date_outside_epoch', 'Das Datum liegt ausserhalb der Epoche.'],
      ['note', 'Höchstens 200 Zeichen.'],
    ]) {
      page.outcome.fail = new GrpcError(GrpcStatus.INVALID_ARGUMENT, message);
      await page.save();
      expect(page.at('tl')!.textContent).toContain(text);
    }
  });

  it('keeps the input and says so when the save fails for another reason', async () => {
    const page = await render(() => log());
    page.fill('tl.minutes', '30');
    page.outcome.fail = new Error('connection closed');
    await page.save();
    expect(page.at('tl.form.error')).toBeTruthy();
    expect((page.at('tl.minutes') as HTMLInputElement).value).toBe('30');
  });

  it('loads again and is read-only when the completion was recorded meanwhile (time_log_locked)', async () => {
    let recorded = false;
    const page = await render(() => (recorded ? log({ recorded: true, canEdit: false }) : log()));
    page.fill('tl.minutes', '30');
    recorded = true;
    page.outcome.fail = new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'time_log_locked');
    await page.save();
    expect(page.calls.reads).toBe(2);
    expect(page.at('tl.form')).toBeNull();
    expect(page.at('tl.locked')).toBeTruthy();
  });
});

describe('the helpers of the notes', () => {
  it('reads weeks and minutes as a person does', () => {
    expect(weekKey(day(2026, 11, 9))).toBe('2026-11-09');
    expect(weekRange(day(2026, 11, 9), day(2026, 11, 13))).toBe('09.–13.11.');
    expect(weekRange(day(2026, 11, 30), day(2026, 12, 4))).toBe('30.11.–04.12.');
    expect(duration(125)).toBe('2 h 5 min');
    expect(duration(60)).toBe('1 h');
    expect(duration(0)).toBe('0 min');
    const weeks = [week(2), week(9), week(16)];
    expect(initialWeek(weeks, day(2026, 11, 13))).toBe('2026-11-09');
    expect(initialWeek(weeks, day(2026, 11, 14))).toBe('2026-11-09');
    expect(initialWeek(weeks, day(2026, 10, 1))).toBe('2026-11-02');
    expect(initialWeek(weeks, day(2027, 1, 4))).toBe('2026-11-16');
    expect(initialWeek([], day(2026, 11, 13))).toBe('');
  });
});
