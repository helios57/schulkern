import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import {
  CorrectDocumentRequest,
  DocumentKind,
  DocumentServiceDefinition,
  DocumentStateKind,
  DocumentStatePerson,
  DocumentsChanged,
  ExportDocumentStatesRequest,
  GetDocumentSettingsResponse,
  ListMyDocumentsResponse,
  DocumentPiece,
  PersonDocuments,
  SaveDocumentKindResponse,
  SetDocumentMarkRequest,
} from '../../../gen/schulkern/core/v1/documents';
import { ContactListServiceDefinition, ListHead, ListKind } from '../../../gen/schulkern/core/v1/lists';
import { AuthError } from '../auth/auth.service';
import type { PlaceChoice } from '../lists/place-filter';
import { PageOwner } from '../page-owner';
import { PEOPLE_EVENT } from '../people/people.api';
import { EventStream } from '../rpc/events';

const DOCUMENTS_EVENT = 'schulkern.core.v1.DocumentsChanged';
const PATH = '/api/documents';

/** The largest file, as the server takes it. */
export const MAX_DOCUMENT_BYTES = 20 << 20;

const PROBLEMS = ['type', 'size', 'too_many', 'day'] as const;

/** Why the server refused a file: the type, the size, too many, the day, or anything else. */
export type DocumentProblem = (typeof PROBLEMS)[number] | 'other';

export class DocumentRefused extends Error {
  constructor(readonly problem: DocumentProblem) {
    super(problem);
  }
}

/** Whether the server refused with this code and, when it is given, this message. */
export function refused(error: unknown, code: GrpcStatus, message?: string): boolean {
  return error instanceof GrpcError && error.code === code && (message === undefined || error.message === message);
}

/** A file that the browser saves. */
export interface OpenedFile {
  readonly data: Uint8Array;
  readonly contentType: string;
  readonly fileName: string;
}

/** Whose documents: a child's, or those of a member of the team. */
export interface Owner {
  readonly studentId: string;
  readonly userId: string;
}

/** The list of the office as it was read. */
export interface DocumentStates {
  readonly head: ListHead;
  readonly kinds: readonly DocumentStateKind[];
  readonly people: readonly DocumentStatePerson[];
}

/** What a file is sent with; the days as "2027-01-11", empty for none. */
export interface SentDocument extends Owner {
  readonly kindId: string;
  readonly day: string;
  readonly until: string;
}

/**
 * The documents of the school (DocumentService, slices 9B.47 and 9B.48). `changed` counts what happened to somebody's documents, so two
 * changes that arrive together are both seen. No file is kept here.
 */
@Injectable()
export class DocumentsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly owner = inject(PageOwner);
  private readonly rpc = DocumentServiceDefinition;
  private readonly moves = signal<Readonly<Record<string, number>>>({});

  constructor() {
    const events = inject(EventStream, { optional: true });
    const moved = (id: string) => this.moves.update((all) => ({ ...all, [id]: (all[id] ?? 0) + 1 }));
    const subscriptions = [
      events?.of(DOCUMENTS_EVENT).subscribe((e) => moved(idOf(DocumentsChanged.decode(e.payload)))),
      events?.of(PEOPLE_EVENT).subscribe(() => moved('')),
      events?.snapshots.subscribe(() => moved('')),
    ];
    inject(DestroyRef).onDestroy(() => subscriptions.forEach((s) => s?.unsubscribe()));
  }

  /** Another number after each change about this person or about everybody ('' in the event: a setting); without a person after every change. */
  changed(id?: string): number {
    const all = this.moves();
    if (id === undefined) return Object.values(all).reduce((n, x) => n + x, 0);
    return (all[id] ?? 0) + (all[''] ?? 0);
  }

  settings(): Promise<GetDocumentSettingsResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getDocumentSettings, {}));
  }

  /** The kind, or how many documents the next night would delete: then nothing is saved until that number is confirmed. */
  saveKind(
    idempotencyKey: string,
    kind: DocumentKind,
    removeLetterFile: boolean,
    confirmedDeletions: number,
  ): Promise<SaveDocumentKindResponse> {
    const request = { idempotencyKey, kind, removeLetterFile, confirmedDeletions };
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveDocumentKind, request));
  }

  async removeKind(idempotencyKey: string, kindId: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.removeDocumentKind, { idempotencyKey, kindId }),
    );
  }

  mine(): Promise<ListMyDocumentsResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listMyDocuments, {}));
  }

  async of(owner: Owner): Promise<PersonDocuments> {
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getDocuments, owner))).documents!;
  }

  /** What the card on the page of a person shows; nothing for whoever may not read. */
  async card(owner: Owner): Promise<PersonDocuments | undefined> {
    const request = { ...owner, card: true };
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getDocuments, request))).documents;
  }

  async states(team: boolean): Promise<DocumentStates> {
    const pieces = await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.listDocumentStates, { team }).pipe(toArray()),
    );
    return {
      head: ListHead.fromPartial(pieces[0]?.head ?? {}),
      kinds: pieces[0]?.kinds ?? [],
      people: pieces.flatMap((p) => p.people),
    };
  }

  async print(request: ExportDocumentStatesRequest): Promise<OpenedFile> {
    const file = await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.exportDocumentStates, request));
    return { data: file.pdf, contentType: 'application/pdf', fileName: file.fileName };
  }

  /** Sends the letter of a kind; returns to how many. */
  async sendLetter(idempotencyKey: string, kindId: string): Promise<number> {
    const request = { idempotencyKey, kindId };
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.sendDocumentLetter, request)))
      .people;
  }

  async open(owner: Owner, documentId: string): Promise<OpenedFile> {
    return whole(
      await firstValueFrom(
        this.transport.request(this.rpc, this.rpc.methods.openDocument, { ...owner, documentId }).pipe(toArray()),
      ),
    );
  }

  async openLetter(kindId: string): Promise<OpenedFile> {
    return whole(
      await firstValueFrom(
        this.transport.request(this.rpc, this.rpc.methods.openDocumentLetter, { kindId }).pipe(toArray()),
      ),
    );
  }

  async check(idempotencyKey: string, owner: Owner, documentId: string): Promise<void> {
    const request = { idempotencyKey, ...owner, documentId };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.checkDocument, request));
  }

  async sendBack(idempotencyKey: string, owner: Owner, documentId: string, remark: string): Promise<void> {
    const request = { idempotencyKey, ...owner, documentId, remark };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.returnDocument, request));
  }

  async remove(idempotencyKey: string, owner: Owner, documentId: string): Promise<void> {
    const request = { idempotencyKey, ...owner, documentId };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.deleteDocument, request));
  }

  async settle(idempotencyKey: string, owner: Owner, documentId: string, restore: boolean): Promise<void> {
    const request = { idempotencyKey, ...owner, documentId, restore };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.settleDeletedDocument, request));
  }

  async correct(request: CorrectDocumentRequest): Promise<void> {
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.correctDocument, request));
  }

  async mark(request: SetDocumentMarkRequest): Promise<void> {
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.setDocumentMark, request));
  }

  /** Sends a document. Its name travels in a header, so it stands in no address. */
  send(to: SentDocument, file: File): Promise<void> {
    const query = new URLSearchParams({
      ...(to.userId ? { user: to.userId } : { student: to.studentId }),
      kind: to.kindId,
    });
    if (to.day) query.set('day', to.day);
    if (to.until) query.set('until', to.until);
    return this.post(`${PATH}?${query}`, file);
  }

  /** Sends the file of the letter of a kind. */
  sendLetterFile(kindId: string, file: File): Promise<void> {
    return this.post(`${PATH}/letter?${new URLSearchParams({ kind: kindId })}`, file);
  }

  private async post(address: string, file: File): Promise<void> {
    if (file.size > MAX_DOCUMENT_BYTES) throw new DocumentRefused('size');
    const send = () =>
      this.owner.fetch(address, {
        method: 'POST',
        body: file,
        headers: { 'X-File-Name': encodeURIComponent(file.name) },
      });
    let answer = await send();
    // The page has been open a while: a session cookie that has run out is renewed once.
    if (answer.status === 401 && (await this.owner.fetch('/auth/refresh', { method: 'POST' })).ok)
      answer = await send();
    if (answer.ok) return;
    const { error } = (await answer.json().catch(() => ({}))) as { error?: string };
    if (error === 'step_up_required')
      throw new AuthError('STEP_UP_REQUIRED', 'A document needs the second factor again');
    throw new DocumentRefused(PROBLEMS.find((p) => p === error) ?? 'other');
  }

  /** Keeps the choice of the site and the level for this person and the list. */
  async choose(choice: PlaceChoice): Promise<void> {
    const lists = ContactListServiceDefinition;
    await firstValueFrom(
      this.transport.request(lists, lists.methods.setListScope, {
        idempotencyKey: crypto.randomUUID(),
        list: ListKind.LIST_KIND_DOCUMENTS,
        ...choice,
      }),
    );
  }
}

/** The one ID of whoever it is. */
export const idOf = (owner: Owner): string => owner.userId || owner.studentId;

function whole(answers: readonly { piece?: DocumentPiece }[]): OpenedFile {
  const pieces = answers.flatMap((a) => a.piece ?? []);
  const data = new Uint8Array(pieces.reduce((n, p) => n + p.data.length, 0));
  let at = 0;
  for (const p of pieces) {
    data.set(p.data, at);
    at += p.data.length;
  }
  return { data, contentType: pieces[0]?.contentType ?? '', fileName: pieces[0]?.fileName ?? '' };
}
