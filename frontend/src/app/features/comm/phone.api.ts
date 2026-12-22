import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  GetPhoneListResponse,
  GetPhoneShareResponse,
  PhoneShareChild,
  PhoneListServiceDefinition,
} from '../../../gen/schulkern/comm/v1/phone_list';
import { Phone, PhoneKind } from '../../../gen/schulkern/core/v1/people';
import { Commands } from '../../core/rpc/attempt';
import { EventStream } from '../../core/rpc/events';
import { CHILDREN_EVENT } from '../../core/shell/my-children';

/** The live events that change a list: a number shared or withdrawn, the school's switch, and the children and rights of the guardian. */
const EVENTS = ['schulkern.comm.v1.PhoneListChanged', 'schulkern.comm.v1.CommSettingsChanged', CHILDREN_EVENT];

/** The phone lists of the classes (PhoneListService, slice 8A.10); `changes` moves with every live change. */
@Injectable()
export class PhoneApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = PhoneListServiceDefinition;
  private readonly commands = new Commands();
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((type) => events?.of(type).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  list(classId: string): Promise<GetPhoneListResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getPhoneList, { classId }));
  }

  share(): Promise<GetPhoneShareResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getPhoneShare, {}));
  }

  /**
   * Shares a number with the class of a child: the one she saw, with the version of the text she read; without a number it withdraws. The
   * answer says nothing: what holds is read again.
   */
  async set(child: PhoneShareChild, phone: Phone | undefined, textVersion: number): Promise<void> {
    await this.commands.send(
      'setPhoneShare',
      {
        studentId: child.studentId,
        kind: phone?.kind ?? PhoneKind.PHONE_KIND_UNSPECIFIED,
        number: phone?.number ?? '',
        textVersion,
      },
      (r) => this.transport.request(this.service, this.service.methods.setPhoneShare, r),
      child.number,
    );
  }
}
