import { Injectable, Type, inject, signal } from '@angular/core';
import { keepStart } from './start-files';
import { Unsaved } from './unsaved';

/** left: she signed out, or the page of another person opens. ended: the server ended the session; the same person may sign in again here. */
export type EndReason = 'left' | 'ended';

/** Something that keeps what belongs to the person, and may lose it (core/offline-vault). */
export interface Kept {
  /** How many entries wait that nobody else has. */
  waiting(): number;
  /** Ends it. What lies in the memory is gone when the call returns; the promise is for a store below. */
  end(reason: EndReason): Promise<void>;
}

/** The question before entries are lost: how many, and whose they are when somebody else is asked. */
export interface LossQuestion {
  entries: number;
  whose: string;
  answer: (lose: boolean) => void;
}

/**
 * The end of a session in this tab: she signed out, or the server ended it. What waits for her ends with it: the question for her second
 * factor with the command behind it, which would go out in the name of whoever signs in next, and what holds her back on a page. Everything
 * else a page keeps of a person goes when another one signs in: her page is loaded anew (PageOwner). Entries that nobody else has are the
 * exception: they are lost only after somebody was asked.
 */
@Injectable({ providedIn: 'root' })
export class SessionEnd {
  private readonly unsaved = inject(Unsaved);
  private readonly kept = new Set<Kept>();
  private readonly ends: (() => void)[] = [];
  private readonly over = signal(false);
  /** The question that stands open (LossSheet, over every page). */
  readonly question = signal<LossQuestion | undefined>(undefined);
  /** What asks it. It comes with whoever keeps entries, so it is there without a network too. */
  readonly sheet = signal<Type<unknown> | null>(null);

  /** No session of this page is open: she signed out, or the server ended it. What she saw goes from the screen with it (Shell). */
  get ended(): boolean {
    return this.over();
  }

  /** Something else that waits for her and must end with her session (StepUp, which is loaded with the signed-in area). */
  onEnd(end: () => void): void {
    this.ends.push(end);
  }

  began(): void {
    this.over.set(false);
  }

  /** Ends with the session from now on. `sheet` asks before its entries are lost (LossSheet). */
  keep(kept: Kept, sheet: Type<unknown>): void {
    this.kept.add(kept);
    this.sheet.set(sheet);
  }

  /** How many entries would be lost if she signed out now. */
  waiting(): number {
    return [...this.kept].reduce((sum, k) => sum + k.waiting(), 0);
  }

  /** Whether what waits may be lost: asks when something does. whose names the person when another one is asked. */
  async mayLose(whose = ''): Promise<boolean> {
    const entries = this.waiting();
    if (entries === 0) return true;
    this.question()?.answer(false);
    let mine: LossQuestion | undefined;
    const lose = await new Promise<boolean>((answer) => {
      mine = { entries, whose, answer };
      this.question.set(mine);
    });
    // Another question may stand there by now.
    this.question.update((q) => (q === mine ? undefined : q));
    return lose;
  }

  /** What waits and what is typed goes, after she was asked (mayLose); her session goes on. */
  async lose(): Promise<void> {
    this.unsaved.release();
    await Promise.all([...this.kept].map((k) => k.end('left')));
  }

  async end(reason: EndReason = 'left'): Promise<void> {
    this.over.set(true);
    // Her start page is not loaded ahead for whoever comes next.
    keepStart(null);
    this.ends.forEach((end) => end());
    this.unsaved.release();
    await Promise.all([...this.kept].map((k) => k.end(reason)));
  }
}
