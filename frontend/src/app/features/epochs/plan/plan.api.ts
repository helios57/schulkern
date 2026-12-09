import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  EnrolResponse,
  GetOfferingInfoResponse,
  GetPlanResponse,
  GetWeekGridResponse,
  PlanServiceDefinition,
  SetAlternativeResponse,
  ConvertTrialResponse,
  SearchOfferingsRequest,
  SearchOfferingsResponse,
  WithdrawResponse,
} from '../../../../gen/schulkern/epochs/v1/plans';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** The live event of an offering (released offerings reach everyone, scope school). */
const OFFERING_EVENT = 'schulkern.epochs.v1.OfferingChanged';

/**
 * The PlanService (slice 2B.1): the week grid, the plan and the picks of a student. `changes` moves
 * with every OfferingChanged event, every change of the school settings (a time window) and every reload
 * the stream asks for, so the planner loads the grid again ("live").
 */
@Injectable()
export class PlanApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = PlanServiceDefinition;
  readonly changes = signal(0);
  /** The query of the last search list, so the way back from the planner keeps the filters. */
  lastSearch: Record<string, string> = {};
  /** The offering whose page was opened from the search list: the way back scrolls to its card (UJ-15.S26). */
  lastCard = '';

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const live = events?.of(OFFERING_EVENT).subscribe(bump);
    const settings = events?.of(SETTINGS_CHANGED).subscribe(bump);
    const snapshots = events?.snapshots.subscribe(bump);
    inject(DestroyRef).onDestroy(() => {
      live?.unsubscribe();
      settings?.unsubscribe();
      snapshots?.unsubscribe();
    });
  }

  /** The grid of an epoch; without one the epoch to plan. */
  grid(epochId = ''): Promise<GetWeekGridResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getWeekGrid, { studentId: '', epochId }),
    );
  }

  plan(epochId: string): Promise<GetPlanResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getPlan, { studentId: '', epochId }),
    );
  }

  search(request: Partial<SearchOfferingsRequest>): Promise<SearchOfferingsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.searchOfferings, {
        studentId: '',
        epochId: '',
        query: '',
        subject: '',
        weekday: 0,
        noFixedTime: false,
        kind: 0,
        onlyFreeWindows: false,
        onlyWithPlaces: false,
        ...request,
      }),
    );
  }

  offeringInfo(offeringId: string): Promise<GetOfferingInfoResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getOfferingInfo, { studentId: '', offeringId }),
    );
  }

  enrol(
    idempotencyKey: string,
    offeringId: string,
    replaceEnrolmentId: string,
    studentNote = '',
    alternativeOfferingId = '',
    trial = false,
  ): Promise<EnrolResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.enrol, {
        idempotencyKey,
        studentId: '',
        offeringId,
        replaceEnrolmentId,
        studentNote,
        alternativeOfferingId,
        trial,
      }),
    );
  }

  /** *Regulär einschreiben*: turns the trial into a regular enrolment (the normal rules apply). */
  convertTrial(idempotencyKey: string, enrolmentId: string, alternativeOfferingId = ''): Promise<ConvertTrialResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.convertTrial, {
        idempotencyKey,
        studentId: '',
        enrolmentId,
        alternativeOfferingId,
      }),
    );
  }

  /** Names, changes or clears (empty) the alternative of a REQUESTED enrolment. */
  setAlternative(
    idempotencyKey: string,
    enrolmentId: string,
    alternativeOfferingId: string,
  ): Promise<SetAlternativeResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.setAlternative, {
        idempotencyKey,
        studentId: '',
        enrolmentId,
        alternativeOfferingId,
      }),
    );
  }

  withdraw(idempotencyKey: string, enrolmentId: string): Promise<WithdrawResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.withdraw, {
        idempotencyKey,
        studentId: '',
        enrolmentId,
      }),
    );
  }
}
