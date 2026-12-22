import { GrpcError, GrpcStatus } from 'nggorpc';
import { RetryKeys } from './retry-keys';

describe('RetryKeys', () => {
  it('keeps the key of a command whose answer was lost, and only that one', async () => {
    const keys = new RetryKeys();
    const sent: string[] = [];
    const send = (content: object, answer?: GrpcError) =>
      keys
        .send('waiveMeal', content, (key) => {
          sent.push(key);
          return answer ? Promise.reject(answer) : Promise.resolve('ok');
        })
        .catch(() => 'failed');
    const lost = new GrpcError(GrpcStatus.UNAVAILABLE, 'connection closed');
    await send({ day: 12, version: 3n }, lost);
    await send({ day: 13, version: 3n }, lost);
    await send({ day: 12, version: 3n }, lost);
    expect(await send({ day: 12, version: 3n })).toBe('ok');
    expect(sent[0]).toBe(sent[2]);
    expect(sent[0]).toBe(sent[3]);
    expect(sent[1]).not.toBe(sent[0]);
    // Answered: the same again is a new command.
    await send({ day: 12, version: 3n }, new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'already_waived'));
    await send({ day: 12, version: 3n });
    expect(new Set(sent.slice(3)).size).toBe(3);
  });
});
