import { Injectable, Signal, inject } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import { AttendanceServiceDefinition } from '../../../gen/schulkern/safety/v1/attendance';
import {
  EndEvacuationRequest,
  EvacuationAnswer,
  GetEvacuationListsResponse,
  GetEvacuationLogResponse,
  GetEvacuationResponse,
  ListEvacuationsResponse,
  ListRunningEvacuationsResponse,
  MarkEvacuationRequest,
  MarkEvacuationResponse,
  StartEvacuationRequest,
  StartEvacuationResponse,
  TurnIntoEmergencyRequest,
} from '../../../gen/schulkern/safety/v1/evacuation';
import { Commands } from '../../core/rpc/attempt';
import { LiveApi } from '../../core/rpc/live-api';
import { SessionStore } from '../../core/rpc/session.store';
import { ONSITE_EVENT } from '../../core/staff/staff.api';
import type { AlarmPort } from './alarm-desk';

/** The live event of an alarm; it names nobody. */
export const EVACUATION_EVENT = 'schulkern.safety.v1.EvacuationChanged';

/** The assembly point (AttendanceService, slice 7B.4; board AssemblyPoint). */
@Injectable()
export class AlarmApi extends LiveApi implements AlarmPort {
  private readonly service = AttendanceServiceDefinition;
  private readonly commands = new Commands();
  readonly connected: Signal<boolean> = inject(SessionStore).connected;

  constructor() {
    super(EVACUATION_EVENT, ONSITE_EVENT);
  }

  running(): Promise<ListRunningEvacuationsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listRunningEvacuations, {}));
  }

  lists(siteId: string): Promise<GetEvacuationListsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getEvacuationLists, { siteId }));
  }

  get(evacuationId: string): Promise<GetEvacuationResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getEvacuation, { evacuationId }));
  }

  start(request: StartEvacuationRequest): Promise<StartEvacuationResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.startEvacuation, request));
  }

  async turn(request: TurnIntoEmergencyRequest): Promise<void> {
    await firstValueFrom(this.transport.request(this.service, this.service.methods.turnIntoEmergency, request));
  }

  mark(request: MarkEvacuationRequest): Promise<MarkEvacuationResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.markEvacuation, request));
  }

  async end(request: Omit<EndEvacuationRequest, 'idempotencyKey'>): Promise<void> {
    await this.commands.send('end', request, (r) =>
      this.transport.request(this.service, this.service.methods.endEvacuation, r),
    );
  }

  async answer(evacuationId: string, personId: string, answer: EvacuationAnswer): Promise<void> {
    await this.commands.send('answer', { evacuationId, personId, answer }, (r) =>
      this.transport.request(this.service, this.service.methods.answerOpenPerson, r),
    );
  }

  past(beforeId: string): Promise<ListEvacuationsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listEvacuations, { beforeId }));
  }

  log(evacuationId: string): Promise<GetEvacuationLogResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getEvacuationLog, { evacuationId }),
    );
  }
}
