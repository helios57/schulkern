import { Subject, defer, NEVER, of } from 'rxjs';
import { TestBed } from '@angular/core/testing';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { expect, it } from 'vitest';
import { LevelEvaluation, LevelEvaluationMode } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { I18n } from '../../../core/i18n/i18n';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';
import { epochsDictionary } from '../epochs.i18n';
import { EvaluationApi } from '../evaluation/evaluation.api';
import { LevelBandsPanel } from './level-bands-panel';
import { LevelEvaluations } from './level-evaluations';

// The page of the settings asks for much at once and the server refuses the ninth open call: *Wochenstunden*, *Auswertung* and *Module, die
// nicht zählen* are one call after the other, never three.
it('loads the bands first, then the evaluations once for both cards, also after a change', async () => {
  const mode = LevelEvaluationMode.LEVEL_EVALUATION_MODE_COMPLETION_SHEET;
  const asked: string[] = [];
  let bands = new Subject<unknown>();
  const events = new Map<string, Subject<unknown>>();
  const transport = {
    request: (_: unknown, method: { name: string }) =>
      defer(() => {
        asked.push(method.name);
        return method.name === 'ListLevelWorkloadBands'
          ? bands
          : of({ levels: [{ levelId: 'o', name: 'Oberstufe', mode, showsExcludedModules: false }] });
      }),
  };
  TestBed.configureTestingModule({
    providers: [
      { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport, connectionState$: NEVER } },
      {
        provide: EventStream,
        useValue: {
          of: (type: string) => events.get(type) ?? events.set(type, new Subject()).get(type),
          snapshots: NEVER,
        },
      },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('epochs', epochsDictionary);
  const fixture = TestBed.createComponent(LevelBandsPanel);
  const settle = async () => {
    for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
  };
  const answer = async () => {
    bands.next({ levels: [] });
    bands.complete();
    await settle();
  };
  // The panel registers its texts itself and asks once they are there.
  await i18n.register('epochs', epochsDictionary);
  await settle();
  expect(asked).toEqual(['ListLevelWorkloadBands']);
  await answer();
  expect(asked).toEqual(['ListLevelWorkloadBands', 'ListLevelEvaluations']);
  const el: HTMLElement = fixture.nativeElement;
  expect(el.querySelectorAll('[data-e2e="settings.evaluation.mode"]')).toHaveLength(1);
  expect(el.querySelectorAll('[data-e2e="settings.excluded.box"]')).toHaveLength(1);

  // The settings changed: both again, in the same order. A change of the evaluations alone leaves the bands.
  bands = new Subject<unknown>();
  events.get(SETTINGS_CHANGED)!.next({});
  await settle();
  expect(asked.slice(2)).toEqual(['ListLevelWorkloadBands']);
  await answer();
  expect(asked.slice(3)).toEqual(['ListLevelEvaluations']);
  events.get('schulkern.epochs.v1.LevelEvaluationsChanged')!.next({});
  await settle();
  expect(asked.slice(4)).toEqual(['ListLevelEvaluations']);
});

it('saves of the two cards run one after the other, and an older read never takes a save off the screen', async () => {
  const level = (mode: LevelEvaluationMode, showsExcludedModules: boolean): LevelEvaluation => ({
    levelId: 'o',
    name: 'Oberstufe',
    mode,
    showsExcludedModules,
  });
  const { LEVEL_EVALUATION_MODE_COMPLETION_SHEET: SHEET, LEVEL_EVALUATION_MODE_FEEDBACK: FEEDBACK } =
    LevelEvaluationMode;
  let stored = level(SHEET, false);
  const log: string[] = [];
  const answers: (() => void)[] = [];
  const answer = async <V>(name: string, value: V): Promise<V> => {
    log.push(name);
    await new Promise<void>((r) => answers.push(r));
    return value;
  };
  const api = {
    levels: () => answer('read', [stored]),
    saveLevels: (key: string, [l]: LevelEvaluation[]) => {
      stored = l!;
      return answer(key, { levels: [stored], savedAt: undefined });
    },
  };
  TestBed.configureTestingModule({ providers: [LevelEvaluations, { provide: EvaluationApi, useValue: api }] });
  const store = TestBed.inject(LevelEvaluations);
  const turns = async () => {
    for (let n = 0; n < 10; n++) await Promise.resolve();
  };
  const read = store.refresh();
  const first = store.save('first', [level(FEEDBACK, false)], []);
  const second = store.save('second', [level(FEEDBACK, true)], []);
  await turns();
  expect(log).toEqual(['read', 'first']);
  answers[1]!();
  await first;
  await turns();
  expect(log).toEqual(['read', 'first', 'second']);
  // The read from before the first save answers now: it is asked again and changes nothing meanwhile.
  answers[0]!();
  await turns();
  expect(store.levels()[0]!.mode).toBe(FEEDBACK);
  expect(log.at(-1)).toBe('read');
  answers[2]!();
  await second;
  answers[3]!();
  await turns();
  answers[4]?.();
  await read;
  expect(store.levels()).toEqual([level(FEEDBACK, true)]);
});
