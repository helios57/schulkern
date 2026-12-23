import { GrpcError, GrpcStatus } from 'nggorpc';
import { describe, expect, it, vi } from 'vitest';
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

  it('waits for a pause in typing, and saves at once when the field is left', async () => {
    vi.useFakeTimers();
    try {
      const s = server();
      const saves = vi.spyOn(s, 'save');
      const f = new DraftField(
        100,
        (t, v) => s.save(t, v),
        () => Promise.resolve(s.saved),
        1000,
      );
      f.type('Ju');
      await vi.advanceTimersByTimeAsync(900);
      f.type('Julia');
      await vi.advanceTimersByTimeAsync(900);
      expect(saves).not.toHaveBeenCalled();
      // A live change of another person does not touch what is being typed.
      f.fill({ text: 'fremd', version: 1n });
      expect(f.text()).toBe('Julia');
      await vi.advanceTimersByTimeAsync(100);
      expect(saves).toHaveBeenCalledExactlyOnceWith('Julia', 0n);
      f.type('Julia rechnet');
      f.leave();
      await tick();
      expect(s.saved.text).toBe('Julia rechnet');
      f.leave();
      await vi.advanceTimersByTimeAsync(5000);
      expect(saves).toHaveBeenCalledTimes(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it('is no conflict when somebody saved another part under the same version', async () => {
    const s = server('mein Teil', 1n);
    const f = s.field();
    f.open(s.saved);
    // Another part of the block was saved: the version moved, this text did not.
    s.saved = { text: 'mein Teil', version: 5n };
    f.type('mein neuer Teil');
    await tick();
    expect(f.other()).toBeUndefined();
    expect(s.saved).toEqual({ text: 'mein neuer Teil', version: 6n });
    // Another person changed this very text: now it is one.
    s.saved = { text: 'ihr Teil', version: 7n, by: 'Petra Lang' };
    f.type('mein letzter Teil');
    await tick();
    expect(f.other()).toEqual({ text: 'ihr Teil', version: 7n, by: 'Petra Lang' });
    expect(f.text()).toBe('mein letzter Teil');
    f.keep();
    await tick();
    expect(s.saved).toEqual({ text: 'mein letzter Teil', version: 8n });
  });
});

describe('a text somebody is in', () => {
  it('is offered what another person saved, and takes it over when she leaves without a change', () => {
    const f = server().field();
    f.open({ text: 'eins', version: 1n });
    f.hold(true);
    f.fill({ text: 'von Petra', version: 2n, by: 'Petra Lang' });
    expect(f.text()).toBe('eins');
    expect(f.other()?.text).toBe('von Petra');
    f.fill({ text: 'von Petra, länger', version: 3n });
    expect(f.other()?.text).toBe('von Petra, länger');
    f.hold(false);
    expect(f.text()).toBe('von Petra, länger');
    expect(f.other()).toBeUndefined();
  });

  it('says whether everything is saved, and tries once more what failed', async () => {
    const s = server();
    const f = new DraftField(10, s.save, () => Promise.resolve(s.saved), Infinity);
    expect(await f.settle()).toBe(true);
    f.type('Julia');
    s.refuse = new Error('offline');
    expect(await f.settle()).toBe(false);
    s.refuse = undefined;
    expect(await f.settle()).toBe(true);
    expect(s.saved).toEqual({ text: 'Julia', version: 1n });
    f.type('viel zu lange Worte');
    expect(await f.settle()).toBe(false);
    f.discard();
    expect(f.text()).toBe('Julia');
    expect(await f.settle()).toBe(true);
    expect(s.saved.version).toBe(1n);
  });

  it('takes over a draft that is made anew under the same version while nothing is typed', async () => {
    const s = server('Entwurf eins');
    const f = s.field();
    f.open(s.saved);
    f.fill({ text: 'Entwurf zwei', version: 0n });
    expect(f.text()).toBe('Entwurf zwei');
    // While she is in the text it waits; a word of hers wins.
    f.hold(true);
    f.fill({ text: 'Entwurf drei', version: 0n });
    expect(f.text()).toBe('Entwurf zwei');
    expect(f.other()).toBeUndefined();
    f.hold(false);
    expect(f.text()).toBe('Entwurf drei');
    f.hold(true);
    f.fill({ text: 'Entwurf vier', version: 0n });
    f.type('von Hand');
    await tick();
    f.hold(false);
    expect(f.text()).toBe('von Hand');
    // Emptied: the draft stands again under the version of the empty text.
    f.type('');
    await tick();
    f.fill({ text: 'Entwurf fünf', version: s.saved.version });
    expect(f.text()).toBe('Entwurf fünf');
    f.fill({ text: 'älter', version: 0n });
    expect(f.text()).toBe('Entwurf fünf');
  });

  it('leaves what is typed when a draft is made anew, and the spaces of a text that is the same', async () => {
    const s = server('Entwurf');
    const f = new DraftField(100, s.save, () => Promise.resolve(s.saved), Infinity);
    f.open(s.saved);
    f.type('Entwurf und mehr');
    f.fill({ text: 'Entwurf neu', version: 0n });
    expect(f.text()).toBe('Entwurf und mehr');
    f.type('zwei  Wörter');
    f.submit();
    await tick();
    f.fill({ text: 'zwei Wörter', version: 1n });
    expect(f.text()).toBe('zwei  Wörter');
  });
});
