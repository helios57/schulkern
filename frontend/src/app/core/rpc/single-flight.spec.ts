import { describe, expect, it } from 'vitest';
import { SingleFlight } from './single-flight';

/** A load whose answer the test releases by hand, in any order. */
function gate(): { promise: Promise<void>; open: () => void } {
  let open!: () => void;
  const promise = new Promise<void>((resolve) => (open = resolve));
  return { promise, open };
}

describe('SingleFlight (issue 181)', () => {
  it('runs one load at a time and one follow-up for any number of calls meanwhile, so an older answer never lands last', async () => {
    // The server state moves 1 → 2 → 3 while the first load is on its way; the screen keeps what the last load read.
    let state = 1;
    let shown = 0;
    const gates: { promise: Promise<void>; open: () => void }[] = [];
    let started = 0;
    const secondStart = gate();
    const flight = new SingleFlight(async () => {
      started++;
      if (started === 2) secondStart.open();
      const read = state;
      const g = gate();
      gates.push(g);
      await g.promise;
      shown = read;
    });

    const first = flight.run();
    state = 2;
    const second = flight.run();
    state = 3;
    const third = flight.run();
    expect(started).toBe(1);

    gates[0]!.open();
    await secondStart.promise;
    expect(started).toBe(2); // one follow-up for both calls
    expect(shown).toBe(1);
    gates[1]!.open();
    await Promise.all([first, second, third]);
    expect(started).toBe(2);
    expect(shown).toBe(3);
  });

  it('starts a fresh load after the previous one has ended', async () => {
    let n = 0;
    const flight = new SingleFlight(async () => {
      n++;
    });
    await flight.run();
    await flight.run();
    expect(n).toBe(2);
  });

  it('a call in the step between the last check and the end of the load starts a new load, never gets lost', async () => {
    let n = 0;
    let late: Promise<void> | null = null;
    const flight = new SingleFlight(async () => {
      n++;
    });
    const first = flight.run();
    // Runs when the load has ended and the loop has cleared itself, before the first promise's reactions.
    void first.then(() => {
      late = flight.run();
    });
    await first;
    await late;
    expect(n).toBe(2);
  });

  it('a rejected load reaches the caller and the next call starts again', async () => {
    let n = 0;
    const flight = new SingleFlight(async () => {
      n++;
      if (n === 1) throw new Error('down');
    });
    await expect(flight.run()).rejects.toThrow('down');
    await flight.run();
    expect(n).toBe(2);
  });

  it('a rejected load still runs the requested follow-up, and its outcome is the answer', async () => {
    let n = 0;
    const g = gate();
    const flight = new SingleFlight(async () => {
      n++;
      if (n === 1) {
        await g.promise;
        throw new Error('down');
      }
    });
    const first = flight.run();
    const second = flight.run();
    g.open();
    await Promise.all([first, second]);
    expect(n).toBe(2);
  });
});
