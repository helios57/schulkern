import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  GetPickupListResponse,
  PickupPersonMatch,
  PickupRestriction,
  PickupServiceDefinition,
  SavePickupRestrictionRequest,
} from '../../../gen/schulkern/core/v1/pickup';
import { StepUp } from '../auth/step-up';
import { Commands } from '../rpc/attempt';
import { EventStream } from '../rpc/events';

/** The type of the live event of a change to who may collect a child (scopes office and care). */
export const PICKUP_EVENT = 'schulkern.core.v1.PickupChanged';

/** Who may collect a child, and the pickup restrictions (PickupService, slice 9B.2). `changes` moves with every change of either. */
@Injectable()
export class PickupApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = PickupServiceDefinition;
  private readonly stepUp = inject(StepUp);
  /** A repeat after a lost answer keeps its key, a corrected form gets a new one. */
  private readonly commands = new Commands();
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream);
    const bump = () => this.changes.update((n) => n + 1);
    const live = events.of(PICKUP_EVENT).subscribe(bump);
    const snapshots = events.snapshots.subscribe(bump);
    inject(DestroyRef).onDestroy(() => {
      live.unsubscribe();
      snapshots.unsubscribe();
    });
  }

  /** The restrictions of the school, or of one child. */
  async restrictions(studentId = ''): Promise<PickupRestriction[]> {
    const call = this.service.methods.listPickupRestrictions;
    return (await firstValueFrom(this.transport.request(this.service, call, { studentId }))).restrictions;
  }

  /** The accounts that may be the person with the name. */
  async similar(name: string): Promise<PickupPersonMatch[]> {
    const call = this.service.methods.findPickupPersons;
    return (await firstValueFrom(this.transport.request(this.service, call, { name }))).matches;
  }

  /** Saves a restriction; one that holds on fewer days than before asks for the second factor. */
  async save(request: Omit<SavePickupRestrictionRequest, 'idempotencyKey'>): Promise<void> {
    const call = this.service.methods.savePickupRestriction;
    await this.stepUp.run(
      () => this.commands.send('save', request, (r) => this.transport.request(this.service, call, r)),
      'family.restriction.stepUp',
    );
  }

  /** Ends a restriction: the authority lifted it, or it was recorded by mistake. */
  async end(r: PickupRestriction, mistaken: boolean, reason: string): Promise<void> {
    const request = { restrictionId: r.id, rowVersion: r.rowVersion, mistaken, reason };
    const call = this.service.methods.endPickupRestriction;
    await this.stepUp.run(
      () => this.commands.send('end', request, (x) => this.transport.request(this.service, call, x)),
      'family.restriction.stepUp',
    );
  }

  list(query: string): Promise<GetPickupListResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getPickupList, { query }));
  }
}
