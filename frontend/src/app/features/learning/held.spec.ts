import { describe, expect, it } from 'vitest';
import { Held } from './held';

// What a page holds from the server (slice 6B.2; UJ-02.E80): no older answer over a newer one, and nobody in conflict with herself.

const tick = async () => {
  for (let i = 0; i < 12; i++) await Promise.resolve();
};

/** Reads that answer when the test says so. */
function reads() {
  const open: { resolve: (v: string) => void; reject: (e: Error) => void }[] = [];
  const held = new Held<string>(() => new Promise((resolve, reject) => open.push({ resolve, reject })));
  return { held, open };
}

describe('what a page holds', () => {
  it('reads one after the other, so an older answer never replaces a newer one', async () => {
    const { held, open } = reads();
    void held.reload();
    const second = held.reload();
    void held.reload();
    expect(open).toHaveLength(1);
    open[0]!.resolve('old');
    await tick();
    expect(held.value()).toBe('old');
    // The two that were asked for meanwhile are one read, which began after them.
    expect(open).toHaveLength(2);
    open[1]!.resolve('new');
    expect(await second).toBe('new');
    expect(held.value()).toBe('new');
  });

  it('reads again after a read that failed', async () => {
    const { held, open } = reads();
    const first = held.reload();
    const second = held.reload();
    open[0]!.reject(new Error('offline'));
    await expect(first).rejects.toThrow('offline');
    await tick();
    open[1]!.resolve('there');
    expect(await second).toBe('there');
  });

  it('drops the answers for the record it no longer shows', async () => {
    const { held, open } = reads();
    void held.reload();
    held.reset();
    void held.reload();
    open[1]!.resolve('the new child');
    await tick();
    open[0]!.resolve('the former child');
    await tick();
    expect(held.value()).toBe('the new child');
    const refused = held.act(() => Promise.resolve());
    held.reset();
    await expect(refused).rejects.toThrow();
  });

  it('runs the changes one after the other, each on what the last one left', async () => {
    let version = 1;
    const held = new Held<number>(() => Promise.resolve(version));
    await held.reload();
    const seen: number[] = [];
    const change = (now: number): Promise<void> => {
      seen.push(now);
      if (now !== version) return Promise.reject(new Error('stale'));
      version++;
      return Promise.resolve();
    };
    await Promise.all([held.act(change), held.act(change), held.act(change)]);
    expect(seen).toEqual([1, 2, 3]);
    // One that is refused does not stop the next.
    const refused = held.act(() => Promise.reject(new Error('no')));
    const next = held.act(change);
    await expect(refused).rejects.toThrow('no');
    await next;
    expect(version).toBe(5);
  });

  it('says at once that a command was refused, also when the read after it waits for the connection', async () => {
    let connected = true;
    let answer = 'first';
    let arrive = (): void => undefined;
    const held = new Held<string>(() =>
      connected ? Promise.resolve(answer) : new Promise<string>((resolve) => (arrive = () => resolve(answer))),
    );
    await held.reload();
    connected = false;
    await expect(held.act(() => Promise.reject(new Error('no connection')))).rejects.toThrow('no connection');
    // The next command waits until the page holds the state of today.
    const seen: string[] = [];
    const next = held.act(async (now) => seen.push(now));
    for (let i = 0; i < 20; i++) await Promise.resolve();
    expect(seen).toEqual([]);
    connected = true;
    answer = 'second';
    arrive();
    await next;
    expect(seen).toEqual(['second']);
  });
});
