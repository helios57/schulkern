import { Component, ElementRef, Injector, Type, inject, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { NEVER, of } from 'rxjs';
import { describe, expect, it, vi } from 'vitest';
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
import { SelfModuleApi } from './plan/self-module.api';
import { SelfModulePage } from './plan/self-module.page';
import { MyWeekPage } from './plan/week.page';
import { SpecialChoice } from './special/special-slot';
import { KindsApi } from './office/kinds.api';
import { ModuleEditPage } from './teacher/module-edit.page';
import { ModulesApi } from './teacher/modules.api';
import { OfferingEditPage } from './teacher/offering-edit.page';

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
  notSaved(): string;
  marksKnown(): boolean;
  refused(): readonly string[];
  sheet(): unknown;
  chooseEpoch(id: string): Promise<void>;
  /** The forms that lead to an address of their own after the first save. */
  readonly title: { set(text: string): void };
  readonly description: { set(text: string): void };
  save(): Promise<void>;
  submit(): Promise<void>;
  write(): Promise<unknown>;
  cancelledWithEnrolments(): Promise<void>;
}

let fixture: ComponentFixture<unknown>;
/** Another page, which opens once its guard has its answer. */
let pass: (opens: boolean) => void = () => undefined;

async function open(page: Type<unknown>, api: object): Promise<Page> {
  const empty = { changes: signal(0), appointments: signal(0), many: () => false, follow: () => undefined };
  TestBed.configureTestingModule({
    providers: [
      SpecialChoice,
      provideRouter([
        { path: 'other', canMatch: [() => new Promise<boolean>((resolve) => (pass = resolve))], children: [] },
        { path: '**', children: [] },
      ]),
      { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({}), connectionState$: NEVER } },
      { provide: SessionStore, useValue: { me: signal(null), view: signal(0) } },
      {
        provide: ActivatedRoute,
        useValue: {
          snapshot: { paramMap: convertToParamMap({}), queryParamMap: convertToParamMap({}) },
          paramMap: of(convertToParamMap({})),
        },
      },
      {
        provide: ModulesApi,
        useValue: { ...empty, subjects: () => Promise.resolve([]), all: () => Promise.resolve([]), ...api },
      },
      { provide: KindsApi, useValue: { ...empty, list: () => Promise.resolve([]) } },
      { provide: SelfModuleApi, useValue: { ...empty, ...api } },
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
        useValue: {
          ...empty,
          list: () => Promise.resolve({ appointments: [], enabled: false, markedWindowIds: [], ownWindows: [] }),
        },
      },
      { provide: EvaluationApi, useValue: { ...empty, hasCompletions: () => Promise.resolve(true) } },
      { provide: SchoolGrids, useValue: empty },
      { provide: PlanTexts, useValue: empty },
    ],
  });
  TestBed.overrideComponent(page, { set: { template: '', imports: [], providers: [] } });
  fixture = TestBed.createComponent(page);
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

describe('a mark that was refused', () => {
  const sheet = GetDaySheetResponse.fromPartial({ epoch: { id: 'e' }, weekday: 1, windows: [{ id: 'w' }] });

  it('says so until the next click or another day, not only until the next load', async () => {
    const page = await open(DaySheetPage, {
      sheet: () => Promise.resolve(sheet),
      marks: () => Promise.resolve([]),
      mark: () => Promise.reject(new Error('offline')),
    });
    page.pickDate('2026-11-02');
    await turns();
    await Promise.all([page.toggle('lara', true), turns()]);
    await turns();
    expect(page.notSaved()).not.toBe('');
    expect(page.isMarked('lara')).toBe(false);
    page.pickDate('2026-11-03');
    expect(page.notSaved()).toBe('');
  });

  it('names the day it is about when another one is on the page by then', async () => {
    let refuse: (e: Error) => void = () => undefined;
    const page = await open(DaySheetPage, {
      sheet: () => Promise.resolve(sheet),
      marks: () => Promise.resolve([]),
      mark: () => new Promise((_, no) => (refuse = no)),
    });
    page.pickDate('2026-11-02');
    await turns();
    void page.toggle('lara', true);
    await turns();
    page.pickDate('2026-11-03');
    await turns();
    refuse(new Error('offline'));
    await turns();
    expect(page.notSaved()).toMatch(/^02\.11\.2026: /);
  });

  it('is told apart from one that waits: the switch stays as it was set until the marks are there, and no day shows those of another', async () => {
    const marks = new Late<NotThereMark[]>();
    const page = await open(DaySheetPage, {
      sheet: () => Promise.resolve(sheet),
      marks: (d: { day: number }) => marks.ask(`${d.day}`),
      mark: () => Promise.resolve(),
    });
    page.pickDate('2026-11-02');
    await turns();
    marks.answer('2', []);
    await turns();
    void page.toggle('lara', true);
    await turns();
    // A live change asks for the marks once more: the load of the switch itself is overtaken.
    page.pickEpoch('e1');
    await turns();
    expect(page.isMarked('lara')).toBe(true);
    marks.answer('2', [NotThereMark.fromPartial({ studentId: 'lara', windowId: 'w' })]);
    await turns();
    expect(page.isMarked('lara')).toBe(true);
    page.pickDate('2026-11-03');
    expect(page.marksKnown()).toBe(false);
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
      ensureChildren: () => Promise.resolve(),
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

  it('goes back to the epoch on the screen while another one is on its way', async () => {
    const plans = new Late<object>();
    const page = await open(PlannerPage, {
      grid: (id: string) => Promise.resolve(grid(id || 'e1')),
      plan: (id: string) => plans.ask(id),
    });
    plans.answer('e1', { plan: Plan.fromPartial({}) });
    await turns();
    void page.chooseEpoch('e2');
    await turns();
    void page.chooseEpoch('e1');
    await turns();
    plans.answer('e1', { plan: Plan.fromPartial({}) });
    await turns();
    plans.answer('e2', { plan: Plan.fromPartial({}) });
    await turns();
    expect(page.model()!.grid.epoch!.id).toBe('e1');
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

describe('a pick for a week', () => {
  const offering = (id: string, window: number) =>
    Offering.fromPartial({
      ...{ id, moduleTitle: id, startsAt: `1${window}:00`, endsAt: `1${window}:45` },
      fields: { weekday: 1, firstWindow: window, lastWindow: window },
    });
  const offerings = [offering('art', 1), offering('dance', 1), offering('music', 2)];
  const grid = GetWeekGridResponse.fromPartial({
    epoch: { id: 'e1' },
    offerings,
    windows: [1, 2].map((position) => ({
      ...{ weekday: 1, position },
      ...{ startsAt: `1${position}:00`, endsAt: `1${position}:45` },
    })),
  });
  const plan = Plan.fromPartial({});
  const planner = async (api: object) => {
    const page = await open(PlannerPage, {
      grid: () => Promise.resolve(grid),
      plan: () => Promise.resolve({ plan, canAct: true }),
      ...api,
    });
    (page as unknown as { canPick: () => boolean }).canPick = () => true;
    return { page, cells: page.model()!.cells(1) };
  };

  it('that was refused stays named while the next one is saved', async () => {
    const { page, cells } = await planner({
      enrol: (_key: string, id: string) =>
        id === 'art' ? Promise.reject(new Error('refused')) : Promise.resolve({ plan, removedEnrolmentIds: [] }),
    });
    void page.pick(cells[0], offerings[0]!);
    void page.pick(cells[1], offerings[2]!);
    await turns();
    expect(page.refused()).toEqual(['art']);
    void page.pick(cells[1], offerings[2]!);
    expect(page.refused()).toEqual([]);
  });

  it('that waited for one the sheet asks about first is named, not lost', async () => {
    const saves = new Late<object>();
    const { page, cells } = await planner({ enrol: (_key: string, id: string) => saves.ask(id) });
    void page.pick(cells[0], offerings[0]!);
    void page.pick(cells[1], offerings[2]!);
    await turns();
    // The sheet opens for the first one while the second still waits.
    (page as unknown as { sheet: { set(v: unknown): void } }).sheet.set({});
    saves.answer('art', { plan, removedEnrolmentIds: [] });
    await turns();
    expect(saves.asked).toEqual(['art']);
    expect(page.refused()).toEqual(['music']);
  });

  it('counts again after another one: first art, then dance, then art', async () => {
    const asked: string[] = [];
    const { page, cells } = await planner({
      enrol: (_key: string, id: string) => {
        asked.push(id);
        return Promise.resolve({ plan, removedEnrolmentIds: [] });
      },
    });
    for (const o of [offerings[0]!, offerings[1]!, offerings[0]!, offerings[0]!]) void page.pick(cells[0], o);
    await turns();
    expect(asked).toEqual(['art', 'dance', 'art']);
  });

  it('is dropped when she went to another epoch while its warnings were read', async () => {
    const infos = new Late<object>();
    const enrolled: string[] = [];
    const { page, cells } = await planner({
      plan: () => Promise.resolve({ plan, canAct: true, onBehalf: true, studentName: 'Nora Keller' }),
      offeringInfo: (id: string) => infos.ask(id),
      enrol: (_key: string, id: string) => {
        enrolled.push(id);
        return Promise.resolve({ plan, removedEnrolmentIds: [] });
      },
    });
    void page.pick(cells[0], offerings[0]!);
    await turns();
    void page.chooseEpoch('e2');
    await turns();
    infos.answer('art', { warnings: ['WINDOW_CLOSED'], clashWith: [], rules: [] });
    await turns();
    expect(page.sheet()).toBeUndefined();
    expect(enrolled).toEqual([]);
  });
});

describe('a page that leads on by itself after a save', () => {
  const id = { id: 'new' };
  for (const [name, type, api, save] of [
    ['a new module', ModuleEditPage, { create: () => Promise.resolve(id) }, (p: Page) => p.save()],
    ['a new self module', SelfModulePage, { propose: () => Promise.resolve(id) }, (p: Page) => p.submit()],
    ['a new offering', OfferingEditPage, { createOffering: () => Promise.resolve(id) }, (p: Page) => p.write()],
    ['a cancelled offering', OfferingEditPage, {}, (p: Page) => p.cancelledWithEnrolments()],
  ] as const) {
    it(`leaves the link alone that was clicked meanwhile: ${name}`, async () => {
      const page = await open(type as Type<unknown>, api);
      if (type === OfferingEditPage)
        Object.assign(page, {
          errors: () => ({}),
          fields: () => ({}),
          teacherId: () => '',
          take: () => undefined,
          loadWeeks: () => Promise.resolve(),
        });
      else {
        page.title.set('Werken');
        if (type === ModuleEditPage) page.description.set('Mit Holz.');
      }
      const router = TestBed.inject(Router);
      const clicked = router.navigateByUrl('/other');
      void save(page);
      await turns();
      pass(true);
      expect(await clicked).toBe(true);
      expect(router.url).toBe('/other');
      fixture.destroy();
      await turns();
      expect(router.url).toBe('/other');
    });
  }

  it('leads nowhere once she has left: a cancelled offering', async () => {
    const page = await open(OfferingEditPage, {});
    fixture.destroy();
    void page.cancelledWithEnrolments();
    for (let n = 0; n < 30; n++) await Promise.resolve();
    expect(TestBed.inject(Router).currentNavigation()).toBeNull();
    expect(TestBed.inject(Router).url).toBe('/');
  });

  it('hears when the page could not be opened', async () => {
    const page = await open(OfferingEditPage, {});
    vi.spyOn(TestBed.inject(Router), 'navigate').mockRejectedValue(new Error('no chunk'));
    const led = page.cancelledWithEnrolments().then(
      () => 'opened',
      (error: Error) => error.message,
    );
    await turns();
    expect(await led).toBe('no chunk');
  });

  it('leads on when nothing else is under way', async () => {
    const page = await open(OfferingEditPage, {});
    await Promise.all([page.cancelledWithEnrolments(), turns()]);
    expect(TestBed.inject(Router).url).toBe('/modules');
  });
});

@Component({ template: '<button>x</button>' })
class Part {
  readonly injector = inject(Injector);
  readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
}

describe('the focus after a save', () => {
  it('goes nowhere when the part it belongs to has gone meanwhile', () => {
    const part = TestBed.createComponent(Part);
    const { injector, host } = part.componentInstance;
    part.destroy();
    expect(() => focusAfterRender(injector, host, 'button')).not.toThrow();
  });
});
