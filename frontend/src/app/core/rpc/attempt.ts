import { Observable, firstValueFrom } from 'rxjs';

/**
 * The idempotency key of one attempt to send a form (PROTO-CONTRACTS §4): a second tap or a retry after a lost
 * answer sends the same key, so the server makes the change once; only a change that went through starts a new
 * attempt.
 */
export class Attempt {
  private key = '';
  private content = '';
  private readonly fresh: () => string;

  constructor(fresh: () => string = () => crypto.randomUUID()) {
    this.fresh = fresh;
  }

  /**
   * The key of the attempt in progress for what is being sent to a target (the child and the self module, or
   * the self module alone): the same target and content (a double tap, a retry after a lost answer) keep the
   * key, edited content or another target starts a new attempt, so a replay never reaches another target.
   */
  keyFor(target: string, content: string): string {
    const both = JSON.stringify([target, content]);
    if (!this.key || both !== this.content) {
      this.key = this.fresh();
      this.content = both;
    }
    return this.key;
  }

  /** The change went through: the next send is a new attempt. */
  done(): void {
    this.key = '';
    this.content = '';
  }
}

/** What a request says, bigints included, as text to compare. */
export const contentOf = (request: object) =>
  JSON.stringify(request, (_, v: unknown) => (typeof v === 'bigint' ? `${v}n` : v));

/**
 * Sends the commands of an API class, each with the key of its attempt: whoever clicks again after a lost answer sends the same key while
 * nothing changed, so the server runs the command once and gives the first answer again. The attempt ends with the action it was made
 * for: other content, another state of the record (`state`, for a command that says nothing about it), or the answer to any command.
 * An answer ends the attempts of the whole object, so a class whose commands may wait side by side for several records keeps one
 * `Commands` per record; one page or card with one thing to do at a time needs one.
 */
export class Commands {
  private attempts = new Map<string, Attempt>();

  async send<T, R extends object>(
    name: string,
    request: R,
    call: (request: R & { idempotencyKey: string }) => Observable<T>,
    state = '',
  ): Promise<T> {
    const attempt = this.attempts.get(name) ?? new Attempt();
    this.attempts.set(name, attempt);
    const idempotencyKey = attempt.keyFor(name, contentOf({ request, state }));
    const answer = await firstValueFrom(call({ ...request, idempotencyKey }));
    // What was asked before this answer is over too: withdraw, ask again, withdraw are three actions.
    this.attempts = new Map();
    return answer;
  }
}
