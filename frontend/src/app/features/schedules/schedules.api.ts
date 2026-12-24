import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { FamilyServiceDefinition, MyChild } from '../../../gen/schulkern/core/v1/family';
import {
  GetScheduleResponse,
  ListScheduleRequestsResponse,
  SaveScheduleSettingsRequest,
  SaveScheduleSettingsResponse,
  SchedulePreview,
  ScheduleRequest,
  ScheduleServiceDefinition,
  ScheduleSettings,
} from '../../../gen/schulkern/schedules/v1/schedules';
import { EventStream, HALF_DAYS_EVENT } from '../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../core/rpc/session.store';
import { CHILDREN_EVENT } from '../../core/shell/children-event';

/** The live event of a change of the school's rules for half-days (scope school). */
const RULES_EVENT = 'schulkern.schedules.v1.ScheduleSettingsChanged';

/**
 * The ScheduleService (milestone 5B): the timetable of a child, the requests and the rules of the school. `changes` moves with
 * every request, changed timetable or rule and with every reload the stream asks for, so the pages load again (live).
 */
@Injectable()
export class SchedulesApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ScheduleServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of(HALF_DAYS_EVENT).subscribe(bump),
      events?.of(RULES_EVENT).subscribe(bump),
      events?.of(SETTINGS_CHANGED).subscribe(bump),
      // A guardian's rights or links changed: the page follows at once (slice 9B.2, UJ-10.S3).
      events?.of(CHILDREN_EVENT).subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** The children of a guardian, for the switch between them. */
  async children(): Promise<MyChild[]> {
    const family = FamilyServiceDefinition;
    return (await firstValueFrom(this.transport.request(family, family.methods.listMyChildren, {}))).children;
  }

  schedule(studentId: string): Promise<GetScheduleResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getSchedule, { studentId }));
  }

  async preview(
    studentId: string,
    week: { halfDays: string; addedMiddays?: string },
    effectiveFrom: LocalDate | undefined,
  ): Promise<SchedulePreview | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.previewScheduleChange, {
        studentId,
        ...week,
        effectiveFrom,
      }),
    );
    return answer.preview;
  }

  async request(change: {
    idempotencyKey: string;
    studentId: string;
    halfDays: string;
    addedMiddays?: string;
    effectiveFrom: LocalDate | undefined;
    reason: string;
  }): Promise<ScheduleRequest | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.requestScheduleChange, change),
    );
    return answer.request;
  }

  requests(): Promise<ListScheduleRequestsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listScheduleRequests, {}));
  }

  async approve(
    idempotencyKey: string,
    requestId: string,
    scheduleVersion: bigint,
    overrideReason: string,
  ): Promise<ScheduleRequest | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.approveScheduleChange, {
        idempotencyKey,
        requestId,
        scheduleVersion,
        overrideReason,
      }),
    );
    return answer.request;
  }

  async reject(idempotencyKey: string, requestId: string, reason: string): Promise<ScheduleRequest | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.rejectScheduleChange, {
        idempotencyKey,
        requestId,
        reason,
      }),
    );
    return answer.request;
  }

  async withdraw(idempotencyKey: string, requestId: string): Promise<ScheduleRequest | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.withdrawScheduleChange, { idempotencyKey, requestId }),
    );
    return answer.request;
  }

  async settings(): Promise<ScheduleSettings | undefined> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.getScheduleSettings, {})))
      .settings;
  }

  saveSettings(request: SaveScheduleSettingsRequest): Promise<SaveScheduleSettingsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.saveScheduleSettings, request));
  }
}
