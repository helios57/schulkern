import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import {
  ChildDatum,
  ConfirmFamilyFormRequest,
  ConfirmFamilyFormResponse,
  DecideFamilyFormChangeRequest,
  DecideFamilyFormChangeResponse,
  FamilyFormBlock,
  FamilyFormChanged,
  FamilyFormCheck,
  FamilyFormChangesOf,
  FamilyFormServiceDefinition,
  FamilyFormState,
  GetFamilyFormChangesResponse,
  GetFamilyFormCheckResponse,
  GetFamilyFormResponse,
  GetFamilyFormSettingsResponse,
  RemindFamilyFormsResponse,
  SaveFamilyFormAnswerRequest,
  SaveFamilyFormAnswerResponse,
  SaveFamilyFormCheckResponse,
} from '../../../gen/schulkern/core/v1/family_form';
import { pdfOf } from '../lists/lists.api';
import { PEOPLE_EVENT } from '../people/people.api';
import { EventStream } from '../rpc/events';

const FORM_EVENT = 'schulkern.core.v1.FamilyFormChanged';
/** Something that the staff reads of a child changed; it names nobody, and a teacher hears of a taken over value by it alone. */
const LISTS_EVENT = 'schulkern.core.v1.ContactListsChanged';

/** Whether the server refused with this code and, when it is given, this message. */
export function refused(error: unknown, code: GrpcStatus, message?: string): boolean {
  return error instanceof GrpcError && error.code === code && (message === undefined || error.message === message);
}

/**
 * The form of the families (FamilyFormService, slice 9B.18). `changed` holds the child whose form changed last ('' for a setting or anyone), a new object
 * for each change. Nothing of a form is kept here.
 */
@Injectable()
export class FormApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly rpc = FamilyFormServiceDefinition;
  readonly changed = signal<{ readonly studentId: string } | null>(null);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const moved = (studentId: string) => this.changed.set({ studentId });
    const subscriptions = [
      events?.of(FORM_EVENT).subscribe((e) => moved(FamilyFormChanged.decode(e.payload).studentId)),
      events?.of(PEOPLE_EVENT).subscribe(() => moved('')),
      events?.of(LISTS_EVENT).subscribe(() => moved('')),
      events?.snapshots.subscribe(() => moved('')),
    ];
    inject(DestroyRef).onDestroy(() => subscriptions.forEach((s) => s?.unsubscribe()));
  }

  settings(): Promise<GetFamilyFormSettingsResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getFamilyFormSettings, {}));
  }

  async saveLevel(
    idempotencyKey: string,
    levelId: string,
    rowVersion: bigint,
    blockIds: readonly string[],
  ): Promise<void> {
    const request = { idempotencyKey, levelId, rowVersion, blockIds: [...blockIds] };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveFamilyFormLevel, request));
  }

  async saveBlock(idempotencyKey: string, block: FamilyFormBlock): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.saveFamilyFormBlock, { idempotencyKey, block }),
    );
  }

  async removeBlock(idempotencyKey: string, blockId: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.removeFamilyFormBlock, { idempotencyKey, blockId }),
    );
  }

  async forms(): Promise<FamilyFormState[]> {
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listFamilyForms, {}))).forms;
  }

  /** `forUserId` is the guardian whose paper the office enters; '' for her own form. */
  form(studentId: string, forUserId = ''): Promise<GetFamilyFormResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getFamilyForm, { studentId, forUserId }));
  }

  /** The form as a sheet to fill in by hand. */
  async paper(studentId: string, forUserId = '') {
    const request = { studentId, forUserId };
    return pdfOf(
      await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.printFamilyForm, request).pipe(toArray())),
    );
  }

  check(): Promise<GetFamilyFormCheckResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getFamilyFormCheck, {}));
  }

  saveCheck(idempotencyKey: string, check: FamilyFormCheck, end: boolean): Promise<SaveFamilyFormCheckResponse> {
    const request = { idempotencyKey, check, end };
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveFamilyFormCheck, request));
  }

  remind(idempotencyKey: string, studentIds: readonly string[]): Promise<RemindFamilyFormsResponse> {
    const request = { idempotencyKey, studentIds: [...studentIds] };
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.remindFamilyForms, request));
  }

  answer(request: SaveFamilyFormAnswerRequest): Promise<SaveFamilyFormAnswerResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveFamilyFormAnswer, request));
  }

  confirm(request: ConfirmFamilyFormRequest): Promise<ConfirmFamilyFormResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.confirmFamilyForm, request));
  }

  async waiting(): Promise<FamilyFormChangesOf[]> {
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listFamilyFormChanges, {})))
      .children;
  }

  changesOf(studentId: string): Promise<GetFamilyFormChangesResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getFamilyFormChanges, { studentId }));
  }

  decide(request: DecideFamilyFormChangeRequest): Promise<DecideFamilyFormChangeResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.decideFamilyFormChange, request));
  }

  async data(studentId: string): Promise<ChildDatum[]> {
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getChildData, { studentId }))).data;
  }
}
