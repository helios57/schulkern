import { signal } from '@angular/core';

/**
 * What a page holds from the server (the report of one child, one template), read and changed by several parts of the page. One read runs at a
 * time, and a read that is asked for meanwhile runs after it, so an older answer never replaces a newer one. The changes of the page
 * run one after the other, each on what the last one left: nobody conflicts with her own save. A page that shows another record starts anew
 * (`reset`), and answers for the old one are dropped.
 */
export class Held<T> {
  readonly value = signal<T | undefined>(undefined);
  private generation = 0;
  private reading: Promise<T> | undefined;
  private next: Promise<T> | undefined;
  private tail: Promise<unknown> = Promise.resolve();
  /** A command was done and the page has not read what it left. */
  private outdated = false;

  constructor(private readonly read: () => Promise<T>) {}

  reset(): void {
    this.generation++;
    this.reading = undefined;
    this.next = undefined;
    this.outdated = false;
    this.value.set(undefined);
  }

  /** Reads what the server holds now: the answer began after this call. */
  reload(): Promise<T> {
    if (!this.reading) return this.start();
    if (this.next) return this.next;
    const generation = this.generation;
    const go = (): Promise<T> => {
      if (generation === this.generation) this.next = undefined;
      return generation === this.generation ? this.start() : this.read();
    };
    this.next = this.reading.then(go, go);
    return this.next;
  }

  private start(): Promise<T> {
    const generation = this.generation;
    const reading: Promise<T> = this.read()
      .then((value) => {
        if (generation === this.generation) this.value.set(value);
        return value;
      })
      .finally(() => {
        if (this.reading === reading) this.reading = undefined;
      });
    this.reading = reading;
    return reading;
  }

  /** Runs a command after those before it. */
  turn<A>(job: () => Promise<A>): Promise<A> {
    const done = this.tail.then(job, job);
    this.tail = done.catch(() => undefined);
    return done;
  }

  /** Waits until the commands given so far are done and the page holds what they left. */
  idle(): Promise<void> {
    return this.turn(() => Promise.resolve());
  }

  /**
   * Runs a command on what the page holds when its turn comes, and shows the outcome before the next one. A refused one says so at once: the
   * read after it may have to wait for the connection, and the next command waits for that read. When the read after the last command failed,
   * the page holds an old state: it reads again first.
   */
  act<A>(job: (now: T) => Promise<A>): Promise<A> {
    const generation = this.generation;
    const here = (): T => {
      const now = this.value();
      if (now === undefined || generation !== this.generation) throw new Error('the page shows something else');
      return now;
    };
    return this.turn(async () => {
      here();
      if (this.outdated) await this.follow();
      try {
        const answer = await job(here());
        await this.follow().catch(() => undefined);
        return answer;
      } catch (error) {
        this.follow().catch(() => undefined);
        throw error;
      }
    });
  }

  /**
   * Saves a text that knows its own version. The answer comes at once; the next command waits until the page holds the new state too. Taken
   * back with `stop` it is not begun; one that was on its way may have arrived, so the page reads before the next command.
   */
  save<A>(job: () => Promise<A>, stop?: AbortSignal): Promise<A> {
    return new Promise<A>((resolve, reject) => {
      void this.turn(async () => {
        try {
          stop?.throwIfAborted();
          resolve(await job());
        } catch (error) {
          if (stop?.aborted) this.outdated = true;
          reject(error as Error);
          return;
        }
        await this.follow().catch(() => undefined);
      });
    });
  }

  private async follow(): Promise<void> {
    this.outdated = true;
    await this.reload();
    this.outdated = false;
  }
}
