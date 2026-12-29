import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  GetSpecialDayResponse,
  GetSpecialWeekResponse,
  ListSpecialDaysResponse,
  SaveSpecialOfferingResponse,
  SpecialClash,
  SpecialDay,
  SpecialDayFields,
  SpecialDayServiceDefinition,
  SpecialEnrolmentState,
  SpecialOffering,
  SpecialOfferingFields,
  SpecialParticipant,
} from '../../../../gen/schulkern/epochs/v1/special_days';
import { EventStream } from '../../../core/rpc/events';
import { SPECIAL_EVENT } from './special-slot';

/** What a command changes: a record and the version it was read with. */
export interface Versioned {
  id: string;
  rowVersion: bigint;
}

/** The special days (issue 562; REQ-CUST-ACAD-110 to -114): SpecialDayService. */
@Injectable()
export class SpecialDaysApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = SpecialDayServiceDefinition;
  /** Moves with every live change; a page reads again. */
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of(SPECIAL_EVENT).subscribe(bump),
      events?.of('schulkern.epochs.v1.CoachingAppointmentChanged').subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  private last = { what: '', key: '' };

  /** One command. The same input again after a lost answer carries the same key, so it holds once; another input is another command. */
  private async send<T>(input: object, call: (key: string) => Promise<T>): Promise<T> {
    const what = JSON.stringify(input, (_, v: unknown) => (typeof v === 'bigint' ? `${v}` : v));
    if (this.last.what !== what) this.last = { what, key: crypto.randomUUID() };
    const answer = await call(this.last.key);
    this.last = { what: '', key: '' };
    return answer;
  }

  /** The special days of an epoch, "" for the one that runs or comes next, and what the form can choose from. */
  list(epochId = ''): Promise<ListSpecialDaysResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listSpecialDays, { epochId }));
  }

  get(specialDayId: string): Promise<GetSpecialDayResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getSpecialDay, { specialDayId }));
  }

  /** The released special days of a child in an epoch; without a child those a teacher holds an offering in. */
  async weeks(epochId: string, studentId: string): Promise<GetSpecialWeekResponse> {
    const request = { epochId, studentId };
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getSpecialWeek, request));
  }

  save(day: Versioned | undefined, fields: SpecialDayFields): Promise<SpecialDay | undefined> {
    const input = { specialDayId: day?.id ?? '', rowVersion: day?.rowVersion ?? 0n, fields };
    return this.send({ save: input }, async (idempotencyKey) => {
      const { saveSpecialDay } = this.service.methods;
      return (await firstValueFrom(this.transport.request(this.service, saveSpecialDay, { idempotencyKey, ...input })))
        .day;
    });
  }

  release({ id, rowVersion }: Versioned): Promise<unknown> {
    const input = { specialDayId: id, rowVersion };
    const { releaseSpecialDay } = this.service.methods;
    return this.send({ release: input }, (idempotencyKey) =>
      firstValueFrom(this.transport.request(this.service, releaseSpecialDay, { idempotencyKey, ...input })),
    );
  }

  remove({ id, rowVersion }: Versioned): Promise<unknown> {
    const input = { specialDayId: id, rowVersion };
    const { deleteSpecialDay } = this.service.methods;
    return this.send({ remove: input }, (idempotencyKey) =>
      firstValueFrom(this.transport.request(this.service, deleteSpecialDay, { idempotencyKey, ...input })),
    );
  }

  saveOffering(
    specialDayId: string,
    offering: Versioned | undefined,
    fields: SpecialOfferingFields,
  ): Promise<SaveSpecialOfferingResponse> {
    const input = { specialDayId, offeringId: offering?.id ?? '', rowVersion: offering?.rowVersion ?? 0n, fields };
    const { saveSpecialOffering } = this.service.methods;
    return this.send({ offering: input }, (idempotencyKey) =>
      firstValueFrom(this.transport.request(this.service, saveSpecialOffering, { idempotencyKey, ...input })),
    );
  }

  releaseOffering({ id, rowVersion }: SpecialOffering): Promise<unknown> {
    const input = { offeringId: id, rowVersion };
    const { releaseSpecialOffering } = this.service.methods;
    return this.send({ releaseOffering: input }, (idempotencyKey) =>
      firstValueFrom(this.transport.request(this.service, releaseSpecialOffering, { idempotencyKey, ...input })),
    );
  }

  removeOffering({ id, rowVersion }: SpecialOffering): Promise<unknown> {
    const input = { offeringId: id, rowVersion };
    const { deleteSpecialOffering } = this.service.methods;
    return this.send({ removeOffering: input }, (idempotencyKey) =>
      firstValueFrom(this.transport.request(this.service, deleteSpecialOffering, { idempotencyKey, ...input })),
    );
  }

  async participants(offeringId: string): Promise<SpecialParticipant[]> {
    const { listSpecialParticipants } = this.service.methods;
    return (await firstValueFrom(this.transport.request(this.service, listSpecialParticipants, { offeringId })))
      .children;
  }

  enrol(offeringId: string, studentId: string, enrolled: boolean): Promise<SpecialEnrolmentState> {
    const input = { offeringId, studentId, enrolled };
    const { setSpecialEnrolment } = this.service.methods;
    return this.send({ enrol: input }, async (idempotencyKey) => {
      const request = { idempotencyKey, ...input };
      return (await firstValueFrom(this.transport.request(this.service, setSpecialEnrolment, request))).state;
    });
  }

  /** What happens to a usual offering on a day: dropped, somebody stands in, or neither, which takes back what the page shows and nothing newer. */
  cover(
    specialDayId: string,
    shown: Pick<SpecialClash, 'offeringId' | 'date' | 'dropped' | 'substituteId'>,
    { dropped = false, substituteId = '' }: { dropped?: boolean; substituteId?: string },
  ): Promise<SpecialClash[]> {
    const { offeringId, date } = shown;
    const was = { wasDropped: shown.dropped, wasSubstituteId: shown.substituteId };
    const input = { specialDayId, offeringId, date, dropped, substituteId, ...was };
    const { setOfferingCover } = this.service.methods;
    return this.send({ cover: input }, async (idempotencyKey) => {
      const request = { idempotencyKey, ...input };
      return (await firstValueFrom(this.transport.request(this.service, setOfferingCover, request))).clashes;
    });
  }
}
