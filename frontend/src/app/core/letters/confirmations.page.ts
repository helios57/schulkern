import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { RouterLink } from '@angular/router';
import {
  Commune,
  CommuneSending,
  Confirmation,
  ListConfirmationsResponse,
  SendingState,
} from '../../../gen/schulkern/core/v1/communes';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { I18n, I18nKey } from '../i18n/i18n';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { numericDate, value, zurichDateTime } from '../people/labels';
import { saveFile } from '../save-file';
import { SaveNote } from '../settings/save-note';
import { CommunesApi, communeProblem } from './communes.api';
import { hintText, isExit, isHint } from './confirmation-text';

const STATES: Readonly<Record<number, I18nKey>> = {
  [SendingState.SENDING_STATE_FINISHED]: 'communes.state.finished',
  [SendingState.SENDING_STATE_QUEUED]: 'communes.state.queued',
  [SendingState.SENDING_STATE_SENT]: 'communes.state.sent',
  [SendingState.SENDING_STATE_FAILED]: 'communes.state.failed',
  [SendingState.SENDING_STATE_BY_HAND]: 'communes.state.byHand',
};

const FAILURES: Readonly<Record<string, I18nKey>> = {
  rejected: 'communes.failure.rejected',
  unavailable: 'communes.failure.unavailable',
  interrupted: 'communes.failure.interrupted',
  mail_off: 'communes.failure.mailOff',
  no_email: 'communes.failure.noEmail',
  unreadable: 'communes.failure.unreadable',
};

/** The most confirmations one click finishes (FinishConfirmations). */
const AT_ONCE = 500;

/**
 * *Bestätigungen für die Gemeinden* (boards Confirmations, ConfirmationsPhone; slice 9B.50; REQ-CUST-COMM-036 to -039; UJ-19.S55 to S57): by commune what is due, what was finished
 * and how far it went. Nothing leaves without a click here. Live.
 */
@Component({
  selector: 'sk-confirmations-page',
  imports: [BackLink, Button, Chip, Icon, NgTemplateOutlet, PeopleSearch, RouterLink, SaveNote],
  templateUrl: './confirmations.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ConfirmationsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CommunesApi);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly numericDate = numericDate;
  protected readonly zurichDateTime = zurichDateTime;
  protected readonly State = SendingState;

  protected readonly data = signal<ListConfirmationsResponse | undefined>(undefined);
  protected readonly communes = signal<readonly Commune[]>([]);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  protected readonly problem = signal('');
  /** The commune picked for a child without one, by the child. */
  protected readonly picked = signal<Readonly<Record<string, string>>>({});
  protected readonly search = new ListSearch();
  private latest = 0;

  protected readonly groups = computed(() => {
    const find = (all: readonly Confirmation[]) => this.search.find(all, (c) => [c.childName]);
    return (this.data()?.communes ?? [])
      .map((g) => {
        const due = find(g.due);
        const yearly = due.filter((c) => !isHint(c));
        const sendings = g.sendings
          .map((s) => ({ ...s, shown: find(s.confirmations) }))
          .filter((s) => s.shown.length > 0);
        const ready = g.communeId ? yearly.filter((c) => !c.own && c.birthDate).slice(0, AT_ONCE) : [];
        return { ...g, hints: due.filter(isHint), yearly, sendings, ready };
      })
      .filter((g) => g.hints.length + g.yearly.length + g.sendings.length > 0);
  });
  protected readonly discarded = computed(() => this.search.find(this.data()?.discarded ?? [], (c) => [c.childName]));
  private readonly children = (d: ListConfirmationsResponse | undefined) => [
    ...(d?.communes ?? []).flatMap((g) => [...g.due, ...g.sendings.flatMap((s) => s.confirmations)]),
    ...(d?.discarded ?? []),
  ];
  protected readonly total = computed(() => this.children(this.data()).length);
  protected readonly found = computed(() => this.search.find(this.children(this.data()), (c) => [c.childName]).length);

  constructor() {
    effect(() => {
      this.api.changed();
      untracked(() => void this.load());
    });
  }

  protected async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const [data, all] = await Promise.all([this.api.confirmations(), this.api.communes()]);
      if (mine !== this.latest) return;
      this.data.set(data);
      this.communes.set(all.communes);
      this.failed.set(false);
    } catch (error) {
      console.warn('the confirmations did not load', error);
      if (mine === this.latest) this.failed.set(true);
    }
  }

  protected id(c: Confirmation): string {
    return [c.studentId, c.kind, c.yearId, numericDate(c.lastDay)].join(' ');
  }

  protected ask(c: Confirmation): string {
    return hintText(this.i18n, c);
  }

  protected what(c: Confirmation): string {
    if (isExit(c)) return this.i18n.t('communes.kind.exit', { day: numericDate(c.lastDay) });
    return this.i18n.t('communes.kind.school', { year: c.yearName });
  }

  protected stateOf(s: CommuneSending): string {
    const key = STATES[s.state];
    return key ? this.i18n.t(key) : '';
  }

  protected failureOf(s: CommuneSending): string {
    const key = FAILURES[s.failure];
    return this.i18n.t(key ?? 'communes.failure.unavailable');
  }

  /** It is finished but not out, so it can still be taken back. */
  protected waits(s: CommuneSending): boolean {
    return s.state === SendingState.SENDING_STATE_FINISHED || s.state === SendingState.SENDING_STATE_FAILED;
  }

  protected pick(c: Confirmation, communeId: string): void {
    this.picked.update((all) => ({ ...all, [c.studentId]: communeId }));
  }

  private async run(what: () => Promise<string>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.saved.set('');
    this.problem.set('');
    try {
      const said = await what();
      if (said) await this.load();
      this.saved.set(said);
    } catch (error) {
      console.warn('the confirmations did not go', error);
      await this.load();
      this.problem.set(communeProblem(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
  }

  protected assign(c: Confirmation): Promise<void> {
    const to = this.picked()[c.studentId];
    return this.run(async () => {
      if (!to) return '';
      await this.api.set(crypto.randomUUID(), c.studentId, to, '');
      const commune = this.communes().find((x) => x.id === to)?.name ?? '';
      return this.i18n.t('communes.assigned', { name: c.childName, commune });
    });
  }

  protected finish(communeId: string, items: readonly Confirmation[]): Promise<void> {
    return this.run(async () => {
      const mails = await this.api.finish(crypto.randomUUID(), communeId, [...items]);
      return this.i18n.t(mails ? 'communes.done.mails' : 'communes.done.finished');
    });
  }

  protected send(s: CommuneSending, byHand: boolean): Promise<void> {
    return this.run(async () => {
      await this.api.send(crypto.randomUUID(), s.id, byHand);
      return this.i18n.t(byHand ? 'communes.done.byHand' : 'communes.done.mails');
    });
  }

  protected settle(c: Confirmation, restore: boolean): Promise<void> {
    return this.run(async () => {
      await this.api.settle(crypto.randomUUID(), c, restore);
      return this.i18n.t(restore ? 'communes.done.restored' : 'communes.done.discarded', { name: c.childName });
    });
  }

  protected review(due: Confirmation): Promise<void> {
    return this.run(async () => {
      saveFile(this.document, await this.api.open({ $case: 'due', due }));
      return '';
    });
  }

  protected download(s: CommuneSending): Promise<void> {
    return this.run(async () => {
      saveFile(this.document, await this.api.open({ $case: 'sendingId', sendingId: s.id }));
      return '';
    });
  }
}
