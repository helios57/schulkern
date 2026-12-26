import { Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { BehaviorSubject } from 'rxjs';
import { vi } from 'vitest';
import { Role } from '../../../gen/schulkern/core/v1/session';
import {
  GetWeekPlanStartResponse,
  GetWeekPlansResponse,
  ListWeekPlansResponse,
  WeekPlanLevel,
} from '../../../gen/schulkern/weekplans/v1/weekplans';
import { I18n } from '../../core/i18n/i18n';
import { ANSWER_MS } from '../../core/leave';
import { listsDictionary } from '../../core/lists/lists.i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { shellDictionary } from '../../core/shell/shell.i18n';
import { WeekPlanChildPage } from './child.page';
import { WeekPlanFormPage } from './form.page';
import { WeekPlanLevelsPage, wrongLevel } from './levels.page';
import { WeekPlansPage } from './overview.page';
import { WeekPlansApi, dayOf, isoOf } from './weekplans.api';
import { weekplansDictionary } from './weekplans.i18n';

const refused = (code: GrpcStatus, message: string) => Promise.reject(new GrpcError(code, message));
const day = (d: number) => ({ year: 2027, month: 1, day: d });

/** Renders a page of the feature against the answers in api, at an address with these parameters. */
async function render<T>(
  component: Type<T>,
  api: Record<string, unknown>,
  { student = '', query = {} as Record<string, string>, view = Role.ROLE_TEACHER } = {},
) {
  const changes = signal(0);
  const connects = signal(1);
  const [params, queries] = [convertToParamMap(student ? { student } : {}), convertToParamMap(query)];
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      {
        provide: WeekPlansApi,
        useValue: {
          changes,
          connects,
          choose: () => Promise.resolve(),
          pictures: () => Promise.resolve([]),
          keep: () => Promise.resolve({ keepYears: 1, rowVersion: 1n }),
          ...api,
        },
      },
      { provide: SessionStore, useValue: { view: () => view } },
      {
        provide: ActivatedRoute,
        useValue: {
          snapshot: { paramMap: params, queryParamMap: queries },
          queryParamMap: new BehaviorSubject(queries),
        },
      },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('shell', shellDictionary);
  await i18n.register('weekplans', weekplansDictionary);
  await i18n.register('lists', listsDictionary);
  await i18n.register('settings', settingsDictionary);
  const fixture = TestBed.createComponent(component);
  const el: HTMLElement = fixture.nativeElement;
  const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  const settle = async () => {
    for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
  };
  await settle();
  return {
    all,
    /** Asks to go elsewhere, as the router and the sign-out do; the answer when nothing holds her. */
    go: () => (fixture.componentInstance as { mayLeave(): Promise<boolean> | boolean }).mayLeave(),
    /** Whether the browser asks before the tab is closed. */
    closing: () => {
      const event = new Event('beforeunload', { cancelable: true });
      window.dispatchEvent(event);
      return event.defaultPrevented;
    },
    settle,
    change: async () => {
      changes.update((n) => n + 1);
      await settle();
    },
    reconnect: async () => {
      connects.update((n) => n + 1);
      await settle();
    },
    text: (id: string) => (all(id)[0]?.textContent ?? '').replace(/\s+/g, ' ').trim(),
    click: async (id: string, nth = 0) => {
      all(id)[nth]!.click();
      await settle();
    },
    type: async (id: string, text: string, nth = 0) => {
      const input = all(id)[nth] as HTMLInputElement;
      input.value = text;
      input.dispatchEvent(new Event('input'));
      await settle();
    },
  };
}

const child = (change: Parameters<typeof GetWeekPlansResponse.fromPartial>[0] = {}) =>
  GetWeekPlansResponse.fromPartial({
    studentId: 'nora',
    name: 'Nora K.',
    plans: [{ id: 'p', firstDay: day(11), lastDay: day(15), released: true }],
    plan: {
      id: 'p',
      firstDay: day(11),
      lastDay: day(15),
      released: true,
      rowVersion: 3n,
      areas: [{ id: 'l', name: 'Lesen', tasks: [{ id: 'a', text: 'Buch' }] }],
      reflection: { rowVersion: 2n, challenges: 'viel' },
    },
    canTick: true,
    canAdd: true,
    canReflect: true,
    ...change,
  });

// The pages of the week plans (issue 518; UJ-16.S100 to S105, UJ-15.S90, S91) where a test in the browser would not see the moment.
describe('the week plan of a child', () => {
  it('keeps a tick on the screen while it is saved, and takes it back when it is refused', async () => {
    let answer!: (ok: boolean) => void;
    const tick = vi.fn(
      () => new Promise((resolve, reject) => (answer = (ok) => (ok ? resolve({}) : reject(new Error('lost'))))),
    );
    const page = await render(WeekPlanChildPage, { child: () => Promise.resolve(child()), tick });
    const box = () => page.all('weekplan.tick')[0] as HTMLInputElement;
    await page.click('weekplan.tick');
    expect(tick).toHaveBeenCalledWith('a', '', true);
    await page.change(); // an older answer arrives meanwhile
    expect(box().checked).toBe(true);
    expect(page.text('weekplan.progress')).toBe('1 von 1 erledigt');
    answer(false);
    await page.settle();
    expect(box().checked).toBe(false);
    expect(page.text('weekplan.problem')).toBe('Nicht gespeichert. Versuche es nochmals.');
  });

  it('a live change does not touch the look back she is writing, and it is saved over the version she opened', async () => {
    const answers = [child(), child({ plan: { ...child().plan, reflection: { rowVersion: 5n, challenges: 'neu' } } })];
    const reflect = vi.fn(() => refused(GrpcStatus.ABORTED, 'stale'));
    const page = await render(WeekPlanChildPage, { child: () => Promise.resolve(answers.shift() ?? child()), reflect });
    await page.click('weekplan.reflection.edit');
    await page.type('weekplan.reflection.progress', 'schneller');
    await page.change();
    expect((page.all('weekplan.reflection.progress')[0] as HTMLTextAreaElement).value).toBe('schneller');
    await page.click('weekplan.reflection.save');
    expect(reflect).toHaveBeenCalledWith('p', 2n, { insights: '', progress: 'schneller', challenges: 'viel' });
    expect(page.all('weekplan.reflection.failed.reload')).toHaveLength(1);
    expect((page.all('weekplan.reflection.progress')[0] as HTMLTextAreaElement).value).toBe('schneller');
  });

  it('closes when she may not read the plan any more', async () => {
    const answers = [Promise.resolve(child())];
    const page = await render(
      WeekPlanChildPage,
      { child: () => answers.shift() ?? refused(GrpcStatus.PERMISSION_DENIED, 'student') },
      { student: 'nora' },
    );
    expect(page.all('weekplan.task')).toHaveLength(1);
    await page.change();
    expect(page.all('weekplan.task')).toHaveLength(0);
    expect(page.all('weekplan.denied')).toHaveLength(1);
  });

  it('offers neither the release nor the removal of a draft she may not change any more', async () => {
    const draft = { ...child().plan!, released: false };
    const answers = [child({ plan: draft, canEdit: true }), child({ plan: draft, canEdit: true })];
    const page = await render(WeekPlanChildPage, {
      child: () => Promise.resolve(answers.shift() ?? child({ plan: draft })),
    });
    expect(page.all('weekplan.release')).toHaveLength(1);
    await page.click('weekplan.remove');
    expect(page.all('weekplan.remove.go')).toHaveLength(1);
    await page.change();
    await page.change(); // her level works without week plans now
    expect(page.all('weekplan.draft')).toHaveLength(1);
    for (const id of ['weekplan.release', 'weekplan.remove', 'weekplan.remove.go'])
      expect(page.all(id)).toHaveLength(0);
  });

  describe('the table of a task', () => {
    const lost = () => new GrpcError(GrpcStatus.UNAVAILABLE, 'Connection lost');
    const table = (columns: number, ...cells: string[]) => ({
      columns: ['gelesen', 'Titel', 'Sterne'].slice(0, columns),
      rows: cells.length / columns,
      cells,
    });
    const plan = (t?: ReturnType<typeof table>) =>
      child({
        plan: {
          ...child().plan!,
          areas: [{ id: 'l', name: 'Lesen', tasks: [{ id: 'a', text: 'Tagebuch', table: t }] }],
        },
      });
    /** The page with a table that somebody else can change, and the saves it sends. */
    const open = async (first: ReturnType<typeof table>) => {
      const state = { now: plan(first), refusal: undefined as Error | undefined, hangs: false };
      const answers: (() => void)[] = [];
      const fill = vi.fn((...[, line, position, before, text]: [string, number, number, string, string]) => {
        if (state.hangs) return new Promise((resolve) => answers.push(() => resolve({})));
        if (state.refusal) return Promise.reject(state.refusal);
        const t = state.now.plan!.areas[0]!.tasks[0]!.table!;
        const stands = t.cells[(line - 1) * t.columns.length + position - 1];
        // As the server does.
        return stands === before || stands === text
          ? Promise.resolve({})
          : Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
      });
      const page = await render(WeekPlanChildPage, { child: () => Promise.resolve(state.now), fill });
      const cell = (nth: number) => page.all('weekplan.cell')[nth] as HTMLInputElement;
      return {
        page,
        state,
        fill,
        /** The server answers what it kept waiting. */
        answer: async () => {
          answers.splice(0).forEach((a) => a());
          await page.settle();
        },
        cells: () => page.all('weekplan.cell').map((c) => (c as HTMLInputElement).value),
        /** Types as she does: into the cell, and on to another one. */
        write: async (nth: number, text: string) => {
          cell(nth).focus();
          await page.type('weekplan.cell', text, nth);
        },
        leave: async (nth: number) => {
          cell(nth).focus();
          cell(nth).blur();
          await page.settle();
        },
      };
    };

    it('keeps what she types over a live change and a failed save, and saves it when she leaves the cell again', async () => {
      const t = await open(table(2, '', ''));
      await t.write(1, 'Momo');
      t.state.now = plan(table(2, 'S. 5', ''));
      await t.page.change(); // the coach filled in the other cell meanwhile
      expect(t.cells()).toEqual(['S. 5', 'Momo']);
      t.state.refusal = lost();
      await t.leave(1);
      expect(t.fill).toHaveBeenLastCalledWith('a', 1, 2, '', 'Momo');
      expect(t.page.all('weekplan.cell.failed')).toHaveLength(1);
      expect(t.cells()).toEqual(['S. 5', 'Momo']);
      t.state.refusal = undefined;
      t.state.now = plan(table(2, 'S. 5', 'Momo'));
      await t.leave(1); // nothing is typed anew
      expect(t.fill).toHaveBeenCalledTimes(2);
      expect(t.page.all('weekplan.cell.failed')).toHaveLength(0);
      expect(t.cells()).toEqual(['S. 5', 'Momo']);
      await t.leave(1);
      expect(t.fill).toHaveBeenCalledTimes(2); // the server has it
    });

    it('a cell stays the same cell when the coach adds a column', async () => {
      const t = await open(table(2, '', '', '', ''));
      t.state.refusal = lost();
      await t.write(2, 'Seite 9'); // the second line
      await t.leave(2);
      t.state.refusal = undefined;
      t.state.now = plan(table(3, '', '', 'vier', '', '', ''));
      await t.page.change();
      expect(t.cells()).toEqual(['', '', 'vier', 'Seite 9', '', '']);
      await t.leave(3);
      expect(t.fill).toHaveBeenLastCalledWith('a', 2, 1, '', 'Seite 9');
    });

    it('words whose column, table or task is gone stay in sight to be copied, and are never sent elsewhere', async () => {
      const t = await open(table(2, '', '', '', ''));
      t.state.refusal = lost();
      await t.write(1, 'Momo');
      await t.leave(1);
      expect(t.fill).toHaveBeenCalledTimes(1);
      t.state.refusal = undefined;
      for (const [what, now] of [
        ['the column', plan(table(1, '', ''))],
        ['the table', plan()],
        ['the task', child()],
        ['the right', { ...plan(table(2, '', '', '', '')), canTick: false }],
      ] as const) {
        t.state.now = now;
        await t.page.reconnect();
        expect(t.page.text('weekplan.homeless.text'), what).toBe('Tagebuch: Momo');
      }
      expect(t.fill).toHaveBeenCalledTimes(1);
      t.state.now = plan(table(2, '', '', '', ''));
      await t.page.change(); // the coach gives the column back
      expect(t.page.all('weekplan.homeless')).toHaveLength(0);
      expect(t.cells()).toEqual(['', 'Momo', '', '']);
      t.state.now = plan();
      await t.page.change();
      await t.page.click('weekplan.homeless.drop');
      expect(t.page.all('weekplan.homeless')).toHaveLength(0);
    });

    it('sends what failed once the connection is back, but writes over nothing that came meanwhile', async () => {
      const t = await open(table(2, '', ''));
      t.state.refusal = lost();
      await t.write(0, 'Seite 9');
      await t.leave(0);
      await t.write(1, 'Momo');
      await t.leave(1);
      expect(t.fill).toHaveBeenCalledTimes(2);
      t.state.refusal = undefined;
      t.state.now = plan(table(2, '', 'Das Dorf am See')); // of the coach
      await t.page.change();
      expect(t.fill).toHaveBeenCalledTimes(2); // a live change is no new connection
      await t.page.reconnect();
      expect(t.fill).toHaveBeenCalledTimes(4);
      expect(t.fill).toHaveBeenCalledWith('a', 1, 1, '', 'Seite 9');
      expect(t.fill).toHaveBeenLastCalledWith('a', 1, 2, '', 'Momo');
      expect(t.cells()[1]).toBe('Momo');
      expect(t.page.text('weekplan.cell.other')).toBe('Jetzt steht hier: «Das Dorf am See»');
      // Both wrote the same in the end: there is nothing to decide.
      t.state.now = plan(table(2, 'Seite 9', 'Momo'));
      await t.page.change();
      expect(t.page.all('weekplan.cell.conflict')).toHaveLength(0);
      expect(t.page.all('weekplan.cell.failed')).toHaveLength(0);
    });

    it('shows both words when somebody else filled in the cell meanwhile, and she decides', async () => {
      const t = await open(table(1, 'alt', ''));
      const other = plan(table(1, 'Heidi', ''));
      await t.write(0, 'Momo');
      t.state.now = other;
      await t.leave(0);
      expect(t.fill).toHaveBeenLastCalledWith('a', 1, 1, 'alt', 'Momo');
      expect(t.cells()[0]).toBe('Momo');
      expect(t.page.text('weekplan.cell.conflict')).toContain('gelesen, Zeile 1: Inzwischen hat jemand anderes');
      expect(t.page.text('weekplan.cell.other')).toBe('Jetzt steht hier: «Heidi»');
      expect(t.page.text('weekplan.cell.mine')).toBe('Dein Text: «Momo»');
      await t.leave(0);
      await t.page.reconnect();
      expect(t.fill).toHaveBeenCalledTimes(1); // nothing goes over it by itself
      expect(t.page.closing()).toBe(true);
      await t.page.click('weekplan.cell.keep');
      expect(t.fill).toHaveBeenLastCalledWith('a', 1, 1, 'Heidi', 'Momo');
      expect(t.page.all('weekplan.cell.conflict')).toHaveLength(0);
      // The other way: hers goes.
      t.state.now = plan(table(1, 'Momo', ''));
      await t.page.change();
      await t.write(0, 'Pippi');
      t.state.now = other;
      await t.leave(0);
      await t.page.click('weekplan.cell.take');
      expect(t.cells()[0]).toBe('Heidi');
      expect(t.fill).toHaveBeenCalledTimes(3);
      expect(t.page.closing()).toBe(false);
    });

    it('a word on its way counts as unsaved: she is asked when the answer does not come at once, and before the tab closes', async () => {
      const t = await open(table(1, ''));
      t.state.hangs = true;
      await t.write(0, 'Momo');
      await t.leave(0);
      expect(t.page.closing()).toBe(true);
      // The answer comes at once: nobody is asked.
      const quick = t.page.go();
      await t.page.settle();
      expect(t.page.all('shell.leave')).toHaveLength(0);
      await t.answer();
      expect(await quick).toBe(true);
      t.state.now = plan(table(1, 'Momo'));
      await t.page.change();
      expect(t.page.closing()).toBe(false);
      // It does not come.
      await t.write(0, 'Heidi');
      await t.leave(0);
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
      const dead = t.page.go();
      vi.advanceTimersByTime(ANSWER_MS);
      vi.useRealTimers();
      await t.page.settle();
      expect(t.page.all('shell.leave')).toHaveLength(1);
      await t.page.click('shell.leave.stay');
      expect(await dead).toBe(false);
      expect(t.cells()[0]).toBe('Heidi');
    });

    it('saves a cell one after the other, each over what the one before wrote', async () => {
      const t = await open(table(1, ''));
      t.state.hangs = true;
      await t.write(0, 'Mo');
      await t.leave(0);
      await t.write(0, 'Momo');
      await t.leave(0);
      expect(t.fill).toHaveBeenCalledTimes(1);
      await t.answer();
      expect(t.fill).toHaveBeenCalledTimes(2);
      expect(t.fill).toHaveBeenLastCalledWith('a', 1, 1, 'Mo', 'Momo');
    });

    it('does not repeat a refusal by itself', async () => {
      const t = await open(table(1, ''));
      t.state.refusal = new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'level_off');
      await t.write(0, 'Momo');
      await t.leave(0);
      await t.page.reconnect();
      expect(t.fill).toHaveBeenCalledTimes(1);
      expect(t.page.all('weekplan.cell.failed')).toHaveLength(1);
    });
  });

  it('a tick on its way counts as unsaved, and a refused one keeps her here', async () => {
    let answer!: (ok: boolean) => void;
    const tick = () =>
      new Promise((resolve, reject) => (answer = (ok) => (ok ? resolve({}) : reject(new Error('lost')))));
    const page = await render(WeekPlanChildPage, { child: () => Promise.resolve(child()), tick });
    for (const ok of [true, false]) {
      expect(page.closing()).toBe(false);
      await page.click('weekplan.tick');
      expect(page.closing()).toBe(true);
      const leaves = page.go();
      answer(ok);
      await page.settle();
      expect(page.all('shell.leave')).toHaveLength(ok ? 0 : 1);
      if (!ok) await page.click('shell.leave.stay');
      expect(await leaves).toBe(ok);
    }
    expect(page.all('weekplan.problem')).toHaveLength(1);
  });

  it('hiding the look back counts as unsaved while it is on its way', async () => {
    let answer!: () => void;
    const hide = () => new Promise((resolve) => (answer = () => resolve({})));
    const page = await render(WeekPlanChildPage, { child: () => Promise.resolve(child({ canHide: true })), hide });
    await page.click('weekplan.reflection.hide');
    expect(page.closing()).toBe(true);
    const leaves = page.go();
    answer();
    expect(await leaves).toBe(true);
    expect(page.closing()).toBe(false);
  });

  it('an own task: what she types while it is saved stays, and a text of another device is shown before hers goes over it', async () => {
    const withOwn = (text?: string) =>
      child({
        plan: {
          ...child().plan!,
          areas: [{ id: 'l', name: 'Lesen', tasks: text ? [{ id: 'o', text, own: true }] : [] }],
        },
      });
    let now = withOwn();
    let answer!: () => void;
    const saveOwn = vi.fn((): Promise<string> => new Promise((resolve) => (answer = () => resolve('o'))));
    const page = await render(WeekPlanChildPage, { child: () => Promise.resolve(now), saveOwn });
    await page.click('weekplan.own.add');
    await page.type('weekplan.own.text', 'Referat');
    await page.click('weekplan.own.save');
    expect(saveOwn).toHaveBeenLastCalledWith('p', '', 'l', '', 'Referat');
    await page.type('weekplan.own.text', 'Referat über Pandas');
    now = withOwn('Referat');
    answer();
    await page.settle();
    const typed = () => (page.all('weekplan.own.text')[0] as HTMLInputElement).value;
    expect(typed()).toBe('Referat über Pandas');
    expect(page.all('weekplan.own.other')).toHaveLength(0);
    // Her other device was faster.
    saveOwn.mockImplementationOnce(() => refused(GrpcStatus.ABORTED, 'stale'));
    now = withOwn('Referat über Bären');
    await page.click('weekplan.own.save');
    expect(saveOwn).toHaveBeenLastCalledWith('p', 'o', '', 'Referat', 'Referat über Pandas');
    expect(typed()).toBe('Referat über Pandas');
    expect(page.text('weekplan.own.other')).toContain('Inzwischen steht hier: «Referat über Bären»');
    await page.click('weekplan.own.save');
    expect(saveOwn).toHaveBeenLastCalledWith('p', 'o', '', 'Referat über Bären', 'Referat über Pandas');
    // The task is gone meanwhile: her words stay to be copied.
    now = withOwn();
    await page.change();
    expect(page.text('weekplan.homeless.own')).toBe('Referat über Pandas');
    await page.click('weekplan.homeless.drop');
    expect(page.all('weekplan.homeless')).toHaveLength(0);
  });

  it('prints her plan, and empty forms only for whoever makes her plans', async () => {
    const print = vi.fn(() => refused(GrpcStatus.UNAVAILABLE, 'lost'));
    const answers = [child(), child({ canEdit: true, canHide: true })];
    const page = await render(WeekPlanChildPage, { child: () => Promise.resolve(answers.shift() ?? child()), print });
    await page.click('weekplan.print');
    expect(page.all('weekprint.empty')).toHaveLength(0);
    await page.click('weekprint.go');
    expect(print).toHaveBeenLastCalledWith(['p'], false, 1, false);
    expect(page.all('weekprint.failed')).toHaveLength(1);
    await page.change();
    expect(page.all('weekprint.hidden')).toHaveLength(1);
    await page.click('weekprint.empty');
    await page.click('weekprint.compact');
    await page.click('weekprint.reflection');
    await page.click('weekprint.go');
    expect(print).toHaveBeenLastCalledWith(['nora'], true, 2, true);
  });

  it('a look back that cannot be opened is not shown as empty and has no form', async () => {
    const plan = { ...child().plan, reflection: { rowVersion: 1n, unreadable: true } };
    const page = await render(WeekPlanChildPage, { child: () => Promise.resolve(child({ plan })) });
    expect(page.all('weekplan.reflection.unreadable')).toHaveLength(1);
    expect(page.all('weekplan.reflection.edit')).toHaveLength(0);
  });
});

describe('the form of a week plan', () => {
  const start = GetWeekPlanStartResponse.fromPartial({
    name: 'Nora K.',
    levelOn: true,
    areas: ['Lesen'],
    firstDay: day(12),
    lastDay: day(19),
    previous: { id: 'old', firstDay: day(5), lastDay: day(12), areas: [{ id: 'l', name: 'Lesen' }] },
    open: [{ area: 'Lesen', task: { id: 'a', text: 'Buch' }, firstDay: day(5), lastDay: day(12) }],
  });

  it('asks about an open task again once it is taken out of the plan, and sends what was left out', async () => {
    const save = vi.fn(() => refused(GrpcStatus.FAILED_PRECONDITION, 'days_taken'));
    const page = await render(WeekPlanFormPage, { start: () => Promise.resolve(start), save }, { student: 'nora' });
    await page.click('planform.start.template');
    await page.click('planform.open.take');
    expect(page.all('planform.open.task')).toHaveLength(0);
    await page.click('planform.task.remove');
    expect(page.all('planform.open.task')).toHaveLength(1);
    await page.click('planform.open.leave');
    expect(page.all('planform.undecided')).toHaveLength(0);
    await page.click('planform.release');
    expect(save).toHaveBeenCalledWith(expect.objectContaining({ leftOut: ['a'], release: true, planId: '' }));
    expect(page.text('planform.refused')).toContain('An diesem Tag beginnt schon ein anderer Plan');
    await page.click('planform.open.again');
    expect(page.all('planform.open.task')).toHaveLength(1);
  });

  it('keeps what was typed when an open task was decided meanwhile, and takes only that task out', async () => {
    const save = vi.fn(() => refused(GrpcStatus.ABORTED, 'stale'));
    const starts = [start, { ...start, open: [] }];
    const page = await render(
      WeekPlanFormPage,
      { start: () => Promise.resolve(starts.shift()!), save },
      { student: 'nora' },
    );
    await page.click('planform.start.template');
    await page.click('planform.open.take');
    await page.click('planform.task.add');
    await page.type('planform.task.text', 'Gedicht', 1);
    await page.click('planform.release');
    expect(page.all('planform.task.text')).toHaveLength(2);
    await page.click('planform.refused.reload');
    expect(page.all('planform.task.text').map((i) => (i as HTMLInputElement).value)).toEqual(['Gedicht']);
  });

  it('is for the week of the address, and says of which plan an open task is', async () => {
    const begin = vi.fn(() => Promise.resolve(start));
    const page = await render(WeekPlanFormPage, { start: begin }, { student: 'nora', query: { week: '2027-01-04' } });
    expect(begin).toHaveBeenCalledWith('nora', '', day(4));
    await page.click('planform.start.template');
    expect(page.text('planform.open.task')).toContain('Lesen · 05.01.2027 bis 12.01.2027');
  });

  it('sends the picture and the table of a task, says why a picture is none, and wants a title for each column', async () => {
    const save = vi.fn(() => refused(GrpcStatus.FAILED_PRECONDITION, 'table_filled'));
    const answers = [refused(GrpcStatus.INVALID_ARGUMENT, 'data'), Promise.resolve('new')];
    answers[0]!.catch(() => undefined);
    const page = await render(
      WeekPlanFormPage,
      {
        start: () => Promise.resolve(start),
        pictures: () => Promise.resolve([{ id: 'buch', name: 'Buch' }]),
        picture: () => new Promise(() => undefined),
        addPicture: () => answers.shift(),
        save,
      },
      { student: 'nora' },
    );
    await page.click('planform.start.template');
    await page.click('planform.task.add');
    await page.type('planform.task.text', 'Lesen');
    await page.click('planform.task.details');
    expect(page.text('planform.picture.rule')).toBe(
      'Bitte nur Bilder verwenden, die wir verwenden dürfen, und keine Fotos von Kindern.',
    );
    const upload = async () => {
      const input = page.all('planform.picture.upload')[0] as HTMLInputElement;
      const files = new DataTransfer();
      files.items.add(new File(['x'], 'a.png', { type: 'image/png' }));
      input.files = files.files;
      input.dispatchEvent(new Event('change'));
      await page.settle();
    };
    await upload();
    expect(page.text('planform.picture.failed')).toContain('Nimm ein JPG oder PNG');
    await upload();
    expect(page.all('planform.picture.failed')).toHaveLength(0);
    await page.click('planform.table.add');
    await page.type('planform.table.column', 'gelesen');
    await page.click('planform.release');
    expect(page.text('planform.task.wrong')).toBe('Gib jeder Spalte der Tabelle einen Titel.');
    await page.click('planform.table.column.remove');
    await page.click('planform.release');
    const task = { text: 'Lesen', pictureId: 'new', table: { columns: ['gelesen'], rows: 5, cells: [] } };
    expect(save).toHaveBeenCalledWith(
      expect.objectContaining({ areas: [expect.objectContaining({ tasks: [expect.objectContaining(task)] })] }),
    );
    expect(page.text('planform.refused')).toContain('In einer Tabelle steht schon etwas');
  });

  it('does not open for a level without week plans', async () => {
    const off = Promise.resolve({ ...start, levelOn: false });
    const page = await render(WeekPlanFormPage, { start: () => off }, { student: 'nora' });
    expect(page.all('planform.off')).toHaveLength(1);
    expect(page.all('planform')).toHaveLength(0);
  });
});

describe('the overview of the week plans', () => {
  const list = ListWeekPlansResponse.fromPartial({
    firstDay: day(11),
    lastDay: day(17),
    choice: {},
    rows: [
      { studentId: 'a', name: 'Leo K.', canEdit: true, plan: { id: 'pa', firstDay: day(11), lastDay: day(15) } },
      { studentId: 'b', name: 'Nina S.', plan: { id: 'pb', firstDay: day(11), lastDay: day(15), released: true } },
    ],
  });

  it('gives a task only to children whose plans she makes, and keeps the words when it is refused', async () => {
    const addToMany = vi.fn(() => refused(GrpcStatus.FAILED_PRECONDITION, 'full'));
    const page = await render(WeekPlansPage, { list: () => Promise.resolve(list), addToMany });
    expect(page.all('weekplans.row.pick')).toHaveLength(2);
    await page.click('weekplans.many.all');
    expect(page.text('weekplans.many.open')).toBe('Aufgabe hinzufügen (1)');
    expect(page.text('weekplans.many.print')).toBe('Drucken (2)');
    await page.click('weekplans.many.open');
    await page.type('weekplans.many.area', 'Lesen');
    await page.type('weekplans.many.text', 'Gedicht');
    await page.click('weekplans.many.save');
    expect(addToMany).toHaveBeenCalledWith(['pa'], 'Lesen', expect.objectContaining({ text: 'Gedicht' }));
    expect(page.text('weekplans.many.failed')).toContain('kein Platz mehr');
    expect((page.all('weekplans.many.text')[0] as HTMLInputElement).value).toBe('Gedicht');
  });

  it('gives a task and paper only to whom the search leaves, and keeps the ticks and the words of it', async () => {
    const rows = [
      { studentId: 'a', name: 'Leo K.', canEdit: true, plan: { id: 'pa' } },
      { studentId: 'b', name: 'Mael W.', className: '3./4. Klasse', canEdit: true, plan: { id: 'pb' } },
    ];
    const two = Promise.resolve(ListWeekPlansResponse.fromPartial({ ...list, rows }));
    const addToMany = vi.fn(() => Promise.resolve(1));
    const print = vi.fn(() => refused(GrpcStatus.UNAVAILABLE, 'lost'));
    const page = await render(WeekPlansPage, { list: () => two, addToMany, print });
    await page.click('weekplans.many.all');
    await page.click('weekplans.many.open');
    await page.type('weekplans.many.area', 'Lesen');
    await page.type('weekplans.many.text', 'Gedicht');
    await page.type('search', 'niemand');
    expect(page.all('search.none')).toHaveLength(1);
    expect((page.all('weekplans.many.text')[0] as HTMLInputElement).value).toBe('Gedicht');
    expect((page.all('weekplans.many.save')[0] as HTMLButtonElement).disabled).toBe(true);
    await page.type('search', 'mael 3./4.');
    expect(page.text('search.found')).toBe('1 von 2');
    await page.click('weekplans.many.print');
    await page.click('weekprint.go');
    expect(print).toHaveBeenLastCalledWith(['pb'], false, 1, false);
    await page.click('weekplans.many.save');
    expect(addToMany).toHaveBeenCalledWith(['pb'], 'Lesen', expect.objectContaining({ text: 'Gedicht' }));
  });

  it('names the limit when more than 100 are chosen, and sends nothing', async () => {
    const rows = Array.from({ length: 101 }, (_, n) => ({
      studentId: `s${n}`,
      name: `Kind ${n}.`,
      canEdit: true,
      plan: { id: `p${n}` },
    }));
    const all = Promise.resolve(ListWeekPlansResponse.fromPartial({ ...list, rows }));
    const page = await render(WeekPlansPage, { list: () => all });
    const off = (id: string) => (page.all(id)[0] as HTMLButtonElement).disabled;
    await page.click('weekplans.many.all');
    await page.click('weekplans.many.open');
    await page.click('weekplans.many.print');
    const limit = 'Höchstens 100 auf einmal, gewählt sind 101. Wähle weniger Kinder aus.';
    expect([page.text('weekprint.many'), page.text('weekplans.many.limit')]).toEqual([limit, limit]);
    expect([off('weekprint.go'), off('weekplans.many.save')]).toEqual([true, true]);
    await page.click('weekplans.row.pick');
    expect([...page.all('weekprint.many'), ...page.all('weekplans.many.limit')]).toHaveLength(0);
    expect([off('weekprint.go'), off('weekplans.many.save')]).toEqual([false, false]);
  });

  it('a new plan is for the week she looks at', async () => {
    const rows = [{ studentId: 'a', name: 'Leo K.', canEdit: true }];
    const missing = Promise.resolve(ListWeekPlansResponse.fromPartial({ ...list, firstDay: day(4), rows }));
    const page = await render(WeekPlansPage, { list: () => missing }, { query: { week: '2027-01-04' } });
    expect(page.all('weekplans.row.new')[0]!.getAttribute('href')).toBe('/week-plans/child/a/form?week=2027-01-04');
  });

  it('a new plan is for this week while she has not leafed', async () => {
    const rows = [{ studentId: 'a', name: 'Leo K.', canEdit: true }];
    const missing = Promise.resolve(ListWeekPlansResponse.fromPartial({ ...list, rows }));
    const page = await render(WeekPlansPage, { list: () => missing });
    expect(page.all('weekplans.row.new')[0]!.getAttribute('href')).toBe('/week-plans/child/a/form?week=2027-01-11');
  });

  it('reads the week of the address', () => {
    expect(dayOf('2027-01-04')).toEqual({ year: 2027, month: 1, day: 4 });
    expect(dayOf('gestern')).toBeUndefined();
    expect(isoOf({ year: 2026, month: 12, day: 28 }, 7)).toBe('2027-01-04');
  });
});

describe('the levels with week plans', () => {
  it('begins with an example, refuses an area twice and keeps the form over somebody else’s save', async () => {
    const level = WeekPlanLevel.fromPartial({ levelId: 'm', name: 'Mittelstufe' });
    const saveLevel = vi.fn(() => refused(GrpcStatus.ABORTED, 'stale'));
    const page = await render(WeekPlanLevelsPage, { levels: () => Promise.resolve([level]), saveLevel });
    await page.click('level.edit');
    expect(page.all('level.area.name').map((i) => (i as HTMLInputElement).value)).toEqual([
      'Lesen',
      'Schreiben',
      'Rechnen',
      'Franz/Sonstiges',
    ]);
    await page.click('level.enabled');
    await page.type('level.area.name', 'lesen', 1);
    await page.click('level.save');
    expect(page.text('level.refused')).toBe('Diesen Bereich gibt es schon.');
    expect(saveLevel).not.toHaveBeenCalled();
    await page.click('level.area.remove', 1);
    await page.click('level.save');
    expect(saveLevel).toHaveBeenCalledWith(
      expect.objectContaining({ enabled: true, areas: ['Lesen', 'Rechnen', 'Franz/Sonstiges'] }),
    );
    expect(page.all('level.refused.reload')).toHaveLength(1);
    expect(page.all('level.area.name')).toHaveLength(3);
    expect(wrongLevel({ enabled: true, areas: [' '] })).toBe('weekplans.error.noArea');
  });

  it('a picture added while the collection still loads is kept, and the older list does not take it away', async () => {
    let older!: (list: unknown[]) => void;
    const lists = [
      new Promise((resolve) => (older = resolve)),
      Promise.resolve([{ id: 'new', name: 'Buch' }]),
      Promise.resolve([]),
    ];
    const addPicture = vi.fn(() => Promise.resolve('new'));
    const page = await render(WeekPlanLevelsPage, {
      levels: () => Promise.resolve([]),
      pictures: () => lists.shift(),
      picture: () => new Promise(() => undefined),
      addPicture,
    });
    await page.type('weekplans.pictures.name', 'Buch');
    const input = page.all('weekplans.pictures.add')[0] as HTMLInputElement;
    const files = new DataTransfer();
    files.items.add(new File(['x'], 'a.png', { type: 'image/png' }));
    input.files = files.files;
    input.dispatchEvent(new Event('change'));
    await page.settle();
    older([]);
    await page.settle();
    expect(addPicture).toHaveBeenCalledWith(expect.any(File), 'Buch');
    expect(page.all('weekplans.pictures.item')).toHaveLength(1);
    await page.change(); // another school admin took it out
    expect(page.all('weekplans.pictures.item')).toHaveLength(0);
  });

  it('a picture of the school needs a name, and the time the plans stay is kept over somebody else’s save', async () => {
    const saveKeep = vi.fn(() => refused(GrpcStatus.ABORTED, 'stale'));
    const addPicture = vi.fn(() => Promise.resolve('new'));
    const page = await render(WeekPlanLevelsPage, { levels: () => Promise.resolve([]), saveKeep, addPicture });
    const input = page.all('weekplans.pictures.add')[0] as HTMLInputElement;
    const files = new DataTransfer();
    files.items.add(new File(['x'], 'a.png', { type: 'image/png' }));
    input.files = files.files;
    input.dispatchEvent(new Event('change'));
    await page.settle();
    expect(page.text('weekplans.pictures.failed')).toBe('Schreibe zuerst, was das Bild zeigt.');
    expect(addPicture).not.toHaveBeenCalled();
    const years = page.all('weekplans.keep.years')[0] as HTMLSelectElement;
    years.value = '3';
    years.dispatchEvent(new Event('change'));
    await page.click('weekplans.keep.save');
    expect(saveKeep).toHaveBeenCalledWith(3, 1n);
    expect(page.all('weekplans.keep.failed.reload')).toHaveLength(1);
    expect(years.value).toBe('3');
  });
});
