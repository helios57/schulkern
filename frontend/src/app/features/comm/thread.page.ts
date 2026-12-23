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
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { map } from 'rxjs';
import type { Attachment } from '../../../gen/schulkern/comm/v1/announcements';
import { GetThreadResponse, Message, RecipientKind } from '../../../gen/schulkern/comm/v1/messages';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { zurichDateTime } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { Files, MESSAGE_FILES } from './files';
import { fileMeta } from './labels';
import { MessageBox } from './message-box';
import { CLOSED, arrivalNote, readerName, laterText, refused, sideName } from './message-labels';
import { MessagesApi } from './messages.api';
import { PlainText } from './plain-text';

/** How many messages a conversation shows more at a time. */
const PAGE = 50;

/** One conversation with the box for an answer (board Messages; UJ-04.S2, S40). */
@Component({
  selector: 'sk-thread-page',
  imports: [Button, Chip, Icon, MessageBox, PlainText, RouterLink, BackLink],
  templateUrl: './thread.page.html',
  host: { class: 'sk-cm-detail' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ThreadPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MessagesApi);
  private readonly files = inject(Files);
  private readonly session = inject(SessionStore);
  private readonly page = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);
  protected readonly fileMeta = fileMeta;
  protected readonly at = zurichDateTime;

  protected readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    initialValue: '',
  });
  private readonly loaded = signal<{ id: string; view: Role; data: GetThreadResponse } | undefined>(undefined);
  /** The conversation of the address: the one shown before is never seen under another address or in another view. */
  protected readonly data = computed(() => {
    const l = this.loaded();
    return l && l.id === this.id() && l.view === this.session.view() ? l.data : undefined;
  });
  protected readonly gone = signal(false);
  protected readonly failed = signal(false);
  protected readonly fileFailed = signal(false);
  protected readonly loading = signal(false);
  private readonly limit = signal({ id: '', n: PAGE });
  /** What she typed here; another conversation has its own. */
  protected readonly draft = computed(() => {
    this.session.view();
    return this.api.draft(this.id());
  });
  private readonly tried = signal('');
  protected readonly textError = computed(() =>
    this.tried() === this.id() && this.draft().text().trim() === '' ? this.i18n.t('comm.msg.error.text') : '',
  );
  protected readonly closed = computed((): I18nKey | undefined => {
    const key = CLOSED[this.data()?.closed ?? 0];
    const own = this.session.view() === Role.ROLE_STUDENT_OS;
    return own && key === 'comm.msg.closed.teacher' ? 'comm.msg.closed.teacher.own' : key;
  });
  protected readonly quiet = computed(() => {
    const r = this.data()?.recipient;
    if (!r || this.closed()) return '';
    const today = this.session.me()?.today;
    // Of whoever reads along only what is not seen above: that a message waits for her.
    return [r, ...this.data()!.readsAlong.filter((x) => x.waits)]
      .map((x) => arrivalNote(this.i18n, x, today))
      .filter((text) => text !== '')
      .join(' ');
  });
  protected readonly teacher = computed(() => this.session.view() === Role.ROLE_TEACHER);
  /** A message to a duty is urgent. */
  protected readonly duty = computed(() => this.data()?.recipient?.kind === RecipientKind.RECIPIENT_KIND_DUTY);
  /** "Mit Lukas Meier. Es lesen mit: Ruth Ammann, Schulleitung." */
  protected readonly with = computed(() => {
    const d = this.data();
    if (!d) return '';
    const along = [
      ...d.readsAlong.map((r) => readerName(this.i18n, r)),
      ...(d.withAdmin ? [this.i18n.t('shell.role.SCHOOL_ADMIN')] : []),
    ];
    const [name, deputy] = [sideName(this.i18n, d.thread!.withKind, d.recipient?.name ?? ''), d.recipient?.deputy];
    const who = deputy ? this.i18n.t('comm.msg.with.deputy', { name, deputy }) : this.i18n.t('comm.msg.with', { name });
    return along.length > 0 ? `${who} ${this.i18n.t('comm.msg.along', { names: along.join(', ') })}` : who;
  });

  constructor() {
    let latest = 0;
    effect(() => {
      this.api.changes();
      const [id, view, limit] = [this.id(), this.session.view(), this.limit()];
      const call = ++latest;
      untracked(() => void this.load(id, view, limit.id === id ? limit.n : PAGE, () => call === latest));
    });
  }

  private async load(id: string, view: Role, limit: number, current: () => boolean): Promise<void> {
    if (!id) return;
    const first = this.loaded()?.id !== id;
    if (first) this.gone.set(false);
    try {
      const data = await this.api.thread(id, view, limit);
      if (!current()) return;
      this.loaded.set({ id, view, data });
      this.gone.set(false);
      this.failed.set(false);
      if (first) afterNextRender(() => this.showNewest(), { injector: this.injector });
      const last = data.messages.at(-1);
      // Opening it has also seen its notices. Without this it stays marked as new; opening it again tries again.
      if ((first || data.thread!.unread) && last)
        this.api
          .read(id, last.id, view)
          .catch((error: unknown) => console.warn('the message was not marked read', error));
    } catch (error) {
      if (!current()) return;
      const gone =
        error instanceof GrpcError && [GrpcStatus.NOT_FOUND, GrpcStatus.PERMISSION_DENIED].includes(error.code);
      if (gone) this.loaded.set(undefined);
      this.gone.set(gone);
      this.failed.set(!gone);
    }
    this.loading.set(false);
  }

  private showNewest(): void {
    this.page.nativeElement.querySelector('[data-newest]')?.scrollIntoView({ block: 'nearest' });
  }

  protected earlier(): void {
    const id = this.id();
    this.loading.set(true);
    this.limit.update((l) => ({ id, n: (l.id === id ? l.n : PAGE) + PAGE }));
  }

  /** "Lukas Meier ist nicht mehr zuständig. Ruth Ammann liest weiterhin." */
  protected readonly former = computed(() => {
    const d = this.data();
    if (!d?.formerTeacher || this.closed()) return '';
    const names = [
      ...(d.recipient?.kind === RecipientKind.RECIPIENT_KIND_TEACHER ? [d.recipient.name] : []),
      ...d.readsAlong.map((r) => readerName(this.i18n, r)),
    ];
    const text = this.i18n.t('comm.msg.former', { name: d.formerTeacher });
    return names.length > 0 ? `${text} ${this.i18n.t('comm.msg.former.now', { names: names.join(', ') })}` : text;
  });

  /** "Gespeichert – wird Lukas Meier morgen um 07:30 zugestellt (Ruhezeit)", for each person it has not reached yet. */
  protected held(m: Message): string[] {
    return m.waiting.map((w) =>
      laterText(this.i18n, w.away ? 'msg.held.away' : 'msg.held', w.until!, this.session.me()?.today, { name: w.name }),
    );
  }

  protected async send(): Promise<void> {
    // The conversation and its text are fixed here: she may open another one while it is sent.
    const [id, view, draft] = [this.id(), this.session.view(), this.draft()];
    if (draft.busy()) return;
    this.tried.set(id);
    if (draft.text().trim() === '') return;
    draft.busy.set(true);
    draft.error.set('');
    try {
      await this.api.send(draft, id, view);
      draft.text.set('');
      draft.files.set([]);
      this.tried.set('');
    } catch (error) {
      draft.error.set(this.i18n.t(refused(error)));
    } finally {
      draft.busy.set(false);
      this.api.reload();
    }
  }

  protected async open(file: Attachment): Promise<void> {
    this.fileFailed.set(false);
    try {
      await this.files.open(file, MESSAGE_FILES);
    } catch {
      this.fileFailed.set(true);
    }
  }
}
