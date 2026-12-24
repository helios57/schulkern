import { GrpcError, GrpcStatus } from 'nggorpc';
import { EditState } from './edit-state';

describe('the open form of a setting', () => {
  it('repeats a lost save with the same key and a changed one with another', async () => {
    const form = new EditState<{ name: string }>();
    const keys: string[] = [];
    form.open({ name: 'a' });
    const lost = async (_: object, key: string) => {
      keys.push(key);
      throw new Error('no answer');
    };
    expect(await form.run(lost)).toBe(false);
    expect(form.refusal()).toBe('?');
    expect(await form.run(lost)).toBe(false);
    form.set({ name: 'b' });
    expect(form.refusal()).toBe('');
    expect(await form.run(async (d, key) => void keys.push(key + d.name))).toBe(true);
    expect(keys[0]).toBe(keys[1]);
    expect(keys[2]).not.toBe(`${keys[0]}b`);
    expect(form.draft()).toEqual({ name: 'b' });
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
});
