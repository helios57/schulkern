import { describe, expect, it } from 'vitest';
import { DraftField } from './draft-field';

// A text that saves as it is typed (slice 2F.12): its limit, and what a load may overwrite.

const tick = async () => {
  for (let i = 0; i < 6; i++) await Promise.resolve();
};

describe('a draft field', () => {
  it('saves what is typed without the spaces around it and keeps the screen as typed', async () => {
    const saved: string[] = [];
    const f = new DraftField(10, (t) => (saved.push(t), Promise.resolve(t)));
    f.type('Lea ');
    await tick();
    expect(saved).toEqual(['Lea']);
    expect(f.state()).toBe('saved');
    f.fill('Lea');
    expect(f.text()).toBe('Lea ');
  });

  it('does not save a text over the limit and keeps it, also when a load answers', async () => {
    const saved: string[] = [];
    const f = new DraftField(4, (t) => (saved.push(t), Promise.resolve(t)));
    f.fill('kurz');
    f.type('viel zu lang');
    await tick();
    expect(f.tooLong()).toBe(true);
    expect(saved).toEqual([]);
    f.fill('neu');
    expect(f.text()).toBe('viel zu lang');
    f.type('äöüé');
    expect(f.tooLong()).toBe(false);
  });

  it('takes what another person saved, but not while a save runs', async () => {
    let answer: (t: string) => void = () => undefined;
    const f = new DraftField(100, () => new Promise((resolve) => (answer = resolve)));
    f.fill('eins');
    expect(f.text()).toBe('eins');
    f.type('zwei');
    f.fill('von jemand anderem');
    expect(f.text()).toBe('zwei');
    answer('zwei');
    await tick();
    f.fill('drei');
    expect(f.text()).toBe('drei');
  });

  it('says when it did not save and tries again with the next change', async () => {
    let fail = true;
    const f = new DraftField(100, (t) => (fail ? Promise.reject(new Error('offline')) : Promise.resolve(t)));
    f.type('a');
    await tick();
    expect(f.state()).toBe('failed');
    fail = false;
    f.type('ab');
    await tick();
    expect(f.state()).toBe('saved');
  });
});
