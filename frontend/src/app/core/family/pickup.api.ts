import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { GetPickupListResponse, PickupServiceDefinition } from '../../../gen/schulkern/core/v1/pickup';
import { Commands } from '../rpc/attempt';
import { EventStream } from '../rpc/events';

/** The type of the live event of a change to who may collect a child (scopes office and care). */
export const PICKUP_EVENT = 'schulkern.core.v1.PickupChanged';

/** Who may collect a child, and whom she is not handed over to (PickupService). `changes` moves with every change of either. */
@Injectable()
export class PickupApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = PickupServiceDefinition;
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

  /** Notes whom a child is not handed over to: a guardian of hers, or a name. */
  async add(note: { studentId: string; guardianId: string; personName: string }): Promise<void> {
    const call = this.service.methods.addNoHandover;
    await this.commands.send('add', note, (r) => this.transport.request(this.service, call, r));
  }

  async remove(id: string): Promise<void> {
    const call = this.service.methods.removeNoHandover;
    await this.commands.send('remove', { id }, (r) => this.transport.request(this.service, call, r));
  }

  list(query: string): Promise<GetPickupListResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getPickupList, { query }));
  }
}
