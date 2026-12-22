import { GrpcError, GrpcStatus } from 'nggorpc';
import { describe, expect, it } from 'vitest';
import { DraftField, SavedText } from './draft-field';

// A text that saves as it is typed (slice 2F.12): its limit, what a load may overwrite, and two people who write at once (UJ-16.E60).

const tick = async () => {
  for (let i = 0; i < 8; i++) await Promise.resolve();
};

/** The server: one text with its version, which refuses a save that is based on another version. */
function server(text = '', version = 0n) {
  const s = {
    saved: { text, version } as SavedText,
    refuse: undefined as Error | undefined,
    save: (t: string, base: bigint): Promise<SavedText> => {
      if (s.refuse) return Promise.reject(s.refuse);
      if (base !== s.saved.version) return Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
      s.saved = { text: t, version: base + 1n };
      return Promise.resolve(s.saved);
    },
    field: (max = 100) => new DraftField(max, s.save, () => Promise.resolve(s.saved)),
  };
  return s;
}

describe('a draft field', () => {
  it('saves what is typed without the spaces around it and keeps the screen as typed', async () => {
    const s = server();
    const f = s.field(10);
    f.type('Lea ');
    await tick();
    expect(s.saved).toEqual({ text: 'Lea', version: 1n });
    expect(f.state()).toBe('saved');
    f.fill(s.saved);
    expect(f.text()).toBe('Lea ');
  });

  it('does not save a text over the limit and keeps it, also when a load answers', async () => {
    const s = server('kurz', 1n);
    const f = s.field(4);
    f.fill(s.saved);
    f.type('viel zu lang');
    await tick();
    expect(f.tooLong()).toBe(true);
    expect(s.saved.text).toBe('kurz');
    f.fill({ text: 'neu', version: 2n });
    expect(f.text()).toBe('viel zu lang');
    f.type('äöüé');
    expect(f.tooLong()).toBe(false);
  });

  it('keeps what was typed and saved when a load that began before answers late', async () => {
    const s = server('eins', 1n);
    const f = s.field();
    f.fill(s.saved);
    const late = s.saved;
    f.type('eins und zwei');
    await tick();
    f.type('eins und zwei und drei');
    await tick();
    expect(s.saved.version).toBe(3n);
    f.fill(late);
    expect(f.text()).toBe('eins und zwei und drei');
    f.type(f.text() + '!');
    await tick();
    expect(s.saved).toEqual({ text: 'eins und zwei und drei!', version: 4n });
  });

  it('takes what another person saved while nothing is typed', () => {
    const f = server().field();
    f.fill({ text: 'eins', version: 1n });
    f.fill({ text: 'von jemand anderem', version: 2n });
    expect(f.text()).toBe('von jemand anderem');
    f.fill({ text: '', version: 3n });
    expect(f.text()).toBe('');
  });

  it('says when it did not save and tries again with the next change', async () => {
    const s = server();
    const f = s.field();
    s.refuse = new Error('offline');
    f.type('a');
    await tick();
    expect(f.state()).toBe('failed');
    s.refuse = undefined;
    f.type('ab');
    await tick();
    expect(f.state()).toBe('saved');
    expect(s.saved.text).toBe('ab');
  });
});

describe('two people who write one text', () => {
  async function conflict() {
    const s = server('eins', 1n);
    const f = s.field();
    f.fill(s.saved);
    s.saved = { text: 'von Petra', version: 2n };
    f.type('von Lukas');
    await tick();
    return { s, f };
  }

  it('overwrites nothing: the typed text stays, the saved one shows, and typing on does not save', async () => {
    const { s, f } = await conflict();
    expect(s.saved.text).toBe('von Petra');
    expect(f.text()).toBe('von Lukas');
    expect(f.other()).toEqual({ text: 'von Petra', version: 2n });
    f.type('von Lukas, länger');
    await tick();
    expect(s.saved.text).toBe('von Petra');
  });

  it('also when the other text was loaded while this one was typed', async () => {
    const s = server('eins', 1n);
    const f = s.field();
    f.fill(s.saved);
    s.refuse = new Error('offline');
    f.type('von Lukas');
    await tick();
    s.saved = { text: 'von Petra', version: 2n };
    f.fill(s.saved);
    s.refuse = undefined;
    f.type('von Lukas!');
    await tick();
    expect(f.other()?.text).toBe('von Petra');
    expect(s.saved.text).toBe('von Petra');
  });

  it('keeps her text over the newest saved one', async () => {
    const { s, f } = await conflict();
    s.saved = { text: 'von Petra, länger', version: 3n };
    f.fill(s.saved);
    expect(f.other()?.text).toBe('von Petra, länger');
    f.keep();
    await tick();
    expect(s.saved).toEqual({ text: 'von Lukas', version: 4n });
    expect(f.other()).toBeUndefined();
  });

  it('takes the saved text and types on from it', async () => {
    const { s, f } = await conflict();
    f.take();
    expect(f.text()).toBe('von Petra');
    f.type('von Petra und Lukas');
    await tick();
    expect(s.saved).toEqual({ text: 'von Petra und Lukas', version: 3n });
  });

  it('goes on from her own save when only its answer was lost, and nobody is blamed', async () => {
    const s = server('eins', 1n);
    const f = s.field();
    f.fill(s.saved);
    // The server takes both saves, the answers are lost on the way.
    s.refuse = new Error('connection closed');
    f.type('eins zwei');
    await tick();
    s.saved = { text: 'eins zwei', version: 2n };
    f.type('eins zwei drei');
    await tick();
    expect(f.state()).toBe('failed');
    s.refuse = undefined;
    f.resume();
    await tick();
    expect(f.other()).toBeUndefined();
    expect(s.saved).toEqual({ text: 'eins zwei drei', version: 3n });
    expect(f.state()).toBe('saved');
  });

  it('sends what could not be saved once when the connection is back, and nothing when all is saved', async () => {
    const s = server();
    const f = s.field();
    s.refuse = new Error('connection closed');
    f.type('ab');
    await tick();
    s.refuse = undefined;
    f.resume();
    await tick();
    expect(s.saved).toEqual({ text: 'ab', version: 1n });
    f.resume();
    await tick();
    expect(s.saved.version).toBe(1n);
  });
});
