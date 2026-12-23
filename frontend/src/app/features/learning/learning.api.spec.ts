import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ConnectionState, NG_GO_RPC_CLIENT } from 'nggorpc';
import { NEVER, Observable, Subject } from 'rxjs';
import { beforeEach, describe, expect, it } from 'vitest';
import { YearReportPart } from '../../../gen/schulkern/learning/v1/year_report_template';
import { LearningApi } from './learning.api';

// What leaves the page, and what does not (REQ-CUST-ACAD-071; UJ-02.E80): nothing waits for a connection, and nothing is sent for somebody
// who took it back or signed out.

let sent: {
  request: { idempotencyKey: string; text: string };
  answer: Subject<{ rowVersion: bigint }>;
  open: boolean;
}[];
const state = signal(ConnectionState.Connected);
let api: LearningApi;

beforeEach(() => {
  sent = [];
  state.set(ConnectionState.Connected);
  TestBed.configureTestingModule({
    providers: [
      LearningApi,
      {
        provide: NG_GO_RPC_CLIENT,
        useValue: {
          connectionState: state,
          connectionState$: NEVER,
          createTransport: () => ({
            request: (_service: object, _method: object, request: { idempotencyKey: string; text: string }) =>
              new Observable((out) => {
                const call = { request, answer: new Subject<{ rowVersion: bigint }>(), open: true };
                sent.push(call);
                const sub = call.answer.subscribe(out);
                return () => {
                  call.open = false;
                  sub.unsubscribe();
                };
              }),
          }),
        },
      },
    ],
  });
  api = TestBed.inject(LearningApi);
});

const save = (text: string, stop?: AbortSignal) =>
  api.saveSentence('s1', text, 1n, { otherLevel: false, fromGrade: undefined }, stop);

describe('a command', () => {
  it('fails at once without a connection, and is not sent later', async () => {
    state.set(ConnectionState.Reconnecting);
    await expect(save('Sie half anderen.')).rejects.toThrow('no connection');
    state.set(ConnectionState.Connected);
    expect(sent).toEqual([]);
  });

  it('fails at once when the device says that it has no network', async () => {
    const line = Object.getOwnPropertyDescriptor(Navigator.prototype, 'onLine')!;
    try {
      Object.defineProperty(navigator, 'onLine', { configurable: true, value: false });
      window.dispatchEvent(new Event('offline'));
      expect(api.connected()).toBe(false);
      await expect(save('Sie half anderen.')).rejects.toThrow('no connection');
    } finally {
      Reflect.deleteProperty(navigator, 'onLine');
      expect(line).toBeDefined();
      window.dispatchEvent(new Event('online'));
    }
    expect(api.connected()).toBe(true);
    expect(sent).toEqual([]);
  });

  it('ends when it is taken back, and when the person signs out', async () => {
    const stop = new AbortController();
    const first = save('Doch nicht.', stop.signal);
    stop.abort();
    await expect(first).rejects.toThrow('taken back');
    const second = save('Vertrauliche Worte.');
    api.end();
    await expect(second).rejects.toThrow('taken back');
    expect(sent.map((c) => c.open)).toEqual([false, false]);
  });

  it('keeps its key when its answer was lost, but not for the next person', async () => {
    const lost = save('Sie half anderen.');
    sent[0]!.answer.error(new Error('connection closed'));
    await expect(lost).rejects.toThrow('connection closed');
    const again = save('Sie half anderen.');
    sent[1]!.answer.next({ rowVersion: 2n });
    await expect(again).resolves.toMatchObject({ version: 2n });
    expect(sent[1]!.request.idempotencyKey).toBe(sent[0]!.request.idempotencyKey);
    const waits = save('Sie half allen.');
    api.end();
    await expect(waits).rejects.toThrow('taken back');
    void save('Sie half allen.');
    expect(sent[3]!.request.idempotencyKey).not.toBe(sent[2]!.request.idempotencyKey);
  });
});

describe('the same request on another state', () => {
  const lost = async (command: () => Promise<unknown>) => {
    const call = command();
    sent.at(-1)!.answer.error(new Error('connection closed'));
    await expect(call).rejects.toThrow('connection closed');
    return sent.at(-1)!.request.idempotencyKey;
  };

  // The answer to the first one was lost although the server did it: asked again on what stands there now, it is another action, and the
  // server must not give the old answer again.
  it.each([
    ['the correction of the next version', (n: number) => () => api.correct('julia', 'y27', n)],
    [
      'the same print after the last one is gone',
      (n: number) => () =>
        api.requestPrint({ academicYearId: 'y27', siteId: 's', classId: '', templateId: '' }, `print ${n}`),
    ],
    ['the note about the next change of a name', (n: number) => () => api.seeFacts('julia', 'y27', `${n}`)],
  ])('has a key of its own: %s', async (_name, on) => {
    const first = await lost(on(1));
    expect(await lost(on(1))).toBe(first);
    expect(await lost(on(2))).not.toBe(first);
  });

  it('has a key of its own when a part was taken out, brought back and is taken out again', async () => {
    const part = YearReportPart.YEAR_REPORT_PART_BLOCK;
    const out = await lost(() => api.archive('t', part, 'b'));
    await lost(() => api.restore('t', part, 'b'));
    expect(await lost(() => api.archive('t', part, 'b'))).not.toBe(out);
  });
});
