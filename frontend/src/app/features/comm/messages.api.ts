import { DestroyRef, Injectable, Signal, WritableSignal, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import type { Attachment } from '../../../gen/schulkern/comm/v1/announcements';
import {
  Absence,
  GetOutOfOfficeResponse,
  GetQuietHoursResponse,
  GetThreadFormResponse,
  GetThreadResponse,
  ListThreadsResponse,
  MessageServiceDefinition,
  QuietHours,
  StartThreadRequest,
} from '../../../gen/schulkern/comm/v1/messages';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Commands } from '../../core/rpc/attempt';
import { EventStream } from '../../core/rpc/events';
import { SessionStore } from '../../core/rpc/session.store';
import { CHILDREN_EVENT } from '../../core/shell/children-event';

/** The live events that change what a person reads: a message, the school's settings, who teaches whom, and the children and rights of a guardian. */
const EVENTS = [
  'schulkern.comm.v1.MessagesChanged',
  'schulkern.comm.v1.CommSettingsChanged',
  'schulkern.core.v1.TeachingChanged',
  CHILDREN_EVENT,
];

/** Whom a new message is about and goes to: the child, the recipient, a second teacher who reads along, and the school admin. */
export interface MessageChoice {
  student: string;
  to: string;
  co: string;
  admin: boolean;
}

export const NO_CHOICE: MessageChoice = { student: '', to: '', co: '', admin: false };

/** What somebody typed in one place: a conversation, or the form for a new one. */
export interface MessageDraft {
  readonly choice: WritableSignal<MessageChoice>;
  readonly topic: WritableSignal<string>;
  readonly text: WritableSignal<string>;
  readonly files: WritableSignal<readonly Attachment[]>;
  /** The files that are uploading. */
  readonly uploading: WritableSignal<number>;
  readonly busy: WritableSignal<boolean>;
  readonly error: WritableSignal<string>;
  /** The keys of the attempts to send it: a retry after a lost answer sends it once. */
  readonly commands: Commands;
}

const emptyDraft = (): MessageDraft => ({
  choice: signal(NO_CHOICE),
  topic: signal(''),
  text: signal(''),
  files: signal([]),
  uploading: signal(0),
  busy: signal(false),
  error: signal(''),
  commands: new Commands(),
});

/** The messages between a family and the school (MessageService, slice 8A.3); `changes` moves with every live change. */
@Injectable()
export class MessagesApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = MessageServiceDefinition;
  private readonly session = inject(SessionStore);
  private readonly commands = new Commands();
  private readonly count = signal(0);
  readonly changes: Signal<number> = this.count;
  private readonly drafts = new Map<string, MessageDraft>();

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.reload();
    const subs = [...EVENTS.map((type) => events?.of(type).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  reload(): void {
    this.count.update((n) => n + 1);
  }

  /**
   * What the person typed in a conversation ('' for the form of a new one), in her view. It stays while she looks at another one, and never
   * stands in another conversation, view or account.
   */
  draft(thread: string): MessageDraft {
    const at = `${this.session.me()?.userId} ${this.session.view()} ${thread}`;
    const draft = this.drafts.get(at) ?? emptyDraft();
    this.drafts.set(at, draft);
    return draft;
  }

  list(view: Role, limit: number): Promise<ListThreadsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listThreads, { view, limit }));
  }

  thread(threadId: string, view: Role, limit: number): Promise<GetThreadResponse> {
    const request = { threadId, view, limit };
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getThread, request));
  }

  form(studentId: string, view: Role): Promise<GetThreadFormResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getThreadForm, { studentId, view }),
    );
  }

  /** Begins a conversation and returns its ID. */
  async start(draft: MessageDraft, request: Omit<StartThreadRequest, 'idempotencyKey'>): Promise<string> {
    const answer = await draft.commands.send('start', request, (r) =>
      this.transport.request(this.service, this.service.methods.startThread, r),
    );
    return answer.threadId;
  }

  async send(draft: MessageDraft, threadId: string, view: Role): Promise<void> {
    const request = { threadId, view, text: draft.text(), attachmentIds: draft.files().map((f) => f.id) };
    await draft.commands.send('send', request, (r) =>
      this.transport.request(this.service, this.service.methods.sendMessage, r),
    );
  }

  async read(threadId: string, messageId: string, view: Role): Promise<void> {
    const request = { threadId, messageId, view };
    await firstValueFrom(this.transport.request(this.service, this.service.methods.markThreadRead, request));
  }

  quietHours(): Promise<GetQuietHoursResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getQuietHours, {}));
  }

  outOfOffice(): Promise<GetOutOfOfficeResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getOutOfOffice, {}));
  }

  /** Enters, changes or takes back an absence; `delegateAway` is a question, and nothing was saved. */
  async setOutOfOffice(change: {
    absence: Absence;
    remove: boolean;
    anyway: boolean;
  }): Promise<{ outOfOffice: GetOutOfOfficeResponse; delegateAway: Absence | undefined }> {
    const answer = await this.commands.send('away', change, (r) =>
      this.transport.request(this.service, this.service.methods.setOutOfOffice, r),
    );
    return { outOfOffice: answer.outOfOffice!, delegateAway: answer.delegateAway };
  }

  /** `own` unset: those of the school. */
  async setQuietHours(version: bigint, own: QuietHours | undefined): Promise<GetQuietHoursResponse> {
    const answer = await this.commands.send('quiet', { version, own }, (r) =>
      this.transport.request(this.service, this.service.methods.setQuietHours, r),
    );
    return answer.quietHours!;
  }
}
