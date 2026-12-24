import { GrpcError, GrpcStatus } from 'nggorpc';
import { newestOf } from '../rpc/live-api';
import { EditState } from './edit-state';

describe('the open form of a setting', () => {
  it('repeats a lost save with the same key and a changed one with another', async () => {
    const form = new EditState<{ name: string }>();
    const keys: string[] = [];
    form.open({ name: 'a' });
    const lost = async (d: object, keyOf: (request: object) => string) => {
      keys.push(keyOf({ save: d }));
      throw new Error('no answer');
    };
    expect(await form.run(lost)).toBe(false);
    expect(form.refusal()).toBe('?');
    expect(await form.run(lost)).toBe(false);
    form.set({ name: 'b' });
    expect(form.refusal()).toBe('');
    expect(await form.run(lost)).toBe(false);
    // *Entfernen* after a save whose answer was lost is another command, also with the draft unchanged.
    expect(await form.run(async (d, keyOf) => void keys.push(keyOf({ remove: d })))).toBe(true);
    expect(keys[0]).toBe(keys[1]);
    expect(new Set(keys).size).toBe(3);
    expect(form.draft()).toEqual({ name: 'b' });
    // What went through is over: the same again is a new command.
    expect(await form.run(async (d, keyOf) => void keys.push(keyOf({ remove: d })))).toBe(true);
    expect(new Set(keys).size).toBe(4);
  });

  it('knows whether something typed would be lost', async () => {
    const form = new EditState<{ name: string }>();
    expect(form.dirty()).toBe(false);
    form.open({ name: 'a' });
    expect(form.dirty()).toBe(false);
    form.set({ name: 'b' });
    expect(form.dirty()).toBe(true);
    form.set({ name: 'a' });
    expect(form.dirty()).toBe(false);
    form.set({ name: 'b' });
    await form.run(() => Promise.reject(new Error('no answer')));
    expect(form.dirty()).toBe(true);
    form.discard();
    expect([form.dirty(), form.draft()]).toEqual([false, null]);
  });

  it('keeps what was typed when somebody else saved', async () => {
    const form = new EditState<{ name: string }>();
    form.open({ name: 'mine' });
    await form.run(() => Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale')));
    expect([form.stale.is(), form.refusal(), form.draft()?.name]).toEqual([true, '', 'mine']);
    await form.run(() => Promise.reject(new GrpcError(GrpcStatus.INVALID_ARGUMENT, 'name_taken')));
    expect([form.stale.is(), form.refusal()]).toEqual([false, 'name_taken']);
    form.close();
    expect(form.draft()).toBeNull();
    expect(await form.run(() => Promise.resolve())).toBe(false);
  });

  it('opens what was clicked while a save ran once it has gone through, and never over a refusal', async () => {
    const form = new EditState<{ name: string }>();
    const slow = async (answer: 'saved' | 'refused') => {
      form.open({ name: 'first' });
      let end: (ok: boolean) => void = () => undefined;
      const run = form.run(
        () =>
          new Promise<void>(
            (resolve, reject) => (end = (ok) => (ok ? resolve() : reject(new GrpcError(GrpcStatus.INTERNAL, 'x')))),
          ),
      );
      form.open({ name: 'second' });
      expect(form.draft()?.name).toBe('first');
      end(answer === 'saved');
      // The caller closes the form it saved only when that one is still open.
      expect(await run).toBe(false);
      return [form.draft()?.name, form.refusal()];
    };
    expect(await slow('saved')).toEqual(['second', '']);
    expect(await slow('refused')).toEqual(['first', 'x']);
    expect(await form.run(() => Promise.resolve())).toBe(true);
  });
});

describe('the loads of a page', () => {
  it('know which of them is the newest', () => {
    const loads = newestOf();
    const [first, second] = [loads(), loads()];
    expect([first(), second()]).toEqual([false, true]);
  });
});
