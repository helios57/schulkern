import { DestroyRef, computed, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { ConferenceNote } from '../../../gen/schulkern/comm/v1/conference_notes';
import type { I18nKey } from '../../core/i18n/i18n';
import { Leave, TypedForm } from '../../core/leave';

/** The longest text of a note, as on the server. */
export const LONGEST = 5000;

/** What somebody else did with the stored text since the form was opened. */
export interface Meanwhile {
  /** Her text; empty when the note was shared or removed, so that nothing is left to change. */
  text: string;
  by: string;
}

/**
 * A text that is being typed over a stored one. Two people never lose each other's words: a stored version that is newer than the one the form was opened with
 * is shown beside what is typed, and nothing is saved until she has taken both. A save that fails leaves everything as it is. Called where inject() works.
 */
export class TypedNote {
  readonly text = signal('');
  readonly busy = signal(false);
  readonly problem = signal<I18nKey | ''>('');
  private readonly before = signal('');
  private readonly base = signal(0n);
  private readonly open = signal(false);
  private readonly sent = signal<Promise<boolean> | undefined>(undefined);
  private readonly typed = computed(() => this.open() && (this.text() !== this.before() || this.also()));

  /** What Leave asks about. */
  readonly form: TypedForm = {
    dirty: () => !!this.sent() || this.typed(),
    discard: () => this.close(),
    settles: () => this.sent(),
  };

  /** `stored` is the note as it is now, `also` whether something else of the form is changed, `reload` brings the stored one. */
  constructor(
    private readonly stored: () => ConferenceNote | undefined,
    private readonly reload: () => Promise<void>,
    private readonly also: () => boolean = () => false,
  ) {
    inject(DestroyRef).onDestroy(inject(Leave).watch(this.form));
  }

  readonly meanwhile = computed<Meanwhile | undefined>(() => {
    if (!this.open() || this.busy()) return undefined;
    const now = this.stored();
    if (now) return now.rowVersion > this.base() ? { text: now.text, by: now.byName } : undefined;
    return this.base() > 0n ? { text: '', by: '' } : undefined;
  });

  /** Begins on the stored text, or empty. */
  start(): void {
    const now = this.stored();
    this.before.set(now?.text ?? '');
    this.text.set(this.before());
    this.base.set(now?.rowVersion ?? 0n);
    this.problem.set('');
    this.open.set(true);
  }

  close(): void {
    this.open.set(false);
    this.sent.set(undefined);
  }

  /** Puts the other text above hers; she goes on from the stored version. */
  takeBoth(): void {
    const other = this.meanwhile()?.text ?? '';
    this.text.update((mine) => [other, mine].filter((t) => t.trim()).join('\n\n'));
    this.before.set(other);
    this.base.set(this.stored()?.rowVersion ?? 0n);
  }

  /** Sends the text over the version it was opened with; true once it is stored. Nothing is typed meanwhile, the form is `inert` while busy. */
  async save(send: (text: string, version: bigint) => Promise<bigint>): Promise<boolean> {
    if (this.busy() || this.meanwhile()) return false;
    if (this.text().length > LONGEST) {
      this.problem.set('rounds.notes.long');
      return false;
    }
    this.busy.set(true);
    this.problem.set('');
    const sent = this.answer(send);
    this.sent.set(sent);
    const saved = await sent;
    if (this.sent() === sent) this.sent.set(undefined);
    this.busy.set(false);
    return saved;
  }

  private async answer(send: (text: string, version: bigint) => Promise<bigint>): Promise<boolean> {
    try {
      await send(this.text(), this.base());
      await this.reload();
      return true;
    } catch (error) {
      const why = error instanceof GrpcError ? error : undefined;
      console.warn('the note was not saved', why?.message ?? error);
      const stale = why?.code === GrpcStatus.ABORTED;
      if (stale) await this.reload();
      // The other text is on the screen now and says why; when it did not come, she is told to try again.
      const future = why?.code === GrpcStatus.INVALID_ARGUMENT && ['day', 'starts_at'].includes(why.message);
      this.problem.set(stale && this.newer() ? '' : future ? 'rounds.talk.future' : 'rounds.notes.failed');
      return false;
    }
  }

  private newer(): boolean {
    const now = this.stored();
    return now ? now.rowVersion > this.base() : this.base() > 0n;
  }
}
