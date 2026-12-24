import { KeptChoice, oneAtATime } from './kept-choice';
import type { PlaceChoice } from './place-filter';

const choice = (siteId: string, levelId = ''): PlaceChoice => ({ siteId, levelId });

/** A save or a load that answers when the test says so. */
function slow() {
  const open: { arg?: PlaceChoice; done: () => void; fail: () => void }[] = [];
  const run = (arg?: PlaceChoice) =>
    new Promise<void>((done, fail) => open.push({ arg, done, fail: () => fail(new Error('offline')) }));
  return { open, run };
}

const settled = async () => {
  for (let i = 0; i < 5; i++) await Promise.resolve();
};

// REQ-CUST-GOV-050, UJ-17.S120.
describe('the choice a list keeps', () => {
  it('saves one after the other, and the last choice is the one that stays', async () => {
    const save = slow();
    const kept = new KeptChoice(save.run);
    kept.open(choice('a'));
    void kept.pick(choice('b'));
    void kept.pick(choice('c'));
    void kept.pick(choice('d', 'l'));
    expect(kept.picked()).toEqual(choice('d', 'l'));
    expect(save.open.map((s) => s.arg?.siteId)).toEqual(['b']);
    save.open[0]!.done();
    await settled();
    expect(save.open.map((s) => s.arg?.siteId)).toEqual(['b', 'd']);
    expect(kept.saved()).toBe('b ');
    save.open[1]!.done();
    await settled();
    expect(kept.saved()).toBe('d l');
    expect(save.open).toHaveLength(2);
  });

  it('says when the last choice was not kept, and nothing about an older one', async () => {
    const save = slow();
    const kept = new KeptChoice(save.run);
    void kept.pick(choice('b'));
    void kept.pick(choice('c'));
    save.open[0]!.fail();
    await settled();
    expect(kept.failed()).toBe(false);
    save.open[1]!.fail();
    await settled();
    expect(kept.failed()).toBe(true);
    expect(kept.picked()).toEqual(choice('c'));
    void kept.pick(choice('b'));
    expect(kept.failed()).toBe(false);
  });

  it('opens with what the server has once', async () => {
    const kept = new KeptChoice(() => Promise.resolve());
    kept.open(undefined);
    expect(kept.picked()).toEqual(choice(''));
    kept.open(choice('b'));
    expect(kept.picked()).toEqual(choice(''));
  });

  it('loads once more after a burst, never at the same time', async () => {
    const load = slow();
    const run = oneAtATime(() => load.run());
    void run();
    void run();
    void run();
    expect(load.open).toHaveLength(1);
    load.open[0]!.done();
    await settled();
    expect(load.open).toHaveLength(2);
    load.open[1]!.done();
    await settled();
    expect(load.open).toHaveLength(2);
    void run();
    expect(load.open).toHaveLength(3);
  });

  // UJ-17.E129: the coach list names the coach before a change from the list, so it has to hold the change before.
  it('lets whoever asks while a load runs wait for the load after it', async () => {
    const load = slow();
    const run = oneAtATime(() => load.run());
    void run();
    let answered = false;
    void run().then(() => (answered = true));
    load.open[0]!.done();
    await settled();
    expect(answered).toBe(false);
    load.open[1]!.done();
    await settled();
    expect(answered).toBe(true);
  });
});
