import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import { ContactListServiceDefinition, ListHead, ListKind } from '../../../gen/schulkern/core/v1/lists';
import {
  DiagnosisChanged,
  DiagnosisRow,
  DiagnosisServiceDefinition,
  GetDiagnosisResponse,
  GetDiagnosisSettingsResponse,
  PrintDiagnosesRequest,
  SaveDiagnosisRequest,
  SaveDiagnosisResponse,
  SaveDiagnosisSettingsRequest,
} from '../../../gen/schulkern/health/v1/diagnoses';
import { AuthError } from '../../core/auth/auth.service';
import { LISTS_EVENT, pdfOf } from '../../core/lists/lists.api';
import type { PlaceChoice } from '../../core/lists/place-filter';
import { PageOwner } from '../../core/page-owner';
import { PEOPLE_EVENT } from '../../core/people/people.api';
import { EventStream } from '../../core/rpc/events';

const DIAGNOSIS_EVENT = 'schulkern.health.v1.DiagnosisChanged';
const PATH = '/api/health/documents';

/** The largest file, as the server takes it. */
export const MAX_DOCUMENT_BYTES = 20 << 20;

/** Why the server refused a document: the type, the size, too many of the child, or anything else. */
export type DocumentProblem = 'type' | 'size' | 'too_many' | 'other';

export class DocumentRefused extends Error {
  constructor(readonly problem: DocumentProblem) {
    super(problem);
  }
}

/** The children with a diagnosis as they were read. */
export interface DiagnosisList {
  readonly head: ListHead;
  readonly children: readonly DiagnosisRow[];
  /** The caller's own children about whom she reads nothing here. */
  readonly without: readonly string[];
}

/**
 * The diagnoses of the children with their documents (DiagnosisService, slice 9B.17). `changes` moves with everything the list shows, `child` holds the
 * child that changed last ('' for anyone), a new object for each change. No text and no file is kept here.
 */
@Injectable()
export class DiagnosesApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly owner = inject(PageOwner);
  private readonly rpc = DiagnosisServiceDefinition;
  readonly changes = signal(0);
  readonly child = signal<{ readonly studentId: string } | null>(null);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const moved = (studentId: string) => {
      this.child.set({ studentId });
      this.changes.update((n) => n + 1);
    };
    const subscriptions = [
      events?.of(DIAGNOSIS_EVENT).subscribe((e) => moved(DiagnosisChanged.decode(e.payload).studentId)),
      events?.of(PEOPLE_EVENT).subscribe(() => moved('')),
      events?.of(LISTS_EVENT).subscribe(() => moved('')),
      events?.snapshots.subscribe(() => moved('')),
    ];
    inject(DestroyRef).onDestroy(() => subscriptions.forEach((s) => s?.unsubscribe()));
  }

  get(studentId: string): Promise<GetDiagnosisResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getDiagnosis, { studentId }));
  }

  save(request: SaveDiagnosisRequest): Promise<SaveDiagnosisResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveDiagnosis, request));
  }

  async agree(idempotencyKey: string, studentId: string, agree: boolean): Promise<void> {
    const request = { idempotencyKey, studentId, agree };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.setDiagnosisConsent, request));
  }

  async check(idempotencyKey: string, studentId: string, documentId: string): Promise<void> {
    const request = { idempotencyKey, studentId, documentId };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.checkDiagnosisDocument, request));
  }

  async remove(idempotencyKey: string, studentId: string, documentId: string): Promise<void> {
    const request = { idempotencyKey, studentId, documentId };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.deleteDiagnosisDocument, request));
  }

  /** The document, opened by the server for this one look. */
  async open(
    studentId: string,
    documentId: string,
  ): Promise<{ data: Uint8Array; contentType: string; fileName: string }> {
    const pieces = await firstValueFrom(
      this.transport
        .request(this.rpc, this.rpc.methods.openDiagnosisDocument, { studentId, documentId })
        .pipe(toArray()),
    );
    return { ...pdfOf(pieces), contentType: pieces[0]?.contentType ?? '' };
  }

  /** Sends a document. Its name travels in a header, so it stands in no address. */
  async upload(studentId: string, file: File): Promise<void> {
    if (file.size > MAX_DOCUMENT_BYTES) throw new DocumentRefused('size');
    const send = () =>
      this.owner.fetch(`${PATH}?student=${encodeURIComponent(studentId)}`, {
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
    throw new DocumentRefused(error === 'type' || error === 'size' || error === 'too_many' ? error : 'other');
  }

  async list(): Promise<DiagnosisList> {
    const pieces = await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.listDiagnoses, {}).pipe(toArray()),
    );
    return {
      head: ListHead.fromPartial(pieces[0]?.head ?? {}),
      children: pieces.flatMap((p) => p.children),
      without: pieces[0]?.without ?? [],
    };
  }

  async print(request: PrintDiagnosesRequest) {
    const pieces = await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.printDiagnoses, request).pipe(toArray()),
    );
    return pdfOf(pieces.map((p) => p.file!));
  }

  settings(): Promise<GetDiagnosisSettingsResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getDiagnosisSettings, {}));
  }

  async saveSettings(request: SaveDiagnosisSettingsRequest): Promise<Date | undefined> {
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveDiagnosisSettings, request)))
      .savedAt;
  }

  /** Keeps the choice of the site and the level for this person and this list. */
  async choose(choice: PlaceChoice): Promise<void> {
    const lists = ContactListServiceDefinition;
    await firstValueFrom(
      this.transport.request(lists, lists.methods.setListScope, {
        idempotencyKey: crypto.randomUUID(),
        list: ListKind.LIST_KIND_DIAGNOSES,
        ...choice,
      }),
    );
  }
}
