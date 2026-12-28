import { of, throwError } from 'rxjs';
import { Attempt, Commands } from './attempt';

describe('the key of an attempt to send the self-module form', () => {
  it('stays the same for a second tap and a retry, and is new once the change went through', () => {
    let n = 0;
    const attempt = new Attempt(() => `key-${++n}`);
    expect(attempt.keyFor('t', 'a')).toBe('key-1');
    expect(attempt.keyFor('t', 'a')).toBe('key-1');
    attempt.done();
    expect(attempt.keyFor('t', 'a')).toBe('key-2');
  });

  it('is new when the form was edited after a lost answer, and the same again for the resend of that edit', () => {
    let n = 0;
    const attempt = new Attempt(() => `key-${++n}`);
    expect(attempt.keyFor('t', 'a')).toBe('key-1');
    expect(attempt.keyFor('t', 'b')).toBe('key-2');
    expect(attempt.keyFor('t', 'b')).toBe('key-2');
  });

  it('is new for the first choice made again while its first answer is still open: on, off, on are three actions', () => {
    let n = 0;
    const attempt = new Attempt(() => `key-${++n}`);
    expect(['on', 'off', 'on'].map((c) => attempt.keyFor('t', c))).toEqual(['key-1', 'key-2', 'key-3']);
  });

  it('is new for another target with the same content, so a replay never reaches another self module', () => {
    let n = 0;
    const attempt = new Attempt(() => `key-${++n}`);
    expect(attempt.keyFor('child-1|new', 'a')).toBe('key-1');
    expect(attempt.keyFor('child-2|new', 'a')).toBe('key-2');
    expect(attempt.keyFor('child-2|sm-9', 'a')).toBe('key-3');
    expect(attempt.keyFor('child-2|sm-9', 'a')).toBe('key-3');
  });
});

describe('Commands', () => {
  it('sends the same key again after a lost answer, a new one after a change or an answer', async () => {
    const commands = new Commands();
    const keys: string[] = [];
    const send = (name: string, request: object, lost = false) =>
      commands
        .send(name, request, (r) => {
          keys.push(r.idempotencyKey);
          return lost ? throwError(() => new Error('the connection is gone')) : of('done');
        })
        .catch(() => 'lost');
    expect(await send('publish', { title: 'Brief', version: 1n }, true)).toBe('lost');
    expect(await send('remind', { id: 'a' }, true)).toBe('lost');
    expect(await send('publish', { title: 'Brief', version: 1n }, true)).toBe('lost');
    expect(await send('publish', { title: 'Brief', version: 2n }, true)).toBe('lost');
    expect(await send('publish', { title: 'Brief', version: 2n })).toBe('done');
    expect(await send('publish', { title: 'Brief', version: 2n })).toBe('done');
    const [first, other, again, changed, answered, next] = keys;
    expect(again).toBe(first);
    expect(other).not.toBe(first);
    expect(changed).not.toBe(first);
    expect(answered).toBe(changed);
    expect(next).not.toBe(answered);
  });

  it('ends an attempt with the answer to another command and with a new state of the record', async () => {
    const commands = new Commands();
    const keys: string[] = [];
    const send = (name: string, lost: boolean, state = '') =>
      commands
        .send(
          name,
          { id: 'a' },
          (r) => {
            keys.push(r.idempotencyKey);
            return lost ? throwError(() => new Error('the connection is gone')) : of('done');
          },
          state,
        )
        .catch(() => 'lost');
    await send('withdraw', true);
    await send('ask', false);
    await send('withdraw', false);
    expect(new Set(keys).size).toBe(3);
    await send('remind', true, 'never');
    await send('remind', true, 'never');
    await send('remind', true, '08:00');
    const [first, again, later] = keys.slice(3);
    expect(again).toBe(first);
    expect(later).not.toBe(first);
  });
});
