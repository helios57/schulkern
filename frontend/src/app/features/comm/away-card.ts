import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { DateDots } from '../../ui/date-input';
import { GrpcError } from 'nggorpc';
import { Absence, GetOutOfOfficeResponse } from '../../../gen/schulkern/comm/v1/messages';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { cardTexts } from '../../core/lazy-card';
import { numericDate, parseDate, value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { commDictionary } from './comm.i18n';
import { isStale } from './labels';
import { fillReply } from './message-labels';
import { MessagesApi } from './messages.api';

/** What the form holds while it is open: a new absence, or the one with this ID as it was read. */
interface Draft {
  id: string;
  version: bigint;
  first: string;
  last: string;
  delegate: string;
  /** Her own words with their placeholders; undefined as long as she leaves those of the school. */
  reply: string | undefined;
}

type Part = 'first' | 'last' | 'delegate' | 'reply' | 'other';

/** Which field the server refuses, and why. */
const REFUSED: Readonly<Record<string, readonly [Part, I18nKey]>> = {
  first_day: ['first', 'comm.away.error.first'],
  overlap: ['first', 'comm.away.error.overlap'],
  last_day: ['last', 'comm.away.error.last'],
  delegate_id: ['delegate', 'comm.away.error.delegate'],
  reply: ['reply', 'comm.away.error.reply'],
};

const NO_ERRORS: Readonly<Record<Part, string>> = { first: '', last: '', delegate: '', reply: '', other: '' };

/**
 * *Abwesenheit* in the account of a teacher (board Account; REQ-CUST-COMM-014; UJ-04.S8): from which day to which one she is away, who reads
 * and answers for her, and what a family reads at once.
 */
@Component({
  selector: 'sk-away-card',
  imports: [DateDots, Button, Field, Icon, Input],
  providers: [MessagesApi],
  templateUrl: './away-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AwayCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MessagesApi);
  protected readonly value = value;
  protected readonly ready = cardTexts(['comm', commDictionary]);
  protected readonly data = signal<GetOutOfOfficeResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly draft = signal<Draft | undefined>(undefined);
  protected readonly busy = signal(false);
  protected readonly stale = signal(false);
  /** Her delegate is away herself on some of the days: she decides whether it stays so. */
  protected readonly question = signal('');
  /** What is wrong, at its field; `other` stands under the form. */
  protected readonly errors = signal(NO_ERRORS);
  protected readonly said = signal('');
  /** What a family would read, with the days and the name she has entered so far. */
  protected readonly preview = computed(() => {
    const d = this.draft();
    return d ? fillReply(d.reply?.trim() || this.data()!.schoolReply, d.last, this.name(d.delegate)) : '';
  });
  protected readonly told = computed(() => {
    const name = this.name(this.draft()?.delegate ?? '');
    return name ? this.i18n.t('comm.away.told', { name }) : '';
  });

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private latest = 0;

  private async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const data = await this.api.outOfOffice();
      if (call !== this.latest) return;
      this.data.set(data);
      this.failed.set(false);
    } catch {
      if (call === this.latest) this.failed.set(true);
    }
  }

  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  /** What she used has gone with the change: the keyboard and a screen reader go on at the first of these places that is there. */
  private focus(...places: readonly string[]): void {
    afterNextRender(
      () => {
        const at = places.map((p) => this.host.nativeElement.querySelector<HTMLElement>(p)).find((e) => e !== null);
        at?.focus();
      },
      { injector: this.injector },
    );
  }

  /** Back in the list: at the absence she had open, or at *Abwesenheit eintragen*. */
  private focusList(id: string): void {
    this.focus(`[data-absence="${id}"]`, '[data-e2e="account.away.new"]');
  }

  private name(id: string): string {
    return this.data()?.teachers.find((t) => t.id === id)?.name ?? '';
  }

  protected days(a: Absence): string {
    return this.i18n.t('comm.away.days', { first: numericDate(a.firstDay), last: numericDate(a.lastDay) });
  }

  /** Why messages wait for her although somebody stands in. */
  protected warning(a: Absence): string {
    if (a.delegateGone) return this.i18n.t('comm.away.gone');
    if (!a.delegateAwayFrom) return '';
    return this.i18n.t('comm.away.delegateAway', {
      name: a.delegateName,
      first: numericDate(a.delegateAwayFrom),
      last: numericDate(a.delegateAwayUntil),
    });
  }

  /** Opens the form, for a new absence or with one she has; a live change afterwards moves nothing she typed. */
  protected open(a?: Absence): void {
    this.clear();
    this.draft.set({
      id: a?.id ?? '',
      version: a?.version ?? 0n,
      first: numericDate(a?.firstDay),
      last: numericDate(a?.lastDay),
      delegate: a?.delegateGone ? '' : (a?.delegateId ?? ''),
      reply: a?.reply || undefined,
    });
    this.focus('[data-e2e="account.away.first"]');
  }

  private clear(): void {
    this.stale.set(false);
    this.question.set('');
    this.errors.set(NO_ERRORS);
    this.said.set('');
  }

  protected set(change: Partial<Draft>): void {
    this.question.set('');
    // What was wrong is looked at again when she saves.
    if (!this.stale()) this.errors.set(NO_ERRORS);
    this.draft.update((d) => d && { ...d, ...change });
  }

  protected cancel(): void {
    const id = this.draft()?.id ?? '';
    this.draft.set(undefined);
    this.clear();
    this.focusList(id);
  }

  /** *Neuen Stand laden*: the absence as somebody saved it meanwhile; one that is gone is entered as a new one. */
  protected async reload(): Promise<void> {
    const id = this.draft()?.id;
    await this.load();
    if (this.failed()) return;
    if (this.draft()) this.open(this.data()!.absences.find((a) => a.id === id));
    else this.clear();
  }

  private refuse(part: Part, key: I18nKey): void {
    this.errors.set({ ...NO_ERRORS, [part]: this.i18n.t(key) });
    if (part !== 'other') this.focus(`[data-e2e="account.away.${part}"]`);
  }

  protected async save(event?: Event): Promise<void> {
    event?.preventDefault();
    const d = this.draft()!;
    const [firstDay, lastDay] = [parseDate(d.first), parseDate(d.last)];
    if (!firstDay) this.refuse('first', 'comm.away.error.first');
    else if (!lastDay) this.refuse('last', 'comm.away.error.last');
    else if (!d.delegate) this.refuse('delegate', 'comm.away.error.delegate');
    else
      await this.store({
        absence: Absence.fromPartial({
          id: d.id,
          version: d.version,
          firstDay,
          lastDay,
          delegateId: d.delegate,
          reply: d.reply?.trim() ?? '',
        }),
        remove: false,
        // Without the event she has read that messages would wait, and saves it all the same.
        anyway: !event,
      });
  }

  /** *Entfernen*: from now on the messages are hers again. */
  protected async remove(a: Absence): Promise<void> {
    await this.store({ absence: a, remove: true, anyway: false });
  }

  private async store(change: { absence: Absence; remove: boolean; anyway: boolean }): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.clear();
    try {
      const { outOfOffice, delegateAway } = await this.api.setOutOfOffice(change);
      // An answer to a read that began before the change says nothing any more.
      this.latest++;
      this.data.set(outOfOffice);
      if (delegateAway) {
        this.question.set(
          this.warning({
            ...delegateAway,
            delegateAwayFrom: delegateAway.firstDay,
            delegateAwayUntil: delegateAway.lastDay,
          }),
        );
        this.focus('[data-e2e="account.away.anyway"]');
        return;
      }
      this.draft.set(undefined);
      this.focusList(change.absence.id);
      this.said.set(this.i18n.t(change.remove ? 'comm.away.removed' : 'comm.away.saved'));
    } catch (error) {
      this.stale.set(isStale(error));
      const [part, key] =
        (error instanceof GrpcError && REFUSED[error.message]) || (['other', 'comm.error.other'] as const);
      this.refuse(part, this.stale() ? 'comm.error.stale' : key);
    } finally {
      this.busy.set(false);
    }
  }
}
