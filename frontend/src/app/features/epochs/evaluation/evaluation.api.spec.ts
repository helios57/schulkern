import { DestroyRef, Injector, runInInjectionContext } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ConnectionState, NG_GO_RPC_CLIENT } from 'nggorpc';
import { Subject } from 'rxjs';
import { describe, expect, it } from 'vitest';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';
import { EvaluationApi } from './evaluation.api';

// A feedback and a year summary are saved with every letter typed in the school: only a screen that shows the text loads again.

const V1 = 'schulkern.epochs.v1.';

describe('the live events of the evaluation', () => {
  it('moves a screen for its own offering and student only', () => {
    const events = new Map<string, Subject<{ entityId: string }>>();
    const of = (type: string) => events.get(type) ?? events.set(type, new Subject()).get(type)!;
    const state = new Subject<ConnectionState>();
    TestBed.configureTestingModule({
      providers: [
        EvaluationApi,
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({}), connectionState$: state } },
        { provide: EventStream, useValue: { of, snapshots: new Subject<void>() } },
      ],
    });
    const api = TestBed.inject(EvaluationApi);
    const injector = TestBed.inject(Injector);
    const shown = runInInjectionContext(injector, () =>
      api.follow({ offering: (id) => id === 'o1', student: (id) => id === 's1' }, TestBed.inject(DestroyRef)),
    );
    of(`${V1}OfferingFeedbackChanged`).next({ entityId: 'o2' });
    of(`${V1}YearSummaryChanged`).next({ entityId: 's2' });
    expect([shown(), api.changes()]).toEqual([0, 0]);
    of(`${V1}OfferingFeedbackChanged`).next({ entityId: 'o1' });
    expect(shown()).toBe(1);
    of(`${V1}YearSummaryChanged`).next({ entityId: 's1' });
    expect([shown(), api.changes()]).toEqual([2, 0]);
    of(`${V1}CompletionsChanged`).next({ entityId: 'x' });
    expect(api.changes()).toBe(1);
    // A level added or renamed in the settings: the card of the evaluations lists the levels.
    of(SETTINGS_CHANGED).next({ entityId: 'x' });
    expect(api.changes()).toBe(2);
    state.next(ConnectionState.Reconnecting);
    expect(api.connects()).toBe(0);
    state.next(ConnectionState.Connected);
    expect(api.connects()).toBe(1);
  });
});
