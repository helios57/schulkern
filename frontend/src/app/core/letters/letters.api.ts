import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import {
  GetLetterDraftRequest,
  GetLetterDraftResponse,
  GetLetterSettingsResponse,
  GetOwnSignatureResponse,
  Letter,
  LetterServiceDefinition,
  LetterTemplate,
  ListLettersResponse,
  ListTrialChildrenResponse,
  SaveLetterRulesRequest,
  SaveLetterRulesResponse,
  SaveOwnSignatureRequest,
  TrialChild,
} from '../../../gen/schulkern/core/v1/letters';
import type { I18nKey } from '../i18n/i18n';
import { PEOPLE_EVENT } from '../people/people.api';
import { EventStream } from '../rpc/events';

export const LETTERS_EVENT = 'schulkern.core.v1.LettersChanged';

/** Whether the server refused with this code and, when it is given, this message. */
export function refused(error: unknown, code: GrpcStatus, message?: string): boolean {
  return error instanceof GrpcError && error.code === code && (message === undefined || error.message === message);
}

/** The languages of a letter and their names. */
export const LETTER_LANGUAGES: readonly { locale: string; key: I18nKey }[] = [
  { locale: 'de-CH', key: 'letters.lang.de' },
  { locale: 'fr-CH', key: 'letters.lang.fr' },
  { locale: 'it-CH', key: 'letters.lang.it' },
  { locale: 'en', key: 'letters.lang.en' },
];

/** Whom letters are about: a child of the school or one who comes for a trial. */
export interface About {
  readonly studentId: string;
  readonly trialChildId: string;
}

/** The letters of the school (LetterService, slice 9B.49). `changed` is another number after each change of letters, templates or trial children. */
@Injectable()
export class LettersApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly rpc = LetterServiceDefinition;
  private readonly moves = signal(0);
  readonly changed = this.moves.asReadonly();

  constructor() {
    const events = inject(EventStream, { optional: true });
    const moved = () => this.moves.update((n) => n + 1);
    const subscriptions = [
      events?.of(LETTERS_EVENT).subscribe(moved),
      events?.of(PEOPLE_EVENT).subscribe(moved),
      events?.snapshots.subscribe(moved),
    ];
    inject(DestroyRef).onDestroy(() => subscriptions.forEach((s) => s?.unsubscribe()));
  }

  settings(): Promise<GetLetterSettingsResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getLetterSettings, {}));
  }

  async saveTemplate(idempotencyKey: string, template: LetterTemplate): Promise<void> {
    const request = { idempotencyKey, template };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveLetterTemplate, request));
  }

  async removeTemplate(idempotencyKey: string, t: LetterTemplate): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.removeLetterTemplate, {
        idempotencyKey,
        id: t.id,
        version: t.version,
      }),
    );
  }

  /** How many trial children and letters the next night would delete: then nothing is saved until these numbers are confirmed. */
  saveRules(request: SaveLetterRulesRequest): Promise<SaveLetterRulesResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveLetterRules, request));
  }

  signature(): Promise<GetOwnSignatureResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getOwnSignature, {}));
  }

  async saveSignature(request: SaveOwnSignatureRequest): Promise<void> {
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveOwnSignature, request));
  }

  trialChildren(): Promise<ListTrialChildrenResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listTrialChildren, {}));
  }

  async saveTrialChild(idempotencyKey: string, child: TrialChild): Promise<void> {
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveTrialChild, { idempotencyKey, child }));
  }

  async removeTrialChild(idempotencyKey: string, { id, version }: TrialChild): Promise<void> {
    const request = { idempotencyKey, id, version };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.removeTrialChild, request));
  }

  draft(request: GetLetterDraftRequest): Promise<GetLetterDraftResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getLetterDraft, request));
  }

  async write(idempotencyKey: string, letter: GetLetterDraftRequest, fingerprint: string): Promise<void> {
    const request = { idempotencyKey, letter, fingerprint };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.writeLetter, request));
  }

  of(about: About): Promise<ListLettersResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listLetters, about));
  }

  /** Sends a letter; returns to how many people. */
  async send(idempotencyKey: string, id: string): Promise<number> {
    const request = { idempotencyKey, id };
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.sendLetter, request))).sent;
  }

  async remove(idempotencyKey: string, id: string): Promise<void> {
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.removeLetter, { idempotencyKey, id }));
  }

  async mine(): Promise<readonly Letter[]> {
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listMyLetters, {}))).letters;
  }

  async open(id: string): Promise<{ data: Uint8Array; contentType: string; fileName: string }> {
    const answers = await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.openLetter, { id }).pipe(toArray()),
    );
    return pdfOf(
      answers.flatMap((a) => a.file ?? []),
      'letter.pdf',
    );
  }
}

/** One PDF of the pieces the server sent; the name stands in the first one. */
export function pdfOf(pieces: readonly { data: Uint8Array; fileName: string }[], otherwise: string) {
  const data = new Uint8Array(pieces.reduce((n, p) => n + p.data.length, 0));
  let at = 0;
  for (const p of pieces) {
    data.set(p.data, at);
    at += p.data.length;
  }
  return { data, contentType: 'application/pdf', fileName: pieces[0]?.fileName ?? otherwise };
}
