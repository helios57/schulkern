import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { GetQuietHoursResponse, QuietHours } from '../../../gen/schulkern/comm/v1/messages';
import { I18n } from '../../core/i18n/i18n';
import { checked, value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { commDictionary } from './comm.i18n';
import { isStale } from './labels';
import { parseQuiet, quietText } from './message-labels';
import { MessagesApi } from './messages.api';

/** What the form holds while *Eigene Zeit* is open, with the version it was opened with. */
interface Draft {
  version: bigint;
  from: string;
  until: string;
  weekend: boolean;
}

/**
 * *Ruhezeit* in the account of a teacher (board Account; REQ-CUST-COMM-004; UJ-04.S40): those of the school or her own. The account page loads
 * this card only while the feature is on.
 */
@Component({
  selector: 'sk-quiet-card',
  imports: [Button, Field, Icon, Input],
  providers: [MessagesApi],
  templateUrl: './quiet-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class QuietCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MessagesApi);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly ready = signal(false);
  protected readonly data = signal<GetQuietHoursResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly draft = signal<Draft | undefined>(undefined);
  protected readonly bad = signal(false);
  protected readonly busy = signal(false);
  protected readonly stale = signal(false);
  protected readonly error = signal('');
  protected readonly said = signal('');
  /** *Eigene Zeit* is chosen: stored, or being typed. */
  protected readonly own = computed(() => !!this.draft() || !!this.data()?.own);
  protected readonly text = computed(() => {
    const d = this.data();
    return d ? quietText(this.i18n, d.own ?? d.school!) : '';
  });

  constructor() {
    void this.i18n.register('comm', commDictionary).then(() => this.ready.set(true));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private latest = 0;

  private async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const data = await this.api.quietHours();
      if (call !== this.latest) return;
      this.data.set(data);
      this.failed.set(false);
    } catch {
      if (call === this.latest) this.failed.set(true);
    }
  }

  /** Opens the form; a live change afterwards moves nothing she typed. */
  protected open(): void {
    const d = this.data();
    if (!d) return;
    const { from, until, weekend } = d.own ?? d.school!;
    this.draft.set({ version: d.version, from, until, weekend });
    this.clear();
  }

  private clear(): void {
    this.bad.set(false);
    this.stale.set(false);
    this.error.set('');
    this.said.set('');
  }

  protected set(change: Partial<Draft>): void {
    this.draft.update((d) => d && { ...d, ...change });
  }

  protected cancel(): void {
    this.draft.set(undefined);
    this.clear();
  }

  protected async reload(): Promise<void> {
    await this.load();
    if (!this.failed()) this.open();
  }

  /** *Wie die Schule*: at once, or back from the form when she had none of her own. */
  protected async school(): Promise<void> {
    const version = this.draft()?.version ?? this.data()!.version;
    if (!this.data()?.own) this.cancel();
    else await this.store(version, undefined);
  }

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    const d = this.draft()!;
    const own = parseQuiet(d.from, d.until, d.weekend);
    this.bad.set(!own);
    if (own) await this.store(d.version, own);
  }

  private async store(version: bigint, own: QuietHours | undefined): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.clear();
    try {
      const data = await this.api.setQuietHours(version, own);
      // An answer to a read that began before the change says nothing any more.
      this.latest++;
      this.data.set(data);
      this.draft.set(undefined);
      this.said.set(this.i18n.t('comm.quiet.saved', { hours: this.text() }));
    } catch (error) {
      this.stale.set(isStale(error));
      this.error.set(this.i18n.t(this.stale() ? 'comm.error.stale' : 'comm.error.other'));
    } finally {
      this.busy.set(false);
    }
  }
}
