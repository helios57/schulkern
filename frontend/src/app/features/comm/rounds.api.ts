import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  BlockConferenceTimeRequest,
  ConferencePlan,
  ConferenceRound,
  ConferenceRoundServiceDefinition,
  ConferenceTime,
  ConferenceView,
  ExportConferenceRoundPdfRequest,
  ExportConferenceRoundPdfResponse,
  GetConferenceRoundResponse,
  ListConferencePlansResponse,
  ListConferenceRoundsResponse,
  PastConference,
  SaveConferenceChildRequest,
  SaveConferenceRoundResponse,
} from '../../../gen/schulkern/comm/v1/conference_rounds';
import {
  ConferenceServiceDefinition,
  EnterConferenceResponse,
  MoveConferenceResponse,
} from '../../../gen/schulkern/comm/v1/conferences';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Commands } from '../../core/rpc/attempt';
import { EventStream } from '../../core/rpc/events';

/** The rounds of conferences (ConferenceRoundService, slice 9B.40); `changes` moves with every live change. */
@Injectable()
export class RoundsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ConferenceRoundServiceDefinition;
  private readonly conferences = ConferenceServiceDefinition;
  private readonly commands = new Commands();
  private next: ConferenceView | undefined;
  private keeping = false;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of('schulkern.comm.v1.ConferenceRoundChanged').subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  rounds(view: Role): Promise<ListConferenceRoundsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listConferenceRounds, { view }));
  }

  round(roundId: string, view: Role): Promise<GetConferenceRoundResponse> {
    const request = { roundId, view };
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getConferenceRound, request));
  }

  /** Keeps what the list shows, one after the other: of several quick choices the last one is stored, whatever the network does. */
  async keep(choice: ConferenceView): Promise<void> {
    this.next = choice;
    if (this.keeping) return;
    this.keeping = true;
    try {
      while (this.next) await this.sendNext();
    } finally {
      this.keeping = false;
    }
  }

  private async sendNext(): Promise<void> {
    const choice = this.next!;
    this.next = undefined;
    try {
      await this.commands.send('saveConferenceView', { choice }, (r) =>
        this.transport.request(this.service, this.service.methods.saveConferenceView, r),
      );
    } catch (error) {
      if (!this.next) throw error;
    }
  }

  pdf(request: ExportConferenceRoundPdfRequest): Promise<ExportConferenceRoundPdfResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.exportConferenceRoundPdf, request));
  }

  async open(roundId: string, version: bigint): Promise<number> {
    const answer = await this.commands.send('openConferenceRound', { roundId, version }, (r) =>
      this.transport.request(this.service, this.service.methods.openConferenceRound, r),
    );
    return answer.invited;
  }

  /** Blocks a time; the names of the children whose conference would end, when somebody has to say yes first. */
  async block(request: Omit<BlockConferenceTimeRequest, 'idempotencyKey'>): Promise<string[]> {
    const answer = await this.commands.send('blockConferenceTime', request, (r) =>
      this.transport.request(this.service, this.service.methods.blockConferenceTime, r),
    );
    return answer.names;
  }

  async unblock(blockId: string): Promise<void> {
    await this.commands.send('unblockConferenceTime', { blockId }, (r) =>
      this.transport.request(this.service, this.service.methods.unblockConferenceTime, r),
    );
  }

  async saveChild(request: Omit<SaveConferenceChildRequest, 'idempotencyKey'>): Promise<void> {
    await this.commands.send('saveConferenceChild', request, (r) =>
      this.transport.request(this.service, this.service.methods.saveConferenceChild, r),
    );
  }

  async saveRemark(roundId: string, studentId: string, version: bigint, remark: string): Promise<void> {
    await this.commands.send('saveConferenceRemark', { roundId, studentId, version, remark }, (r) =>
      this.transport.request(this.service, this.service.methods.saveConferenceRemark, r),
    );
  }

  async decline(roundId: string, studentId: string, guardians: string[], message: string): Promise<void> {
    await this.commands.send('declineOtherDate', { roundId, studentId, guardians, message }, (r) =>
      this.transport.request(this.service, this.service.methods.declineOtherDate, r),
    );
  }

  async times(roundId: string, studentId: string): Promise<ConferenceTime[]> {
    const request = { roundId, studentId };
    const list = this.service.methods.listConferenceTimes;
    return (await firstValueFrom(this.transport.request(this.service, list, request))).times;
  }

  async past(studentId: string): Promise<PastConference[]> {
    const list = this.service.methods.listChildConferences;
    return (await firstValueFrom(this.transport.request(this.service, list, { studentId }))).conferences;
  }

  enter(
    slotId: string,
    studentId: string,
    guardians: string[],
    acceptOverlap: boolean,
  ): Promise<EnterConferenceResponse> {
    const request = { slotId, studentId, guardians, message: '', acceptOverlap };
    return this.commands.send('enterConference', request, (r) =>
      this.transport.request(this.conferences, this.conferences.methods.enterConference, r),
    );
  }

  move(bookingId: string, slotId: string, acceptOverlap: boolean): Promise<MoveConferenceResponse> {
    return this.commands.send('moveConference', { bookingId, slotId, acceptOverlap }, (r) =>
      this.transport.request(this.conferences, this.conferences.methods.moveConference, r),
    );
  }

  async cancel(bookingId: string, slotId: string, message: string): Promise<void> {
    await this.commands.send('cancelConference', { bookingId, slotId, message, removeSlot: false }, (r) =>
      this.transport.request(this.conferences, this.conferences.methods.cancelConference, r),
    );
  }

  plans(): Promise<ListConferencePlansResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listConferencePlans, {}));
  }

  async savePlan(plan: ConferencePlan): Promise<void> {
    await this.commands.send('saveConferencePlan', { plan }, (r) =>
      this.transport.request(this.service, this.service.methods.saveConferencePlan, r),
    );
  }

  async removePlan(planId: string, version: bigint): Promise<void> {
    await this.commands.send('removeConferencePlan', { planId, version }, (r) =>
      this.transport.request(this.service, this.service.methods.removeConferencePlan, r),
    );
  }

  saveRound(round: ConferenceRound): Promise<SaveConferenceRoundResponse> {
    return this.commands.send('saveConferenceRound', { round }, (r) =>
      this.transport.request(this.service, this.service.methods.saveConferenceRound, r),
    );
  }

  async removeRound(roundId: string, version: bigint): Promise<void> {
    await this.commands.send('removeConferenceRound', { roundId, version }, (r) =>
      this.transport.request(this.service, this.service.methods.removeConferenceRound, r),
    );
  }
}
