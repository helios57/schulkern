/**
 * One load at a time, plus one follow-up (issue 181). A live page loads again on every event; without
 * this, loads overlap, and an answer read before a change can arrive after the newer one and stay on
 * the screen. `run()` starts a load when none is running; while one runs, it asks for exactly one more
 * after it, however many events came meanwhile. The promise resolves once the screen holds an answer
 * read after the call.
 */
export class SingleFlight {
  private current: Promise<void> | null = null;
  private again = false;

  constructor(private readonly load: () => Promise<void>) {}

  run(): Promise<void> {
    if (this.current) {
      this.again = true;
      return this.current;
    }
    this.current = this.loop();
    return this.current;
  }

  /**
   * `current` is cleared in the same step in which `again` is found false, so a `run()` can never
   * land between that check and the end of the promise and be lost. A failed load still lets a
   * requested follow-up run; the outcome of the last load reaches the callers.
   */
  private async loop(): Promise<void> {
    for (;;) {
      this.again = false;
      let failure: { error: unknown } | null = null;
      try {
        await this.load();
      } catch (error) {
        failure = { error };
      }
      if (this.again) continue;
      this.current = null;
      if (failure) throw failure.error;
      return;
    }
  }
}
