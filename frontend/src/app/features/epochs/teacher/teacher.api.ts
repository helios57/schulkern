import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { StudentOption } from '../../../../gen/schulkern/epochs/v1/catalog';
import {
  GetTeacherOfferingResponse,
  GetTeacherWeekResponse,
  TeacherServiceDefinition,
} from '../../../../gen/schulkern/epochs/v1/teacher';
import { EventStream } from '../../../core/rpc/events';
import { PEOPLE_EVENT } from '../coach/coach.api';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** The live event of an offering (released offerings reach everyone, scope school). */
const OFFERING_EVENT = 'schulkern.epochs.v1.OfferingChanged';
/** The live event of a change of the Arten of a grid (scope school; slice 2D.11). */
/** A completion recorded (slice 2F.2): the to-do *Abschlüsse eintragen* counts down. */
const COMPLETION_EVENT = 'schulkern.epochs.v1.CompletionsChanged';
const TYPES_EVENT = 'schulkern.epochs.v1.OfferingTypesChanged';
/** The live event of a plan that changed (scopes: the circle, the office and every teacher). */
const PLAN_EVENT = 'schulkern.epochs.v1.PlanChanged';

/**
 * The TeacherService (slice 2C.2; boards TeacherWeek and TeacherModule): the teacher's week and one of her
 * offerings. `changes` moves with every plan, offering or settings event and every reload the stream asks
 * for, so the pages load again ("live").
 */
@Injectable()
export class TeacherApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = TeacherServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of(OFFERING_EVENT).subscribe(bump),
      events?.of(PLAN_EVENT).subscribe(bump),
      // A coach's deputy appointed, changed or removed (slice 2D.19): *Zu erledigen* follows.
      events?.of(PEOPLE_EVENT).subscribe(bump),
      events?.of(TYPES_EVENT).subscribe(bump),
      events?.of(COMPLETION_EVENT).subscribe(bump),
      events?.of(SETTINGS_CHANGED).subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  week(epochId = '', gridId = ''): Promise<GetTeacherWeekResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getTeacherWeek, { epochId, gridId }),
    );
  }

  /** *Wochenplan ansehen*: the students enrolled today whose name holds the text (name and class, slice 2D.9). */
  async findStudents(query: string): Promise<StudentOption[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.findStudents, { query }),
    );
    return answer.students;
  }

  offering(offeringId: string, withPool = false): Promise<GetTeacherOfferingResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getTeacherOffering, { offeringId, withPool }),
    );
  }
}
