import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { Role } from '../../../gen/schulkern/core/v1/session';
import {
  GetYearPartResponse,
  SaveYearPartRequest,
  SaveYearPartResponse,
  YearPart,
  YearPartLine,
  YearPartServiceDefinition,
} from '../../../gen/schulkern/core/v1/year_parts';
import { Commands } from '../rpc/attempt';
import { EventStream } from '../rpc/events';

const EVENTS = [
  'schulkern.core.v1.YearPartChanged',
  'schulkern.core.v1.SchoolDatesChanged',
  'schulkern.core.v1.YearPreparationChanged',
];

/** The view of a person with several roles, which the client fills in where it matters (core/rpc/view.ts). */
const view = Role.ROLE_UNSPECIFIED;

/** A part of the next school year that the team reads early (YearPartService): the dates, or the one that is set. `changes` moves when something about it changed. */
@Injectable()
export class YearPartApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly rpc = YearPartServiceDefinition;
  private readonly commands = new Commands();
  readonly changes = signal(0);
  part = YearPart.YEAR_PART_DATES;

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((type) => events?.of(type).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  get(yearId: string): Promise<GetYearPartResponse> {
    return firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.getYearPart, { yearId, part: this.part, view }),
    );
  }

  save(request: Omit<SaveYearPartRequest, 'idempotencyKey' | 'part'>): Promise<SaveYearPartResponse> {
    return this.commands.send('save', { ...request, part: this.part }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.saveYearPart, r),
    );
  }

  async withdraw(yearId: string, rowVersion: bigint): Promise<number> {
    const answer = await this.commands.send('withdraw', { yearId, part: this.part, rowVersion }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.withdrawYearPart, r),
    );
    return answer.told;
  }

  async send(yearId: string, message: string, lines: YearPartLine[]): Promise<number> {
    const answer = await this.commands.send('send', { yearId, part: this.part, message, lines }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.sendYearPartNews, r),
    );
    return answer.told;
  }

  async confirm(yearId: string, round: number): Promise<void> {
    await this.commands.send('confirm', { yearId, part: this.part, round, view }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.confirmYearPart, r),
    );
  }

  async write(yearId: string, entryId: string, text: string): Promise<void> {
    await this.commands.send('write', { yearId, part: this.part, entryId, text, view }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.addYearPartFeedback, r),
    );
  }

  async settle(id: string, settled: boolean): Promise<void> {
    await this.commands.send('settle', { id, settled }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.settleYearPartFeedback, r),
    );
  }
}
