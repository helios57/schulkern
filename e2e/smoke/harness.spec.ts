import { once } from 'node:events';
import { expect, test } from '../fixtures';
import { describeExit, judgeLog, launchServer } from '../fixtures/harness';

// What the harness does when a server misbehaves. The tests drive the harness directly, with a
// stand-in for the test's record, so that a failure they provoke is asserted instead of failing them.
test.describe('@smoke harness failures', () => {
  test('a server that ended during the test is reported with its exit and its log', async ({ features }) => {
    const attached: string[] = [];
    const started = await launchServer(features, {
      status: 'passed',
      expectedStatus: 'passed',
      attach: async (name) => void attached.push(name),
    });
    // The server ends without the harness asking (politely here, so that it drops its clone).
    const exited = once(started.process, 'exit');
    started.process.kill('SIGTERM');
    await exited;

    await expect(started.close()).rejects.toThrow('schulkern-e2e exited with code 0 during the test');
    expect(attached).toEqual(['server-log']);
  });

  test('an exit is named by its code or its signal', () => {
    expect(describeExit(0, null)).toBe('code 0');
    expect(describeExit(2, null)).toBe('code 2');
    expect(describeExit(null, 'SIGKILL')).toBe('signal SIGKILL');
  });

  test('a data race and a panic in the server log fail the test, plain log lines do not', () => {
    expect(
      judgeLog(['{"level":"INFO","msg":"listening"}', '{"level":"ERROR","msg":"dropping the clone failed"}']),
    ).toEqual([]);
    expect(judgeLog(['==================', 'WARNING: DATA RACE', 'Write at 0x00c0000 by goroutine 7:'])).toEqual([
      'the race detector reported a data race in the server',
    ]);
    expect(judgeLog(['panic: runtime error: index out of range [3] with length 3', 'goroutine 1 [running]:'])).toEqual([
      'the server panicked',
    ]);
    expect(judgeLog(['fatal error: all goroutines are asleep - deadlock!'])).toEqual(['the server panicked']);
    expect(judgeLog(['2027/01/11 08:00:00 http: panic serving 127.0.0.1:4711: boom'])).toEqual(['the server panicked']);
    // A text that only mentions the word is no panic.
    expect(judgeLog(['{"level":"INFO","msg":"no panic: all is well"}'])).toEqual([]);
  });
});
