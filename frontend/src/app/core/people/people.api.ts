import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CreateStaffRequest,
  CreateStudentRequest,
  GetDashboardResponse,
  ListClassesResponse,
  ListPeopleRequest,
  ListPeopleResponse,
  MasterDataServiceDefinition,
  Person,
} from '../../../gen/schulkern/core/v1/people';
import { EventStream } from '../rpc/events';

/** The type of the live event of a change to the people (scope office, payload PeopleChanged). */
export const PEOPLE_EVENT = 'schulkern.core.v1.PeopleChanged';

/**
 * The office's people (MasterDataService), for the pages of the people area. `changes` counts the
 * PeopleChanged events of the live stream and the reloads it asks for: a page that shows people
 * loads again when it moves (UJ-17.S1, "live").
 */
@Injectable()
export class PeopleApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = MasterDataServiceDefinition;
  /** Moves when the people changed (an event) or the stores must reload (a snapshot). */
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream);
    const live = events.of(PEOPLE_EVENT).subscribe(() => this.changes.update((n) => n + 1));
    const snapshots = events.snapshots.subscribe(() => this.changes.update((n) => n + 1));
    inject(DestroyRef).onDestroy(() => {
      live.unsubscribe();
      snapshots.unsubscribe();
    });
  }

  dashboard(): Promise<GetDashboardResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getDashboard, {}));
  }

  list(request: ListPeopleRequest): Promise<ListPeopleResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listPeople, request));
  }

  async person(id: string): Promise<Person | undefined> {
    const answer = await firstValueFrom(this.transport.request(this.service, this.service.methods.getPerson, { id }));
    return answer.person;
  }

  classes(): Promise<ListClassesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listClasses, {}));
  }

  async createStudent(request: CreateStudentRequest): Promise<string> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.createStudent, request))).id;
  }

  async createStaff(request: CreateStaffRequest): Promise<string> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.createStaff, request))).id;
  }
}
