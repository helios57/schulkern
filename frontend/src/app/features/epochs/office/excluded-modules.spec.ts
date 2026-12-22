import { TestBed } from '@angular/core/testing';
import { signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { LevelEvaluation, LevelEvaluationMode } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { I18n } from '../../../core/i18n/i18n';
import { EvaluationApi } from '../evaluation/evaluation.api';
import { ExcludedModulesPanel } from './excluded-modules';

const SHEET = LevelEvaluationMode.LEVEL_EVALUATION_MODE_COMPLETION_SHEET;
const FEEDBACK = LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK;
const levels = (shown: boolean): LevelEvaluation[] => [
  { levelId: 'm', name: 'Mittelstufe', mode: FEEDBACK, showsExcludedModules: false },
  { levelId: 'o', name: 'Oberstufe', mode: SHEET, showsExcludedModules: shown },
];

describe('the levels that show modules that do not count', () => {
  const saveLevels = vi.fn((_key: string, sent: LevelEvaluation[]) =>
    Promise.resolve({ levels: levels(!!sent[0]!.showsExcludedModules), savedAt: new Date(0) }),
  );
  const changes = signal(0);
  /** What the server holds for the Oberstufe. */
  let shown = false;
  let panel: HTMLElement;
  let settle: () => Promise<void>;

  beforeEach(async () => {
    saveLevels.mockClear();
    shown = false;
    TestBed.configureTestingModule({
      imports: [ExcludedModulesPanel],
      providers: [{ provide: I18n, useValue: { t: (k: string) => k, locale: () => 'de-CH' } }],
    });
    TestBed.overrideComponent(ExcludedModulesPanel, {
      set: {
        providers: [
          {
            provide: EvaluationApi,
            useValue: { changes, levels: () => Promise.resolve(levels(shown)), saveLevels },
          },
        ],
      },
    });
    const fixture = TestBed.createComponent(ExcludedModulesPanel);
    settle = async () => {
      await fixture.whenStable();
      fixture.detectChanges();
    };
    fixture.detectChanges();
    await settle();
    panel = fixture.nativeElement as HTMLElement;
  });

  const all = (id: string) => [...panel.querySelectorAll<HTMLElement>(`[data-e2e="settings.excluded.${id}"]`)];

  it('has a choice only for a level with completion sheets, and sends only the mark of what was changed', async () => {
    expect(all('state').map((e) => e.textContent!.trim())).toEqual(['epochs.ex.feedback', 'epochs.ex.hidden']);
    expect(all('box')).toHaveLength(1);
    expect(all('save')).toHaveLength(0);
    all('box')[0]!.click();
    await settle();
    all('save')[0]!.click();
    await settle();
    expect(saveLevels.mock.calls[0]![1]).toEqual([
      {
        levelId: 'o',
        name: '',
        mode: LevelEvaluationMode.LEVEL_EVALUATION_MODE_UNSPECIFIED,
        showsExcludedModules: true,
      },
    ]);
    expect(all('state').at(-1)!.textContent).toContain('epochs.ex.shown');
    expect(all('save')).toHaveLength(0);
  });

  it('takes a tick back without saving', async () => {
    all('box')[0]!.click();
    await settle();
    all('cancel')[0]!.click();
    await settle();
    expect(saveLevels).not.toHaveBeenCalled();
    expect(all('state').at(-1)!.textContent).toContain('epochs.ex.hidden');
  });

  it('keeps a tick made while the save runs, and saves it next', async () => {
    let answer: () => void = () => undefined;
    saveLevels.mockImplementationOnce(async (_key, sent) => {
      await new Promise<void>((r) => (answer = r));
      return { levels: levels(!!sent[0]!.showsExcludedModules), savedAt: new Date(0) };
    });
    const box = () => all('box')[0] as HTMLInputElement;
    box().click();
    await settle();
    all('save')[0]!.click();
    await settle();
    box().click();
    await settle();
    answer();
    await settle();
    await settle();
    expect(box().checked).toBe(false);
    expect(all('save')).toHaveLength(1);
    all('save')[0]!.click();
    await settle();
    expect(saveLevels.mock.calls.map((c) => c[1][0]!.showsExcludedModules)).toEqual([true, false]);
  });

  it('sends each ticked level as it was, and keeps the tick when somebody else saved meanwhile', async () => {
    saveLevels.mockImplementationOnce(() => Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale')));
    all('box')[0]!.click();
    await settle();
    all('save')[0]!.click();
    await settle();
    expect((saveLevels.mock.calls[0] as unknown[])[2]).toEqual([levels(false)[1]]);
    expect(all('failed')[0]!.textContent).toContain('settings.error.stale');
    expect((all('box')[0] as HTMLInputElement).checked).toBe(true);
    // *Neuen Stand laden* drops the tick.
    all('failed.reload')[0]!.click();
    await settle();
    await settle();
    expect((all('box')[0] as HTMLInputElement).checked).toBe(false);
  });

  it('forgets a tick that is undone, so a later change of somebody else shows', async () => {
    all('box')[0]!.click();
    await settle();
    all('box')[0]!.click();
    await settle();
    expect(all('save')).toHaveLength(0);
    shown = true;
    changes.update((n) => n + 1);
    await settle();
    await settle();
    expect((all('box')[0] as HTMLInputElement).checked).toBe(true);
    expect(all('save')).toHaveLength(0);
  });
});
