import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  ConferenceNoteKind,
  ConferenceNoteServiceDefinition,
  GetShortTalkFormResponse,
  ListConferenceNotesResponse,
  SaveShortTalkRequest,
  ShareConferenceNoteRequest,
  SharedConference,
} from '../../../gen/schulkern/comm/v1/conference_notes';
import { Commands } from '../../core/rpc/attempt';
import { EventStream } from '../../core/rpc/events';

/** A conference or a short talk; one of the two is empty. */
export interface EntryId {
  bookingId: string;
  talkId: string;
}

/** The notes of the conferences and the short talks (ConferenceNoteService, slice 9B.45); `changes` moves with every live change. */
@Injectable()
export class NotesApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ConferenceNoteServiceDefinition;
  /** Several notes may be open side by side, each with the key of its own attempt. */
  private readonly commands = new Map<string, Commands>();
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of('schulkern.comm.v1.ConferenceNotesChanged').subscribe(bump),
      events?.of('schulkern.comm.v1.ConferenceRoundChanged').subscribe(bump),
      // Whether the care of a level reads its notes.
      events?.of('schulkern.comm.v1.CommSettingsChanged').subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  list(studentId: string): Promise<ListConferenceNotesResponse> {
    const { listConferenceNotes } = this.service.methods;
    return firstValueFrom(this.transport.request(this.service, listConferenceNotes, { studentId }));
  }

  async shared(): Promise<SharedConference[]> {
    const { listSharedConferenceNotes } = this.service.methods;
    return (await firstValueFrom(this.transport.request(this.service, listSharedConferenceNotes, {}))).conferences;
  }

  form(studentId: string): Promise<GetShortTalkFormResponse> {
    const { getShortTalkForm } = this.service.methods;
    return firstValueFrom(this.transport.request(this.service, getShortTalkForm, { studentId }));
  }

  /** Saves a note and returns its version. */
  async save(entry: EntryId, kind: ConferenceNoteKind, text: string, rowVersion: bigint): Promise<bigint> {
    const { bookingId, talkId } = entry;
    const answer = await this.of(bookingId + talkId + kind).send(
      'saveConferenceNote',
      { bookingId, talkId, kind, text, rowVersion },
      (r) => this.transport.request(this.service, this.service.methods.saveConferenceNote, r),
    );
    return answer.rowVersion;
  }

  async share(request: Omit<ShareConferenceNoteRequest, 'idempotencyKey'>): Promise<void> {
    await this.of(request.noteId).send('shareConferenceNote', request, (r) =>
      this.transport.request(this.service, this.service.methods.shareConferenceNote, r),
    );
  }

  async saveTalk(request: Omit<SaveShortTalkRequest, 'idempotencyKey'>): Promise<bigint> {
    const answer = await this.of(request.talkId).send('saveShortTalk', request, (r) =>
      this.transport.request(this.service, this.service.methods.saveShortTalk, r),
    );
    return answer.rowVersion;
  }

  async removeTalk(talkId: string, rowVersion: bigint): Promise<void> {
    await this.of(talkId).send('removeShortTalk', { talkId, rowVersion }, (r) =>
      this.transport.request(this.service, this.service.methods.removeShortTalk, r),
    );
  }

  private of(record: string): Commands {
    const known = this.commands.get(record) ?? new Commands();
    this.commands.set(record, known);
    return known;
  }
}
