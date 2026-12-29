import { Injectable } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import type { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import type { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import { SpecialDayServiceDefinition } from '../../../../gen/schulkern/epochs/v1/special_days';
import {
  GetTeamDayRequest,
  GetTeamDayResponse,
  SaveTeamMeetingRequest,
  SaveTeamNoteRequest,
  TeamDayServiceDefinition,
  TeamTime,
  TeamWarning,
} from '../../../../gen/schulkern/epochs/v1/teamday';
import { ONSITE_EVENT } from '../../../core/staff/staff.api';
import { Commands } from '../../../core/rpc/attempt';
import { LiveApi } from '../../../core/rpc/live-api';

const EVENTS = [
  ONSITE_EVENT,
  'schulkern.epochs.v1.TeamDayChanged',
  'schulkern.epochs.v1.SpecialDaysChanged',
  'schulkern.epochs.v1.OfferingChanged',
  'schulkern.epochs.v1.CoachingAppointmentChanged',
  'schulkern.core.v1.SchoolDatesChanged',
];

/**
 * The team of a day (TeamDayService, issue 565). What answers with warnings has stored nothing yet and goes out again with `anyway`. The same click after a lost
 * answer goes out under the same key, so a meeting is entered once.
 */
@Injectable()
export class TeamDayApi extends LiveApi {
  private readonly service = TeamDayServiceDefinition;
  private readonly commands = new Commands();

  constructor() {
    super(...EVENTS);
  }

  day(q: GetTeamDayRequest): Promise<GetTeamDayResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getTeamDay, q));
  }

  async pdf(day: GetTeamDayRequest): Promise<ExportFile> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.getTeamDayPdf, { day })))
      .file!;
  }

  async substitute(
    date: LocalDate,
    dutyId: string,
    replacedId: string,
    personId: string,
    seen: string,
    anyway: boolean,
  ): Promise<TeamWarning[]> {
    const request = { date, dutyId, replacedId, personId, seen, anyway };
    const send = (r: typeof request & { idempotencyKey: string }) =>
      this.transport.request(this.service, this.service.methods.saveSubstitute, r);
    return (await this.commands.send('substitute', request, send)).warnings;
  }

  /** A lesson that is still dropped takes place after all; the special day behind it may be gone. */
  async takeBack(date: LocalDate, offeringId: string): Promise<void> {
    const request = {
      specialDayId: '',
      offeringId,
      date,
      dropped: false,
      substituteId: '',
      wasDropped: true,
      wasSubstituteId: '',
    };
    await this.commands.send('takeBack', request, (r) =>
      this.transport.request(SpecialDayServiceDefinition, SpecialDayServiceDefinition.methods.setOfferingCover, r),
    );
  }

  async away(personId: string, date: LocalDate, wholeDay: boolean, times: TeamTime[], seen: string): Promise<void> {
    await this.commands.send('away', { personId, date, wholeDay, times, seen }, (r) =>
      this.transport.request(this.service, this.service.methods.setTeamAway, r),
    );
  }

  async meeting(m: Omit<SaveTeamMeetingRequest, 'idempotencyKey'>): Promise<TeamWarning[]> {
    const send = (r: SaveTeamMeetingRequest) =>
      this.transport.request(this.service, this.service.methods.saveTeamMeeting, r);
    return (await this.commands.send('meeting', m, send)).warnings;
  }

  async removeMeeting(meetingId: string, expectedVersion: bigint): Promise<void> {
    await this.commands.send('remove', { meetingId, expectedVersion }, (r) =>
      this.transport.request(this.service, this.service.methods.removeTeamMeeting, r),
    );
  }

  async note(n: Omit<SaveTeamNoteRequest, 'idempotencyKey'>): Promise<void> {
    await this.commands.send('note', n, (r) =>
      this.transport.request(this.service, this.service.methods.saveTeamNote, r),
    );
  }
}
