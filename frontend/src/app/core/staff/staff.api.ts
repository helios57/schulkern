import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  DayPart,
  GetMyStaffWeekResponse,
  ListStaffPlansResponse,
  SaveStaffDayRequest,
  SaveStaffMemberRequest,
  StaffPlanServiceDefinition,
  StaffSlot,
} from '../../../gen/schulkern/core/v1/staff_plan';
import type { PlaceChoice } from '../lists/place-filter';
import { EventStream } from '../rpc/events';
import { SETTINGS_CHANGED } from '../rpc/session.store';

/** The live event of a change of who is where; it names nobody, so the open pages read again. */
export const ONSITE_EVENT = 'schulkern.core.v1.OnsiteChanged';

/** The StaffPlanService (slice 7B.2). `changes` moves with every change of a plan, so the pages load again (live). */
@Injectable()
export class StaffApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = StaffPlanServiceDefinition;
  readonly changes = signal(0);
  /** The site and the level the table shows, kept while the office goes from it to a person and back. */
  readonly choice = signal<PlaceChoice>({ siteId: '', levelId: '' });

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of(ONSITE_EVENT).subscribe(bump),
      events?.of(SETTINGS_CHANGED).subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  plans(week: LocalDate): Promise<ListStaffPlansResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listStaffPlans, { week }));
  }

  mine(week: LocalDate): Promise<GetMyStaffWeekResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getMyStaffWeek, { week }));
  }

  async savePlan(request: {
    idempotencyKey: string;
    personId: string;
    expectedVersion: bigint;
    from: LocalDate;
    slots: StaffSlot[];
  }): Promise<void> {
    await firstValueFrom(this.transport.request(this.service, this.service.methods.saveStaffPlan, request));
  }

  /** The ID of the person. */
  async saveMember(request: SaveStaffMemberRequest): Promise<string> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.saveStaffMember, request)))
      .id;
  }

  async saveDay(request: SaveStaffDayRequest): Promise<void> {
    await firstValueFrom(this.transport.request(this.service, this.service.methods.saveStaffDay, request));
  }

  async saveAbsence(request: {
    idempotencyKey: string;
    absenceId: string;
    expectedVersion: bigint;
    personId: string;
    firstDay: LocalDate;
    lastDay: LocalDate;
    parts: DayPart[];
  }): Promise<void> {
    await firstValueFrom(this.transport.request(this.service, this.service.methods.saveStaffAbsence, request));
  }

  async removeAbsence(idempotencyKey: string, absenceId: string, expectedVersion: bigint): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.removeStaffAbsence, {
        idempotencyKey,
        absenceId,
        expectedVersion,
      }),
    );
  }
}
