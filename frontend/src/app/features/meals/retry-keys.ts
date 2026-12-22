import { GrpcError, GrpcStatus } from 'nggorpc';

/** Answers that leave open whether the command was carried out. */
const OPEN: readonly number[] = [
  GrpcStatus.CANCELLED,
  GrpcStatus.UNKNOWN,
  GrpcStatus.DEADLINE_EXCEEDED,
  GrpcStatus.INTERNAL,
  GrpcStatus.UNAVAILABLE,
];

/** Whether the server has answered and refused the command; otherwise it may have been carried out. */
export function refused(error: unknown): boolean {
  return error instanceof GrpcError && !OPEN.includes(error.code);
}

/**
 * The idempotency keys of the commands of a page. A command whose answer was lost keeps its key: the same command again gets the answer of
 * the first, instead of being refused or carried out twice. After an answer the next command has a new key, also the same one again.
 */
export class RetryKeys {
  private readonly open = new Map<string, string>();

  async send<T>(command: string, content: object, call: (idempotencyKey: string) => Promise<T>): Promise<T> {
    const id = command + JSON.stringify(content, (_, v: unknown) => (typeof v === 'bigint' ? v.toString() : v));
    const key = this.open.get(id) ?? crypto.randomUUID();
    this.open.set(id, key);
    try {
      const answer = await call(key);
      this.open.clear();
      return answer;
    } catch (error) {
      if (refused(error)) this.open.delete(id);
      throw error;
    }
  }
}
