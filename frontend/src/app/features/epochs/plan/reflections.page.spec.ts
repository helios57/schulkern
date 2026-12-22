import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { MyGoal, PlanReflections } from '../../../../gen/schulkern/epochs/v1/completions';
import {
  ModuleSatisfaction,
  QuestionAnswer,
  Satisfaction,
  StatementAnswer,
} from '../../../../gen/schulkern/epochs/v1/reflections';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { MyGoalField } from './my-goal';
import { PlanApi } from './plan.api';
import { PlanNotesApi } from './plan-notes.api';
import { planDictionary } from './plan.i18n';
import { reflectionDictionary } from './reflection.i18n';
import { ReflectionsPage } from './reflections.page';

// Slices 2F.4 and 2F.11: what the page of the weekly and epoch reflection does when a save fails, is refused or overlaps with a read
// (UJ-15.S32, S47, E33). The API here is a small server that keeps what is saved and can reject, wait and answer late.

const day = (year: number, month: number, d: number) => ({ year, month, day: d });

interface Given {
  catalogId: string;
  moduleLevels: ModuleSatisfaction[];
  statements: StatementAnswer[];
  texts: QuestionAnswer[];
}

describe('the weekly and epoch reflection', () => {
  async function render() {
    const changes = signal(0);
    // What the server holds: the answers of the weeks from the 9th and the 16th, and of the epoch.
    const server = {
      over: false,
      catalogId: 'v1',
      statements: [
        [0, 0],
        [0, 0],
      ],
      levels: [Satisfaction.SATISFACTION_UNSPECIFIED, Satisfaction.SATISFACTION_UNSPECIFIED],
      texts: ['', ''],
      earlier: ['', '', ''],
    };
    const calls = { reads: 0, saves: [] as (Given & { week: number })[] };
    const outcome: { fail: unknown; gate?: Promise<void>; readGate?: Promise<void> } = { fail: undefined };
    const catalog = (catalogId: string, first: string) => ({
      catalogId,
      scale: [{ key: 'scale.1' }, { text: 'Fast nie' }],
      statements: [{ text: first }, { key: 'statement.9' }],
      questions: [{ key: 'question.1' }, { text: 'Was noch?' }],
    });
    const state = () =>
      PlanReflections.fromPartial({
        studentId: 's1',
        epochId: 'e2',
        epochNumber: 2,
        canEdit: !server.over,
        over: server.over,
        catalogs: [catalog('v1', 'Ich lerne.'), catalog('v2', 'Ich übe.')],
        modules: [
          { id: 'm1', title: 'Holzwerkstatt II', subject: 'Werken', workloadTenths: 20 },
          { id: 'm2', title: 'Lernzeit' },
        ],
        totalTenths: 20,
        weeks: [9, 16].map((d, i) => ({
          weekStart: day(2026, 11, d),
          weekEnd: day(2026, 11, d + 4),
          answers: server.earlier,
          catalogId: server.statements[i]!.some((a) => a > 0) ? 'v1' : server.catalogId,
          statements: [...server.statements[i]!],
          moduleLevels: [server.levels[i]!, Satisfaction.SATISFACTION_UNSPECIFIED],
          filled: server.statements[i]!.some((a) => a > 0) || server.levels[i]! > 0,
        })),
        epochCatalogId: server.texts.some((t) => t) ? 'v1' : server.catalogId,
        epochTexts: [...server.texts],
        epochAnswers: ['', '', ''],
      });
    const api = {
      changes,
      goal: () => Promise.resolve(MyGoal.fromPartial({ canEdit: true })),
      reflections: async () => {
        calls.reads += 1;
        const r = state();
        await outcome.readGate;
        return r;
      },
      saveReflection: async (_s: string, _e: string, start: { day: number } | undefined, given: Given) => {
        calls.saves.push({ week: start?.day ?? 0, ...given });
        const { fail, gate } = outcome;
        await gate;
        if (fail !== undefined) throw fail as Error;
        const i = start?.day === 16 ? 1 : 0;
        for (const a of given.statements) server.statements[i]![a.statement - 1] = a.answer;
        for (const m of given.moduleLevels) server.levels[i] = m.level;
        for (const t of given.texts) server.texts[t.question - 1] = t.text.trim();
        return state();
      },
    };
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
    TestBed.overrideComponent(ReflectionsPage, providers);
    // The page holds the field *Mein Ziel*, which reads the goal through the same API.
    TestBed.overrideComponent(MyGoalField, providers);
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('plan', planDictionary);
    await i18n.register('reflection', reflectionDictionary);
    const fixture = TestBed.createComponent(ReflectionsPage);
    const settle = async () => {
      // The page loads and saves through promises: let them run, and draw after each round.
      for (let round = 0; round < 6; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
        for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      }
      fixture.detectChanges();
    };
    await settle();
    const el: HTMLElement = fixture.nativeElement;
    const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
    const texts = (id: string) => all(id).map((e) => e.textContent!.trim().replace(/\s+/g, ' '));
    const click = async (id: string, nth = 0) => {
      all(id)[nth]!.click();
      await settle();
    };
    /** The answers chosen in the shown week, one per statement ("" for none). */
    const chosen = () =>
      all('rw.statement').map((s) => s.querySelector('[aria-pressed="true"]')?.textContent?.trim() ?? '');
    const field = (n: number) => all(`re.answer.${n}`)[0] as HTMLTextAreaElement;
    const type = async (n: number, text: string) => {
      field(n).value = text;
      field(n).dispatchEvent(new Event('input'));
      await settle();
    };
    const reload = async () => {
      changes.update((n) => n + 1);
      await settle();
    };
    const hold = () => {
      let release!: () => void;
      const gate = new Promise<void>((r) => (release = r));
      return { gate, release };
    };
    return { all, texts, click, chosen, field, type, reload, settle, hold, server, calls, outcome };
  }

  it('shows the modules with subject, hours and total, the statements of the school, and saves one answer at a time', async () => {
    const page = await render();
    expect(page.texts('nt.week.state')).toEqual(['leer', 'leer']);
    expect(page.texts('rw.module.subject')).toEqual(['Werken', 'ohne Fach']);
    expect(page.texts('rw.module.ws')).toEqual(['2', '–']);
    expect(page.texts('rw.total')).toEqual(['Module belegt für total 2 Wochenstunden']);
    expect(page.texts('rw.statement.text')).toEqual(['1. Ich lerne.', '2. Ich arbeite konzentriert.']);
    expect(page.texts('rw.answer.2')).toEqual(['Fast nie', 'Fast nie']);

    await page.click('rw.level.1');
    await page.click('rw.answer.2', 1);
    expect(page.calls.saves).toEqual([
      expect.objectContaining({ week: 9, moduleLevels: [{ moduleId: 'm1', level: 1 }], statements: [] }),
      expect.objectContaining({ week: 9, moduleLevels: [], statements: [{ statement: 2, answer: 2 }] }),
    ]);
    expect(page.chosen()).toEqual(['', 'Fast nie']);
    expect(page.texts('nt.week.state')).toEqual(['ausgefüllt', 'leer']);
    expect(page.texts('nt.status')).toEqual(['Gespeichert.']);
    // The same answer again takes it back.
    await page.click('rw.answer.2', 1);
    expect(page.calls.saves.at(-1)!.statements).toEqual([{ statement: 2, answer: 0 }]);
    expect(page.chosen()).toEqual(['', '']);
  });

  it('keeps what is given and says Nicht gespeichert, and saves it again on the next snapshot', async () => {
    const page = await render();
    page.outcome.fail = new Error('connection closed');
    await page.click('rw.answer.1');
    expect(page.chosen()).toEqual(['Immer', '']);
    expect(page.texts('nt.status')[0]).toContain('Nicht gespeichert');
    page.outcome.fail = undefined;
    await page.reload();
    expect(page.server.statements[0]).toEqual([1, 0]);
    expect(page.chosen()).toEqual(['Immer', '']);
    expect(page.texts('nt.status')).toEqual(['Gespeichert.']);
  });

  it('does not let a read that began before an answer take it back', async () => {
    const page = await render();
    const held = page.hold();
    page.outcome.readGate = held.gate;
    await page.reload();
    page.outcome.readGate = undefined;
    await page.click('rw.answer.1');
    held.release();
    await page.settle();
    expect(page.chosen()).toEqual(['Immer', '']);
    await page.click('rw.answer.1', 1);
    expect(page.server.statements[0]).toEqual([1, 1]);
  });

  it("shows the newest read when two answer in the other order, and saves nothing of another person's", async () => {
    const page = await render();
    const held = page.hold();
    page.outcome.readGate = held.gate;
    await page.reload();
    // The other guardian answers; her event reads again, and that read answers first.
    page.outcome.readGate = undefined;
    page.server.statements[0] = [2, 0];
    await page.reload();
    held.release();
    await page.settle();
    expect(page.chosen()).toEqual(['Fast nie', '']);
    await page.click('rw.answer.1', 1);
    expect(page.calls.saves.at(-1)!.statements).toEqual([{ statement: 2, answer: 1 }]);
    expect(page.server.statements[0]).toEqual([2, 1]);
  });

  it('saves every answer given while a save runs, in two weeks, and reads once more afterwards', async () => {
    const page = await render();
    const held = page.hold();
    page.outcome.gate = held.gate;
    await page.click('rw.answer.1');
    await page.click('rw.answer.2', 1);
    await page.click('nt.week', 1);
    await page.click('rw.answer.1');
    // Another person's change arrives meanwhile: it is not shown before the answers are saved.
    page.server.levels[1] = Satisfaction.SATISFACTION_NOT;
    const before = page.calls.reads;
    await page.reload();
    held.release();
    await page.settle();
    expect(page.server.statements).toEqual([
      [1, 2],
      [1, 0],
    ]);
    expect(page.chosen()).toEqual(['Immer', '']);
    expect(page.all('rw.level.4')[0]!.getAttribute('aria-pressed')).toBe('true');
    expect(page.calls.reads - before).toBe(2);
  });

  it('answers the statements that were on the screen when the school changed them meanwhile', async () => {
    const page = await render();
    const held = page.hold();
    page.outcome.gate = held.gate;
    await page.click('rw.answer.1');
    page.server.catalogId = 'v2';
    await page.reload();
    expect(page.texts('rw.statement.text')[0]).toBe('1. Ich lerne.');
    held.release();
    await page.settle();
    expect(page.calls.saves[0]!.catalogId).toBe('v1');
    expect(page.texts('rw.statement.text')[0]).toBe('1. Ich lerne.');
    // The empty week shows the new ones.
    await page.click('nt.week', 1);
    expect(page.texts('rw.statement.text')[0]).toBe('1. Ich übe.');
    await page.click('rw.answer.1');
    expect(page.calls.saves.at(-1)).toMatchObject({ week: 16, catalogId: 'v2' });
  });

  it('saves the epoch reflection as it is typed, keeps a space at the end and says Höchstens 2000 Zeichen. (UJ-15.E33)', async () => {
    const page = await render();
    await page.click('nt.tab.epoch');
    await page.type(1, 'Sägen ');
    expect(page.field(1).value).toBe('Sägen ');
    expect(page.server.texts).toEqual(['Sägen', '']);
    const saves = page.calls.saves.length;
    await page.type(1, 'ä'.repeat(2001));
    expect(page.calls.saves.length).toBe(saves);
    expect(page.server.texts[0]).toBe('Sägen');
    expect(page.all('nt.epoch.card')[0]!.textContent).toContain('Höchstens 2000 Zeichen.');
    // An answer next to it is saved without the long one.
    await page.type(2, 'Mehr.');
    expect(page.calls.saves.at(-1)!.texts).toEqual([{ question: 2, text: 'Mehr.' }]);
    expect(page.field(1).value.length).toBe(2001);
    await page.type(1, 'ä'.repeat(2000));
    expect(page.server.texts[0]).toBe('ä'.repeat(2000));
    expect(page.all('nt.epoch.card')[0]!.textContent).not.toContain('Höchstens 2000 Zeichen.');
  });

  it('drops what is given and loads again when the epoch ended meanwhile (epoch_over)', async () => {
    const page = await render();
    page.server.over = true;
    page.server.earlier = ['Alt.', '', ''];
    page.outcome.fail = new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'epoch_over');
    await page.click('rw.answer.1');
    expect(page.all('rw.answer.1')).toEqual([]);
    expect(page.texts('rw.answer.shown')).toEqual(['Keine Antwort.', 'Keine Antwort.']);
    // The answers to the earlier questions stay readable.
    expect(page.texts('rw.earlier')[0]).toContain('Alt.');
  });
});
