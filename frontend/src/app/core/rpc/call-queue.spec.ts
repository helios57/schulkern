import { GrpcError, GrpcStatus, RpcCallInfo, RpcCallKind } from 'nggorpc';
import { NEVER, Subject, Subscription, defer } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { LostReads, MAX_STREAMS, callQueue } from './call-queue';

// Issue 383: the server refuses the ninth stream of a connection, so the calls of a page wait for their turn.
describe('the queue of the calls', () => {
  /** A server that holds every answer back until the test gives it. */
  function server() {
    const lostReads = new LostReads();
    const queue = callQueue(MAX_STREAMS - 1, lostReads);
    const open = new Map<string, Subject<Uint8Array>>();
    const sent: string[] = [];
    const done: string[] = [];
    const failed: string[] = [];
    let most = 0;
    const call = (method: string, kind: RpcCallKind = 'unary'): Subscription => {
      const info = { service: 's', method, path: `/s/${method}`, kind, attempt: 0, metadata: {}, requests: NEVER };
      // Cold, as a call of the client: every subscription is a stream of its own.
      const stream = defer(() => {
        const answer = new Subject<Uint8Array>();
        open.set(method, answer);
        sent.push(method);
        most = Math.max(most, open.size);
        return answer;
      });
      return queue(info as RpcCallInfo, () => stream).subscribe({
        error: () => failed.push(method),
        complete: () => done.push(method),
      });
    };
    const answer = (method: string) => {
      const subject = open.get(method)!;
      open.delete(method);
      subject.next(new Uint8Array());
      subject.complete();
    };
    const fail = (method: string, code: GrpcStatus, message = 'failed') => {
      const subject = open.get(method)!;
      open.delete(method);
      subject.error(new GrpcError(code, message));
    };
    return { call, answer, fail, open, sent, done, failed, lostReads, most: () => most };
  }
  /** As the server refuses the ninth stream of a connection that several tabs share. */
  const refuse = (s: ReturnType<typeof server>, method: string) =>
    s.fail(method, GrpcStatus.RESOURCE_EXHAUSTED, 'Resource exhausted');
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('notes a read that the connection took with it, sent or still waiting, and nothing else', () => {
    const s = server();
    s.call('SaveThing');
    s.fail('SaveThing', GrpcStatus.UNAVAILABLE);
    s.call('GetThing');
    s.fail('GetThing', GrpcStatus.INTERNAL);
    expect(s.lostReads.any).toBe(false);
    s.call('GetThing');
    s.fail('GetThing', GrpcStatus.UNAVAILABLE);
    expect(s.lostReads.any).toBe(true);
    s.lostReads.clear();
    expect(s.lostReads.any).toBe(false);
    // All places are taken by commands, one of which ends with the connection: the read that waits never leaves.
    for (let i = 0; i < MAX_STREAMS - 1; i++) s.call(`Save${i}`);
    s.call('GetThing');
    s.fail('Save0', GrpcStatus.UNAVAILABLE);
    expect(s.lostReads.any).toBe(true);
  });

  const reads = Array.from({ length: 12 }, (_, i) => `List${i}`);

  it('never has more than eight streams open with the live one, and answers all twelve in their order', () => {
    const s = server();
    s.call('Subscribe', 'server_streaming');
    reads.forEach((r) => s.call(r));
    expect(s.sent).toEqual(['Subscribe', ...reads.slice(0, 7)]);
    for (const r of reads) s.answer(r);
    expect(s.done).toEqual(reads);
    expect(s.sent).toEqual(['Subscribe', ...reads]);
    expect(s.most()).toBe(MAX_STREAMS);
  });

  it('sends a save before the reads that wait', () => {
    const s = server();
    reads.forEach((r) => s.call(r));
    s.call('SaveTheme');
    s.answer('List0');
    expect(s.sent.at(-1)).toBe('SaveTheme');
    s.answer('List1');
    expect(s.sent.at(-1)).toBe('List7');
  });

  it('never sends a call whose caller left, and gives the place of a cancelled one to the next', () => {
    const s = server();
    const calls = reads.map((r) => s.call(r));
    calls[7]!.unsubscribe();
    calls[0]!.unsubscribe();
    expect(s.sent).toEqual([...reads.slice(0, 7), 'List8']);
  });

  it('fails what waits when the connection or the session ends, and serves the next calls again', () => {
    for (const code of [GrpcStatus.UNAVAILABLE, GrpcStatus.UNAUTHENTICATED]) {
      const s = server();
      reads.forEach((r) => s.call(r));
      reads.slice(0, 7).forEach((r) => s.fail(r, code));
      expect([...s.failed].sort()).toEqual([...reads].sort());
      expect(s.sent).toHaveLength(7);
      s.call('WhoAmI');
      expect(s.sent.at(-1)).toBe('WhoAmI');
    }
  });

  it('goes on after a call the server refused for a reason of its own', () => {
    const s = server();
    reads.forEach((r) => s.call(r));
    s.fail('List0', GrpcStatus.PERMISSION_DENIED);
    expect(s.failed).toEqual(['List0']);
    expect(s.sent.at(-1)).toBe('List7');
  });

  it('sends a read or a save again when other tabs fill the connection, and keeps its place meanwhile', () => {
    for (const method of ['List0', 'SaveTheme']) {
      const s = server();
      s.call(method);
      reads.slice(1).forEach((r) => s.call(r));
      refuse(s, method);
      expect(s.sent).toHaveLength(7);
      vi.advanceTimersByTime(100);
      expect(s.sent.at(-1)).toBe(method);
      s.answer(method);
      expect(s.done).toEqual([method]);
      expect(s.failed).toEqual([]);
    }
  });

  it('gives up after some tries, and at once for a command without a key or a refusal of the method itself', () => {
    const s = server();
    s.call('List0');
    for (let i = 0; i < 6; i++) {
      refuse(s, 'List0');
      vi.advanceTimersByTime(1200);
    }
    expect(s.sent).toHaveLength(7);
    refuse(s, 'List0');
    expect(s.failed).toEqual(['List0']);
    s.call('ApplyRoster');
    refuse(s, 'ApplyRoster');
    s.call('SaveOffering');
    s.fail('SaveOffering', GrpcStatus.RESOURCE_EXHAUSTED, 'no more can be stored right now');
    vi.runAllTimers();
    expect(s.failed).toEqual(['List0', 'ApplyRoster', 'SaveOffering']);
  });

  it('does not send a refused call again when its caller left', () => {
    const s = server();
    const call = s.call('List0');
    refuse(s, 'List0');
    call.unsubscribe();
    vi.runAllTimers();
    expect(s.sent).toEqual(['List0']);
  });
});
