import { Injectable } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  AssignChoreRequest,
  AssignChoreResponse,
  Chore,
  ChoreClass,
  ChorePaper,
  ChoreRules,
  ChoreServiceDefinition,
  ChoreState,
  ChoreStudent,
  GetChorePlanResponse,
  GetClassChoresResponse,
  ListChoreClassesResponse,
  ListChoreRulesResponse,
} from '../../../gen/schulkern/core/v1/chores';
import { ContactListServiceDefinition, ListKind } from '../../../gen/schulkern/core/v1/lists';
import type { PlaceChoice } from '../lists/place-filter';
import { Commands } from '../rpc/attempt';
import { LiveApi } from '../rpc/live-api';
import { SETTINGS_CHANGED } from '../rpc/session.store';
import { ABSENCES_EVENT } from '../shell/daily';
import { ONSITE_EVENT } from '../staff/staff.api';

const CHORES_EVENT = 'schulkern.core.v1.ChoresChanged';

/** Names a list: the class, or the level at a site. */
export const listOf = (list: ChoreClass) =>
  list.classId
    ? { classId: list.classId, siteId: '', levelId: '' }
    : { classId: '', siteId: list.siteId, levelId: list.rules?.levelId ?? '' };

/** A new assignment without the name of the list. */
export type Assign = Partial<Omit<AssignChoreRequest, 'idempotencyKey'>> & { studentId: string };

/** The chore lists (ChoreService; REQ-CUST-OPS-019, -040 to -044; board ChoreList). */
@Injectable()
export class ChoresApi extends LiveApi {
  private readonly service = ChoreServiceDefinition;
  private readonly commands = new Commands();

  constructor() {
    super(CHORES_EVENT, ABSENCES_EVENT, ONSITE_EVENT, SETTINGS_CHANGED, 'schulkern.safety.v1.RollCallChanged');
  }

  lists(): Promise<ListChoreClassesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listChoreClasses, {}));
  }

  plan(list: ChoreClass, day: LocalDate | undefined, termId: string): Promise<GetChorePlanResponse> {
    const request = { ...listOf(list), day, termId };
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getChorePlan, request));
  }

  weeks(list: ChoreClass): Promise<GetClassChoresResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getClassChores, listOf(list)));
  }

  async mine(): Promise<ChoreStudent[]> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.listFamilyChores, {})))
      .students;
  }

  /** Keeps the site and the level she chose. */
  async choose(choice: PlaceChoice): Promise<void> {
    const lists = ContactListServiceDefinition;
    const request = { idempotencyKey: crypto.randomUUID(), list: ListKind.LIST_KIND_CHORES, ...choice };
    await firstValueFrom(this.transport.request(lists, lists.methods.setListScope, request));
  }

  assign(request: Assign): Promise<AssignChoreResponse> {
    return this.commands.send('assign', AssignChoreRequest.fromPartial(request), (r) =>
      this.transport.request(this.service, this.service.methods.assignChore, r),
    );
  }

  async unassign(assignmentId: string): Promise<void> {
    await this.commands.send('unassign', { assignmentId }, (r) =>
      this.transport.request(this.service, this.service.methods.removeChoreAssignment, r),
    );
  }

  async mark(assignmentId: string, state: ChoreState): Promise<void> {
    await this.commands.send('mark', { assignmentId, state }, (r) =>
      this.transport.request(this.service, this.service.methods.markChore, r),
    );
  }

  async waive(assignmentId: string): Promise<void> {
    await this.commands.send('waive', { assignmentId }, (r) =>
      this.transport.request(this.service, this.service.methods.waiveChore, r),
    );
  }

  async check(assignmentId: string, weekStart: LocalDate, done: boolean): Promise<void> {
    await this.commands.send('check', { assignmentId, weekStart, done }, (r) =>
      this.transport.request(this.service, this.service.methods.setChoreCheck, r),
    );
  }

  /** Adds the chore to the list, or changes it when it has an ID. */
  async saveChore(idempotencyKey: string, list: ChoreClass, chore: Chore): Promise<void> {
    if (chore.id) {
      const request = { idempotencyKey, chore };
      await firstValueFrom(this.transport.request(this.service, this.service.methods.changeChore, request));
      return;
    }
    const { name, note, weekdays, parts, seats, standsIn, extra } = chore;
    const request = { idempotencyKey, ...listOf(list), name, note, weekdays, parts, seats, standsIn, extra };
    await firstValueFrom(this.transport.request(this.service, this.service.methods.addChore, request));
  }

  async removeChore(idempotencyKey: string, choreId: string): Promise<void> {
    const request = { idempotencyKey, choreId };
    await firstValueFrom(this.transport.request(this.service, this.service.methods.removeChore, request));
  }

  async paper(
    list: ChoreClass,
    what: { paper: ChorePaper; day?: LocalDate; firstWeek?: LocalDate; lastWeek?: LocalDate; noteColumns: number },
  ): Promise<{ data: Uint8Array; contentType: string; fileName: string }> {
    const request = { ...listOf(list), ...what };
    const file = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.exportChoreGrid, request),
    );
    return { data: file.pdf, contentType: 'application/pdf', fileName: file.fileName };
  }

  rules(): Promise<ListChoreRulesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listChoreRules, {}));
  }

  async saveRules(idempotencyKey: string, rules: ChoreRules): Promise<void> {
    const request = { idempotencyKey, rules };
    await firstValueFrom(this.transport.request(this.service, this.service.methods.saveChoreRules, request));
  }
}
