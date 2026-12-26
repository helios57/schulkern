import { Injectable, Signal, inject } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import {
  FinishRollCallRequest,
  GetAttendanceOverviewResponse,
  GetRollCallChildResponse,
  GetRollCallsRequest,
  GetRollCallsResponse,
  MarkRollCallRequest,
  MarkRollCallResponse,
  RollCallServiceDefinition,
  RollCallSettings,
} from '../../../gen/schulkern/safety/v1/roll_call';
import { StepUp } from '../../core/auth/step-up';
import { Commands } from '../../core/rpc/attempt';
import { LiveApi } from '../../core/rpc/live-api';
import { SETTINGS_CHANGED, SessionStore } from '../../core/rpc/session.store';
import { ONSITE_EVENT } from '../../core/staff/staff.api';
import { MISSING_EVENT } from './missing.api';
import type { RollPort } from './roll-desk';

/** The live event of a check-in list; it names nobody. */
export const ROLL_EVENT = 'schulkern.safety.v1.RollCallChanged';

/** The check-in of a half-day (RollCallService, slices 7A.1 to 7A.3; boards RollCall, AttendanceOverview, SettingsDaily). */
@Injectable()
export class RollApi extends LiveApi implements RollPort {
  private readonly service = RollCallServiceDefinition;
  private readonly commands = new Commands();
  private readonly stepUp = inject(StepUp);
  readonly connected: Signal<boolean> = inject(SessionStore).connected;

  constructor() {
    super(ROLL_EVENT, MISSING_EVENT, ONSITE_EVENT, SETTINGS_CHANGED);
  }

  lists(request: GetRollCallsRequest): Promise<GetRollCallsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getRollCalls, request));
  }

  mark(request: MarkRollCallRequest): Promise<MarkRollCallResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.markRollCall, request));
  }

  async finish(request: Omit<FinishRollCallRequest, 'idempotencyKey'>): Promise<void> {
    await this.commands.send('finish', request, (r) =>
      this.transport.request(this.service, this.service.methods.finishRollCall, r),
    );
  }

  /** Whom to call about a child; with openInfo the important information too, after the second factor. */
  child(studentId: string, openInfo = false): Promise<GetRollCallChildResponse> {
    const ask = () =>
      firstValueFrom(
        this.transport.request(this.service, this.service.methods.getRollCallChild, { studentId, openInfo }),
      );
    return openInfo ? this.stepUp.run(ask, 'roll.child.info') : ask();
  }

  overview(classId: string): Promise<GetAttendanceOverviewResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getAttendanceOverview, { classId }),
    );
  }

  async file(): Promise<{ data: Uint8Array; contentType: string; fileName: string }> {
    const { data, fileName } = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.exportAttendanceOverview, {}),
    );
    return { data, fileName, contentType: 'text/csv' };
  }

  async settings(): Promise<RollCallSettings> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.getRollCallSettings, {})))
      .settings!;
  }

  async saveSettings(idempotencyKey: string, settings: RollCallSettings): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveRollCallSettings, { idempotencyKey, settings }),
    );
  }
}
