import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import {
  Commune,
  CommuneRules,
  CommuneServiceDefinition,
  Confirmation,
  GetStudentCommuneResponse,
  ListCommunesResponse,
  ListConfirmationsResponse,
  OpenConfirmationsRequest,
} from '../../../gen/schulkern/core/v1/communes';
import type { I18n, I18nKey } from '../i18n/i18n';
import { PEOPLE_EVENT } from '../people/people.api';
import { EventStream } from '../rpc/events';
import { LETTERS_EVENT, pdfOf } from './letters.api';

/** The communes and the confirmations for them (CommuneService, slice 9B.50). `changed` is another number after each change of them or of the people. */
@Injectable()
export class CommunesApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly rpc = CommuneServiceDefinition;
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

  communes(): Promise<ListCommunesResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listCommunes, {}));
  }

  async save(idempotencyKey: string, commune: Commune): Promise<void> {
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveCommune, { idempotencyKey, commune }));
  }

  /** How many children belong to it: then nothing is removed until this number is confirmed. */
  async remove(idempotencyKey: string, { id, version }: Commune, confirmedChildren: number): Promise<number> {
    const request = { idempotencyKey, id, version, confirmedChildren };
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.removeCommune, request))).children;
  }

  async saveRules(idempotencyKey: string, rules: CommuneRules, version: bigint): Promise<void> {
    const request = { idempotencyKey, rules, version };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveCommuneRules, request));
  }

  of(studentId: string): Promise<GetStudentCommuneResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getStudentCommune, { studentId }));
  }

  async set(idempotencyKey: string, studentId: string, communeId: string, seenCommuneId: string): Promise<void> {
    const request = { idempotencyKey, studentId, communeId, seenCommuneId };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.setStudentCommune, request));
  }

  confirmations(): Promise<ListConfirmationsResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listConfirmations, {}));
  }

  /** Whether an email is on its way. */
  async finish(idempotencyKey: string, communeId: string, items: Confirmation[]): Promise<boolean> {
    const request = { idempotencyKey, communeId, items };
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.finishConfirmations, request)))
      .mails;
  }

  async send(idempotencyKey: string, sendingId: string, byHand: boolean): Promise<void> {
    const request = { idempotencyKey, sendingId, byHand };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.sendConfirmations, request));
  }

  async settle(idempotencyKey: string, item: Confirmation, restore: boolean): Promise<void> {
    const request = { idempotencyKey, item, restore };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.settleConfirmation, request));
  }

  async open(what: NonNullable<OpenConfirmationsRequest['what']>): Promise<ReturnType<typeof pdfOf>> {
    const request = OpenConfirmationsRequest.fromPartial({ what });
    const answers = await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.openConfirmations, request).pipe(toArray()),
    );
    return pdfOf(
      answers.flatMap((a) => a.file ?? []),
      'confirmations.pdf',
    );
  }
}

const PROBLEMS: Readonly<Record<string, I18nKey>> = {
  name: 'communes.problem.name',
  email: 'communes.problem.email',
  address: 'communes.problem.address',
  day: 'communes.problem.day',
  school_template_id: 'communes.problem.template',
  exit_template_id: 'communes.problem.template',
  student: 'communes.problem.own',
  commune: 'communes.problem.gone',
  sending: 'communes.problem.sending',
  missing: 'communes.problem.missing',
  signer: 'communes.problem.signer',
  unreadable: 'communes.problem.unreadable',
  mail_off: 'communes.problem.mailOff',
  no_email: 'communes.problem.noEmail',
  out: 'communes.problem.out',
  incomplete: 'communes.problem.incomplete',
};

/** Why something about the communes did not go. */
export function communeProblem(i18n: Pick<I18n, 't'>, error: unknown): string {
  if (!(error instanceof GrpcError)) return i18n.t('communes.failed');
  if (error.code === GrpcStatus.ABORTED) return i18n.t('communes.stale');
  if (error.code === GrpcStatus.ALREADY_EXISTS) return i18n.t('communes.problem.nameTaken');
  if (error.message.startsWith('placeholder:'))
    return i18n.t('communes.problem.placeholder', { word: `{${error.message.slice('placeholder:'.length)}}` });
  const known = PROBLEMS[error.message];
  return i18n.t(known ?? 'communes.failed');
}
