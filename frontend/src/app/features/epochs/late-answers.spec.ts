import { DestroyRef, Injector, Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { NEVER } from 'rxjs';
import { describe, expect, it } from 'vitest';
import { GetDaySheetResponse, NotThereMark } from '../../../gen/schulkern/epochs/v1/daysheet';
import { Offering } from '../../../gen/schulkern/epochs/v1/offerings';
import { GetWeekGridResponse, Plan } from '../../../gen/schulkern/epochs/v1/plans';
import { focusAfterRender } from '../../core/focus';
import { SessionStore } from '../../core/rpc/session.store';
import { CoachingAppointmentsApi } from './coaching/coaching.api';
import { EvaluationApi } from './evaluation/evaluation.api';
import { DaySheetApi } from './office/day-sheet.api';
import { DaySheetPage } from './office/day-sheet.page';
import { PlanApi } from './plan/plan.api';
import { PlanTexts } from './plan/plan-texts';
import { PlannerPage } from './plan/planner.page';
import { SchoolGrids } from './plan/school-grids';
import { MyWeekPage } from './plan/week.page';

// Answers do not come in the order of the questions: what stands on the page belongs to what was chosen last, and what somebody
// does while a save runs is not lost (UJ-02.S2, UJ-15.S49, UJ-17.S64). The pages without their templates: what they hold is judged.

/** The questions of a page, answered by hand in any order. */
class Late<T> {
  readonly asked: string[] = [];
  private readonly answers = new Map<string, (answer: T) => void>();
  readonly ask = (key: string): Promise<T> => {
    this.asked.push(key);
    return new Promise((resolve) => this.answers.set(key, resolve));
  };
  answer(key: string, value: T): void {
    this.answers.get(key)!(value);
  }
}

const turns = async () => {
  for (let i = 0; i < 6; i++) {
    TestBed.tick();
    for (let n = 0; n < 10; n++) await Promise.resolve();
  }
};

/** What the tests read and do on a page. */
interface Page {
  data(): GetDaySheetResponse | undefined;
  marks(): NotThereMark[];
  model(): { grid: GetWeekGridResponse; plan: Plan; cells(day: number): unknown[] } | undefined;
  pickDate(iso: string): void;
  toggle(studentId: string, on: boolean): Promise<void>;
  isMarked(studentId: string): boolean;
  readonly windowId: { set(id: string): void };
  pickEpoch(id: string): void;
  pick(cell: unknown, o: Offering): Promise<void>;
}

async function open(page: Type<unknown>, api: object): Promise<Page> {
  const empty = { changes: signal(0), appointments: signal(0), many: () => false, follow: () => undefined };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({}), connectionState$: NEVER } },
      { provide: SessionStore, useValue: { me: signal(null), view: signal(0) } },
      { provide: ActivatedRoute, useValue: { snapshot: { queryParamMap: convertToParamMap({}) } } },
      { provide: DaySheetApi, useValue: { ...empty, ...api } },
      {
        provide: PlanApi,
        useValue: {
          ...empty,
          child: signal(''),
          children: signal([]),
          behalf: signal(''),
          actFor: () => undefined,
          ...api,
        },
      },
      {
        provide: CoachingAppointmentsApi,
        useValue: { ...empty, list: () => Promise.resolve({ appointments: [], enabled: false, markedWindowIds: [] }) },
      },
      { provide: EvaluationApi, useValue: { ...empty, hasCompletions: () => Promise.resolve(true) } },
      { provide: SchoolGrids, useValue: empty },
      { provide: PlanTexts, useValue: empty },
    ],
  });
  TestBed.overrideComponent(page, { set: { template: '', imports: [], providers: [] } });
  const fixture = TestBed.createComponent(page);
  await turns();
  return fixture.componentInstance as Page;
}

describe('a day of the day sheet', () => {
  const sheet = GetDaySheetResponse.fromPartial({
    epoch: { id: 'e' },
    weekday: 1,
    windows: [{ id: 'w' }, { id: 'w2' }],
  });
  const mark = (studentId: string) => NotThereMark.fromPartial({ studentId, windowId: 'w' });

  it('never shows who was away on another day', async () => {
    const marks = new Late<NotThereMark[]>();
    const page = await open(DaySheetPage, {
      sheet: () => Promise.resolve(sheet),
      marks: (d: { day: number }) => marks.ask(`${d.day}`),
    });
    page.pickDate('2026-11-02');
    await turns();
    page.pickDate('2026-11-03');
    await turns();
    marks.answer('3', [mark('lara')]);
    await turns();
    marks.answer('2', [mark('nora')]);
    await turns();
    expect(page.marks().map((m) => m.studentId)).toEqual(['lara']);
  });

  it('saves every switch, also one that is used while another is saved', async () => {
    const saves = new Late<void>();
    const page = await open(DaySheetPage, {
      sheet: () => Promise.resolve(sheet),
      marks: () => Promise.resolve([]),
      mark: (student: string) => saves.ask(student),
    });
    page.pickDate('2026-11-02');
    await turns();
    void page.toggle('lara', true);
    void page.toggle('nora', true);
    await turns();
    expect(saves.asked).toEqual(['lara']);
    // The next window shows its own state, not the switch of the one before.
    expect(page.isMarked('lara')).toBe(true);
    page.windowId.set('w2');
    expect(page.isMarked('lara')).toBe(false);
    page.windowId.set('w');
    saves.answer('lara', undefined);
    await turns();
    expect(saves.asked).toEqual(['lara', 'nora']);
    // The answer counts: the server holds no mark in this test.
    expect(page.isMarked('lara')).toBe(false);
  });
});

describe('a week', () => {
  const epochs = ['e1', 'e2', 'e3'].map((id, i) => ({ id, number: i + 1 }));
  const grid = (id: string, offerings: Offering[] = []) =>
    GetWeekGridResponse.fromPartial({
      epoch: { id },
      epochs,
      offerings,
      windows: [1, 2, 3].map((position) => ({
        weekday: 1,
        position,
        startsAt: `1${position}:00`,
        endsAt: `1${position}:45`,
      })),
    });

  it('of an epoch she left never takes the place of the chosen one', async () => {
    const plans = new Late<object>();
    const page = await open(MyWeekPage, {
      grid: (id: string) => Promise.resolve(grid(id || 'e1')),
      plan: (id: string) => plans.ask(id),
    });
    plans.answer('e1', { plan: Plan.fromPartial({}) });
    await turns();
    page.pickEpoch('e2');
    await turns();
    page.pickEpoch('e3');
    await turns();
    plans.answer('e3', { plan: Plan.fromPartial({}) });
    await turns();
    plans.answer('e2', { plan: Plan.fromPartial({}) });
    await turns();
    expect(page.model()!.grid.epoch!.id).toBe('e3');
  });

  it('takes every pick, also one made while another is saved, and a double click once', async () => {
    const offering = (id: string, window: number) =>
      Offering.fromPartial({
        id,
        startsAt: `1${window}:00`,
        endsAt: `1${window}:45`,
        fields: { weekday: 1, firstWindow: window, lastWindow: window },
      });
    const offerings = [offering('art', 1), offering('music', 2)];
    const saves = new Late<object>();
    const plan = Plan.fromPartial({});
    const page = await open(PlannerPage, {
      grid: () => Promise.resolve(grid('e1', offerings)),
      plan: () => Promise.resolve({ plan, canAct: true }),
      enrol: (_key: string, id: string) => saves.ask(id),
    });
    (page as unknown as { canPick: () => boolean }).canPick = () => true;
    const [first, second] = page.model()!.cells(1);
    void page.pick(first, offerings[0]!);
    void page.pick(first, offerings[0]!);
    void page.pick(second, offerings[1]!);
    await turns();
    expect(saves.asked).toEqual(['art']);
    saves.answer('art', { plan, removedEnrolmentIds: [] });
    await turns();
    expect(saves.asked).toEqual(['art', 'music']);
  });
});

describe('the focus after a save', () => {
  it('goes nowhere when the part it belongs to has gone meanwhile', () => {
    const gone = { get: (token: unknown) => (token === DestroyRef ? { destroyed: true } : undefined) } as Injector;
    expect(() => focusAfterRender(gone, document.body, 'button')).not.toThrow();
  });
});
