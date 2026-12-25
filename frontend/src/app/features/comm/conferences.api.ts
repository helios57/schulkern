import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  BookConferenceResponse,
  ConferenceAnswer,
  ConferenceServiceDefinition,
  EnterConferenceResponse,
  GetConferenceFormResponse,
  JoinConferenceResponse,
  ListFamilyConferencesResponse,
  MoveConferenceResponse,
  PublishConferencesRequest,
  TeacherConference,
} from '../../../gen/schulkern/comm/v1/conferences';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Commands } from '../../core/rpc/attempt';
import { EventStream } from '../../core/rpc/events';
import { CHILDREN_EVENT } from '../../core/shell/children-event';

/** The conferences with parents (ConferenceService, slice 8A.6); `changes` moves with every live change. */
@Injectable()
export class ConferencesApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ConferenceServiceDefinition;
  private readonly commands = new Commands();
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of('schulkern.comm.v1.ConferencesChanged').subscribe(bump),
      // A child came to the family or a right of the guardian changed: other slots are hers to book.
      events?.of(CHILDREN_EVENT).subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  family(): Promise<ListFamilyConferencesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listFamilyConferences, {}));
  }

  book(slotId: string, studentId: string, note: string, acceptOverlap: boolean): Promise<BookConferenceResponse> {
    return this.commands.send('bookConference', { slotId, studentId, note, acceptOverlap }, (r) =>
      this.transport.request(this.service, this.service.methods.bookConference, r),
    );
  }

  /** What the family wants instead of a slot of a round; unspecified takes it back. */
  async answer(seriesId: string, studentId: string, answer: ConferenceAnswer, note: string): Promise<void> {
    await this.commands.send('answerConference', { seriesId, studentId, answer, note }, (r) =>
      this.transport.request(this.service, this.service.methods.answerConference, r),
    );
  }

  /** Moves a conference to another slot of its series; the old one is hers until the new one is. */
  move(bookingId: string, slotId: string, acceptOverlap: boolean): Promise<MoveConferenceResponse> {
    return this.commands.send('moveConference', { bookingId, slotId, acceptOverlap }, (r) =>
      this.transport.request(this.service, this.service.methods.moveConference, r),
    );
  }

  join(bookingId: string, acceptOverlap: boolean): Promise<JoinConferenceResponse> {
    return this.commands.send('joinConference', { bookingId, acceptOverlap }, (r) =>
      this.transport.request(this.service, this.service.methods.joinConference, r),
    );
  }

  async cancel(at: { bookingId: string; slotId: string }, message = '', removeSlot = false): Promise<void> {
    const { bookingId, slotId } = at;
    await this.commands.send('cancelConference', { bookingId, slotId, message, removeSlot }, (r) =>
      this.transport.request(this.service, this.service.methods.cancelConference, r),
    );
  }

  async kept(view: Role): Promise<TeacherConference[]> {
    return (
      await firstValueFrom(this.transport.request(this.service, this.service.methods.listTeacherConferences, { view }))
    ).conferences;
  }

  form(teacherId: string, view: Role): Promise<GetConferenceFormResponse> {
    const request = { teacherId, view };
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getConferenceForm, request));
  }

  /** Cancels what a teacher has left on a day, with one message to all; how many conferences that were. */
  async cancelDay(teacherId: string, day: LocalDate | undefined, message: string): Promise<number> {
    const answer = await this.commands.send('cancelConferenceDay', { teacherId, day, message }, (r) =>
      this.transport.request(this.service, this.service.methods.cancelConferenceDay, r),
    );
    return answer.cancelled;
  }

  async publish(request: Omit<PublishConferencesRequest, 'idempotencyKey'>): Promise<void> {
    await this.commands.send('publishConferences', request, (r) =>
      this.transport.request(this.service, this.service.methods.publishConferences, r),
    );
  }

  async remove(slotId: string): Promise<void> {
    await this.commands.send('removeConferenceSlot', { slotId }, (r) =>
      this.transport.request(this.service, this.service.methods.removeConferenceSlot, r),
    );
  }

  enter(
    slotId: string,
    studentId: string,
    guardians: string[],
    message: string,
    acceptOverlap: boolean,
  ): Promise<EnterConferenceResponse> {
    return this.commands.send('enterConference', { slotId, studentId, guardians, message, acceptOverlap }, (r) =>
      this.transport.request(this.service, this.service.methods.enterConference, r),
    );
  }
}
