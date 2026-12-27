import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { AnnouncementServiceDefinition, type RemindUnreadResponse } from '../../../gen/schulkern/comm/v1/announcements';
import {
  type GetListQuestionsResponse,
  type ListAnswer,
  type ListRequest,
  ListRequestServiceDefinition,
} from '../../../gen/schulkern/comm/v1/list_requests';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { Commands } from '../../core/rpc/attempt';
import { EventStream } from '../../core/rpc/events';

const EVENTS = [
  'schulkern.comm.v1.AnnouncementChanged',
  'schulkern.core.v1.ChildListsChanged',
  'schulkern.core.v1.PeopleChanged',
];

/** Which children of which list, as the page shows them. */
export interface AskedChildren {
  readonly listId: string;
  readonly siteId: string;
  readonly levelId: string;
  readonly openingId: string;
}

/** The request as somebody saw it when she began to change it. */
export type Seen = Pick<ListRequest, 'announcementId' | 'version'>;

/** The questions of a list of children to the parents (ListRequestService, slice 9B.22); `changes` moves with every live change. */
@Injectable()
export class ListRequestsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly rpc = ListRequestServiceDefinition;
  private readonly posts = AnnouncementServiceDefinition;
  private readonly commands = new Commands();
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((type) => events?.of(type).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  async get(asked: AskedChildren): Promise<ListRequest> {
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getListRequest, asked))).request!;
  }

  async send(asked: AskedChildren, answerUntil: LocalDate, hintDays: number): Promise<ListRequest> {
    const answer = await this.commands.send('send', { ...asked, answerUntil, hintDays }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.sendListRequest, r),
    );
    return answer.request!;
  }

  async extend(asked: AskedChildren): Promise<ListRequest> {
    const answer = await this.commands.send('extend', asked, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.extendListRequest, r),
    );
    return answer.request!;
  }

  async change(x: Seen, answerUntil: LocalDate, hintDays: number): Promise<void> {
    const request = { announcementId: x.announcementId, version: x.version, answerUntil, hintDays };
    await this.commands.send('change', request, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.changeListRequest, r),
    );
  }

  /** A click after the last reminder is a new one. */
  remind(x: ListRequest): Promise<RemindUnreadResponse> {
    return this.commands.send(
      'remind',
      { announcementId: x.announcementId },
      (r) => this.transport.request(this.posts, this.posts.methods.remindUnread, r),
      `${x.remindedAt?.getTime()}`,
    );
  }

  async cancel(x: Seen): Promise<void> {
    await this.commands.send('cancel', { announcementId: x.announcementId, version: x.version, message: '' }, (r) =>
      this.transport.request(this.posts, this.posts.methods.cancelAnnouncement, r),
    );
  }

  questions(announcementId: string): Promise<GetListQuestionsResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getListQuestions, { announcementId }));
  }

  /** `edit` tells one save of the same answers from the next, because the other parent may have changed them between. */
  async answer(announcementId: string, answers: ListAnswer[], edit: number): Promise<void> {
    await this.commands.send(
      'answer',
      { announcementId, answers },
      (r) => this.transport.request(this.rpc, this.rpc.methods.answerListQuestions, r),
      `${edit}`,
    );
  }
}
