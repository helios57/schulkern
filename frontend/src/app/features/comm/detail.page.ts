import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { map } from 'rxjs';
import formCss from '../../../styles/family-form.css' with { loader: 'file' };
import {
  Announcement,
  AnnouncementChange,
  AnnouncementKind,
  AnnouncementState,
  Attachment,
  ChildRegistration,
  LateRequest,
  ListRegistrationsResponse,
  ReadReceipts,
  RegistrationRow,
} from '../../../gen/schulkern/comm/v1/announcements';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { I18n } from '../../core/i18n/i18n';
import { numericDate, zurichDateTime, zurichDay } from '../../core/people/labels';
import { lazyCard } from '../../core/lazy-card';
import { SessionStore } from '../../core/rpc/session.store';
import { loadStyles } from '../../core/styles';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { CommApi } from './comm.api';
import { ConsentCard } from './consent-card';
import { Files } from './files';
import { CONSENT, STATES, audienceName, changeText, fileMeta, kindName, weekday } from './labels';
import { CommPhoto } from './photo';
import { PlainText } from './plain-text';
import { ReceiptsCard } from './receipts-card';
import { RegisterCard } from './register-card';

/**
 * One announcement (board AnnouncementDetail; UJ-04.S1, E8, S9, S41): the text with its files, for a family the registration of each child,
 * for the author and the school admin the list of the registrations and the households that have read it, live. Opening it counts as
 * read.
 */
@Component({
  selector: 'sk-announcement-page',
  imports: [
    BackLink,
    Button,
    Chip,
    CommPhoto,
    ConsentCard,
    Icon,
    NgComponentOutlet,
    PeopleSearch,
    PlainText,
    ReceiptsCard,
    RegisterCard,
    RouterLink,
  ],
  templateUrl: './detail.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AnnouncementPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CommApi);
  protected readonly files = inject(Files);
  private readonly session = inject(SessionStore);
  private readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    initialValue: '',
  });

  protected readonly item = signal<Announcement | undefined>(undefined);
  protected readonly list = signal<ListRegistrationsResponse | undefined>(undefined);
  protected readonly receipts = signal<ReadReceipts | undefined>(undefined);
  protected readonly missing = signal(false);
  protected readonly failed = signal(false);
  protected readonly fileFailed = signal(false);
  protected readonly states = computed(() => (this.consent() ? CONSENT : STATES));
  protected readonly fileMeta = fileMeta;
  protected readonly at = zurichDateTime;
  protected readonly date = numericDate;

  protected readonly event = computed(() => this.item()?.content?.event);
  protected readonly consent = computed(() => this.item()?.content?.consent);
  /** The questions of a list of children (slice 9B.22): answered here, and read on the list. */
  protected readonly asks = computed(() => this.item()?.content?.kind === AnnouncementKind.ANNOUNCEMENT_KIND_REQUEST);
  protected readonly questions = lazyCard(
    async () => (await Promise.all([import('./list-questions-card'), loadStyles(formCss)]))[0].ListQuestionsCard,
    () => this.asks() && this.session.view() === Role.ROLE_GUARDIAN,
  );
  /** The photos one sees, each with its number among all of them, as the notes about the hidden ones count. */
  protected readonly photos = computed(() =>
    (this.item()?.content?.photos ?? []).map((p, i) => ({ ...p, n: i + 1 })).filter((p) => !p.hidden),
  );
  /** Which of her photos are hidden and why, without a word because of whom. */
  protected readonly hidden = computed(() =>
    (this.item()?.content?.photos ?? []).flatMap((p, i) => {
      if (!p.hidden) return [];
      const n = i + 1;
      if (p.hiddenSince) return [this.i18n.t('comm.photo.hidden.revoked', { n, day: zurichDay(p.hiddenSince) })];
      return [this.i18n.t(p.hiddenWider ? 'comm.photo.hidden.wider' : 'comm.photo.hidden.ended', { n })];
    }),
  );
  protected readonly search = new ListSearch();
  protected readonly rows = computed(() => this.search.find(this.list()?.rows ?? [], (r) => [r.name, r.className]));
  protected readonly cancelled = computed(() => this.item()?.state === AnnouncementState.ANNOUNCEMENT_STATE_CANCELLED);
  protected readonly over = computed(() => {
    const c = this.item()?.content;
    if (!c) return '';
    return `${kindName(this.i18n, c.kind)} · ${audienceName(this.i18n, c.audience!.kind, this.item()!.audienceNames, this.item()!.authorName)}`;
  });
  protected readonly when = computed(() => {
    const e = this.event();
    return e ? `${weekday(e.day, this.i18n.locale())}, ${numericDate(e.day)}, ${e.startsAt}–${e.endsAt}` : '';
  });
  protected readonly isEvent = computed(() => this.item()?.content?.kind === AnnouncementKind.ANNOUNCEMENT_KIND_EVENT);
  protected readonly count = computed(() =>
    this.i18n.t(this.consent() ? 'comm.consent.count' : 'comm.list.count', {
      n: this.list()?.registered ?? 0,
      of: this.list()?.rows.length ?? 0,
    }),
  );

  /** The announcement the server was told is read. */
  private read = '';

  constructor() {
    let latest = 0;
    effect(() => {
      this.api.changes();
      const [id, view] = [this.id(), this.session.view()];
      const call = ++latest;
      untracked(() => void this.load(id, view, () => call === latest));
    });
  }

  private async load(id: string, view: Role, current: () => boolean): Promise<void> {
    if (!id) return;
    try {
      const item = await this.api.get(id, view);
      const lists = item.content?.event?.registration || item.content?.consent;
      const list = item.manages && lists ? await this.api.registrations(id) : undefined;
      const draft = item.state === AnnouncementState.ANNOUNCEMENT_STATE_DRAFT;
      // Whom the questions of a list reached stands on the list, as she may know of it.
      const asks = item.content?.kind === AnnouncementKind.ANNOUNCEMENT_KIND_REQUEST;
      const receipts = item.manages && !draft && !asks ? await this.api.receipts(id) : undefined;
      if (!current()) return;
      this.item.set(item);
      this.list.set(list);
      this.receipts.set(receipts);
      this.missing.set(false);
      this.failed.set(false);
      if (this.read !== id && !draft) {
        this.read = id;
        // Without it the announcement stays marked as new; opening it again tries again.
        this.api.read(id).catch((error: unknown) => console.warn('the receipt was not noted', error));
      }
    } catch (error) {
      if (!current()) return;
      const gone =
        error instanceof GrpcError && [GrpcStatus.NOT_FOUND, GrpcStatus.INVALID_ARGUMENT].includes(error.code);
      if (gone) this.item.set(undefined);
      this.missing.set(gone);
      this.failed.set(!gone);
    }
  }

  protected reload(): void {
    this.api.changes.update((n) => n + 1);
  }

  protected take(child: ChildRegistration): void {
    this.item.update(
      (a) => a && { ...a, children: a.children.map((c) => (c.studentId === child.studentId ? child : c)) },
    );
  }

  protected changed(c: AnnouncementChange): string {
    return c.fields.map((f) => changeText(this.i18n, f)).join(', ');
  }

  protected answer(row: RegistrationRow, index: number): string {
    if (index >= row.answers.length) return '–';
    return this.i18n.t(row.answers[index] ? 'comm.yes' : 'comm.no');
  }

  /** "Reto Wyss: abmelden" or "Sandra Wyss: anmelden · Braucht Regenstiefel der Schule? Nein". */
  protected request(q: LateRequest, questions: readonly string[]): string {
    const answers = q.answers.map((yes, i) => `${questions[i]} ${this.i18n.t(yes ? 'comm.yes' : 'comm.no')}`);
    const what = this.i18n.t(q.asksToCome ? 'comm.register.asks.come' : 'comm.register.asks.off');
    return `${q.byName}: ${[what, ...answers].join(' · ')}`;
  }

  protected by(row: RegistrationRow): string {
    return row.byName ? `${row.byName}, ${zurichDateTime(row.at)}` : '–';
  }

  protected async open(file: Attachment): Promise<void> {
    this.fileFailed.set(false);
    try {
      await this.files.open(file);
    } catch {
      this.fileFailed.set(true);
    }
  }

  protected async csv(): Promise<void> {
    this.fileFailed.set(false);
    try {
      const file = await this.api.export(this.item()!.id);
      this.files.save(new Blob([file.data.slice()], { type: file.contentType }), file.fileName);
    } catch {
      this.fileFailed.set(true);
    }
  }
}
