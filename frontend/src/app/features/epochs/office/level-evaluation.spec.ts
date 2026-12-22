import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { describe, expect, it } from 'vitest';
import { LevelEvaluation, LevelEvaluationMode } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { I18n } from '../../../core/i18n/i18n';
import { epochsDictionary } from '../epochs.i18n';
import { EvaluationApi } from '../evaluation/evaluation.api';
import { LevelEvaluationPanel } from './level-evaluation';
import { LevelEvaluations } from './level-evaluations';

// *Auswertung* of the levels (slice 2F.12): one save carries only what was changed.

const SHEET = LevelEvaluationMode.LEVEL_EVALUATION_MODE_COMPLETION_SHEET;
const FEEDBACK = LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK;
const YEAR = LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK_YEAR_REPORT;
const levels: LevelEvaluation[] = [
  { levelId: 'a', name: 'Mittelstufe', mode: SHEET },
  { levelId: 'b', name: 'Oberstufe', mode: SHEET },
];

async function panel(
  save: (l: LevelEvaluation[], opened: LevelEvaluation[]) => Promise<{ levels: LevelEvaluation[]; savedAt: Date }>,
  stored = () => levels,
) {
  const api = {
    levels: () => Promise.resolve(stored()),
    saveLevels: (_: string, l: LevelEvaluation[], opened: LevelEvaluation[]) => save(l, opened),
  };
  TestBed.configureTestingModule({ providers: [LevelEvaluations, { provide: EvaluationApi, useValue: api }] });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('epochs', epochsDictionary);
  const fixture = TestBed.createComponent(LevelEvaluationPanel);
  await TestBed.inject(LevelEvaluations).refresh();
  const settle = async () => {
    for (let round = 0; round < 6; round++) {
      fixture.detectChanges();
      await fixture.whenStable();
      for (let tick = 0; tick < 5; tick++) await Promise.resolve();
    }
    fixture.detectChanges();
  };
  await settle();
  const el = fixture.nativeElement as HTMLElement;
  const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="settings.evaluation.${id}"]`);
  const choose = async (index: number, mode: LevelEvaluationMode) => {
    const select = el.querySelectorAll<HTMLSelectElement>('[data-e2e="settings.evaluation.mode"]')[index]!;
    select.value = String(mode);
    select.dispatchEvent(new Event('change'));
    await settle();
  };
  const changed = async () => {
    await TestBed.inject(LevelEvaluations).refresh();
    await settle();
  };
  const modes = () =>
    [...el.querySelectorAll<HTMLSelectElement>('[data-e2e="settings.evaluation.mode"]')].map((s) => Number(s.value));
  return { at, choose, settle, changed, modes };
}

describe('the evaluation of the levels', () => {
  it('offers a save only for a change and sends only the changed level', async () => {
    const sent: LevelEvaluation[][] = [];
    const p = await panel((l) => {
      sent.push(l);
      return Promise.resolve({ levels: [{ ...levels[0]!, mode: FEEDBACK }, levels[1]!], savedAt: new Date(0) });
    });
    expect(p.at('save')).toBeNull();
    await p.choose(0, FEEDBACK);
    await p.choose(1, FEEDBACK);
    await p.choose(1, SHEET);
    p.at('save')!.click();
    await p.settle();
    expect(sent).toEqual([[{ levelId: 'a', name: 'Mittelstufe', mode: FEEDBACK }]]);
    expect(p.at('saved')!.textContent).toContain('settings.saved');
    expect(p.at('save')).toBeNull();
  });

  it('keeps the choice and says so when the save fails', async () => {
    const p = await panel(() => Promise.reject(new Error('offline')));
    await p.choose(0, FEEDBACK);
    p.at('save')!.click();
    await p.settle();
    expect(p.at('failed')).not.toBeNull();
    expect(p.at('save')).not.toBeNull();
    p.at('cancel')!.click();
    await p.settle();
    expect(p.at('save')).toBeNull();
  });

  it('keeps a choice made while the save runs, and saves it next on the state that is stored then', async () => {
    let answer: () => void = () => undefined;
    const calls: { sent: LevelEvaluation[]; opened: LevelEvaluation[] }[] = [];
    const p = await panel(async (sent, opened) => {
      calls.push({ sent, opened });
      if (calls.length === 1) await new Promise<void>((resolve) => (answer = resolve));
      return { levels: levels.map((l) => sent.find((s) => s.levelId === l.levelId) ?? l), savedAt: new Date(0) };
    });
    await p.choose(0, FEEDBACK);
    p.at('save')!.click();
    await p.settle();
    // Back to the sheet, which is stored until the answer comes, and another level.
    await p.choose(0, SHEET);
    await p.choose(1, YEAR);
    answer();
    await p.settle();
    expect(p.modes()).toEqual([SHEET, YEAR]);
    p.at('save')!.click();
    await p.settle();
    expect(calls[1]!.sent.map((l) => [l.levelId, l.mode])).toEqual([
      ['a', SHEET],
      ['b', YEAR],
    ]);
    expect(calls[1]!.opened.map((l) => [l.levelId, l.mode])).toEqual([
      ['a', FEEDBACK],
      ['b', SHEET],
    ]);
    expect(p.at('save')).toBeNull();
  });

  // Issue 364, UJ-17.E118: two admins on one card.
  it('sends what each level was when it was chosen, keeps a refused choice and drops it only with the new state', async () => {
    let now = levels;
    const opened: LevelEvaluation[][] = [];
    const p = await panel(
      (_, seen) => {
        opened.push(seen);
        return Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
      },
      () => now,
    );
    await p.choose(0, FEEDBACK);
    now = [{ ...levels[0]!, mode: YEAR }, levels[1]!];
    await p.changed();
    expect(p.modes()).toEqual([FEEDBACK, SHEET]);
    for (let save = 0; save < 2; save++) {
      p.at('save')!.click();
      await p.settle();
      expect(p.at('failed')!.textContent).toContain('settings.error.stale');
    }
    expect(opened).toEqual([[levels[0]], [levels[0]]]);
    expect(p.modes()).toEqual([FEEDBACK, SHEET]);
    p.at('failed.reload')!.click();
    await p.settle();
    expect(p.at('failed')).toBeNull();
    expect(p.at('save')).toBeNull();
    expect(p.modes()).toEqual([YEAR, SHEET]);
    // Chosen on the new state, a level compares with that one.
    await p.choose(0, SHEET);
    p.at('save')!.click();
    await p.settle();
    expect(opened.at(-1)).toEqual([now[0]]);
  });
});
