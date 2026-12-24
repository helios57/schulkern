import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CreateStaffRequest,
  CreateStudentRequest,
  GetCoachingResponse,
  ExportClassListRequest,
  ExportClassListResponse,
  GetDashboardResponse,
  GetInvitationsResponse,
  GetPersonResponse,
  GuardianFlags,
  InvitePeopleResponse,
  LinkGuardianRequest,
  ListClassesResponse,
  ListPeopleRequest,
  ListPeopleResponse,
  MasterDataServiceDefinition,
  Person,
  ResendInvitationsResponse,
  SetGuardianFlagsRequest,
  SetRolesRequest,
  UpdateGuardianContactRequest,
  UpdateStudentRequest,
} from '../../../gen/schulkern/core/v1/people';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { StepUp } from '../auth/step-up';
import { EventStream } from '../rpc/events';
import { SETTINGS_CHANGED } from '../rpc/session.store';
import { REQUESTS_EVENT } from '../requests/requests.api';
import { Level, SettingsServiceDefinition } from '../../../gen/schulkern/core/v1/settings';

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
  private readonly stepUp = inject(StepUp);
  private readonly service = MasterDataServiceDefinition;
  /** Moves when the people changed (an event) or the stores must reload (a snapshot). */
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream);
    const live = events.of(PEOPLE_EVENT).subscribe(() => this.changes.update((n) => n + 1));
    const snapshots = events.snapshots.subscribe(() => this.changes.update((n) => n + 1));
    // The school's levels or grade labels changed: pages that show them load again (UJ-17.S71, S74).
    const settings = events.of(SETTINGS_CHANGED).subscribe(() => this.changes.update((n) => n + 1));
    // A request was made or decided: the dashboard's row follows (slice 2D.4, UJ-17.S45).
    const requests = events.of(REQUESTS_EVENT).subscribe(() => this.changes.update((n) => n + 1));
    inject(DestroyRef).onDestroy(() => {
      requests.unsubscribe();
      settings.unsubscribe();
      live.unsubscribe();
      snapshots.unsubscribe();
    });
  }

  /** The school's levels in the order of their grades (SettingsService, readable by every signed-in role). */
  async levels(): Promise<Level[]> {
    const settings = SettingsServiceDefinition;
    const answer = await firstValueFrom(this.transport.request(settings, settings.methods.getSchoolSettings, {}));
    return answer.settings?.levels ?? [];
  }

  dashboard(): Promise<GetDashboardResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getDashboard, {}));
  }

  list(request: ListPeopleRequest): Promise<ListPeopleResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listPeople, request));
  }

  async person(id: string): Promise<Person | undefined> {
    return (await this.personAndPlan(id)).person;
  }

  /** A person with, for a student of a school with the epochs feature, her plan of the current epoch. */
  personAndPlan(id: string): Promise<GetPersonResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getPerson, { id }));
  }

  classes(): Promise<ListClassesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listClasses, {}));
  }

  /** The real grade and class of a student from today on (UJ-17.S149); returns how many of her enrolments stay in the old time grid. */
  async setClass(studentId: string, grade: number, classId: string, reason: string): Promise<number> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.setStudentClass, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        grade,
        classId,
        reason,
      }),
    );
    return answer.oldGridEnrolments;
  }

  /** Klassen und Coaches (slice 1A.8): the classes, the coaches and their coachees, of one site or all (''). */
  coaching(siteId: string): Promise<GetCoachingResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getCoaching, { siteId }));
  }

  /** Verschieben: the students get the coach; everyone concerned is told, with the optional message. */
  async moveCoachees(studentIds: readonly string[], coachUserId: string, message: string): Promise<number> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.moveCoachees, {
        idempotencyKey: crypto.randomUUID(),
        studentIds: [...studentIds],
        coachUserId,
        message,
        undoable: false,
      }),
    );
    return answer.moved;
  }

  /**
   * *Stellvertretung eintragen* or *Ändern* (slice 2D.19): a deputy for the coach from the first to the last day;
   * deputyId names the appointment to change.
   */
  async setCoachDeputy(
    deputyId: string,
    coachUserId: string,
    deputyUserId: string,
    firstDay: LocalDate,
    lastDay: LocalDate,
  ): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.setCoachDeputy, {
        idempotencyKey: crypto.randomUUID(),
        deputyId,
        coachUserId,
        deputyUserId,
        firstDay,
        lastDay,
      }),
    );
  }

  /** *Entfernen* of a coach's deputy (slice 2D.19). */
  async removeCoachDeputy(deputyId: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.removeCoachDeputy, {
        idempotencyKey: crypto.randomUUID(),
        deputyId,
      }),
    );
  }

  async createStudent(request: CreateStudentRequest): Promise<string> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.createStudent, request))).id;
  }

  /** A staff member with her roles: granting roles asks for the step-up first when it is due (UJ-11.S2). */
  async createStaff(request: CreateStaffRequest): Promise<string> {
    const answer = await this.stepUp.run(
      () => firstValueFrom(this.transport.request(this.service, this.service.methods.createStaff, request)),
      'shell.stepUp.action.roles',
    );
    return answer.id;
  }

  async updateStudent(request: UpdateStudentRequest): Promise<void> {
    await firstValueFrom(this.transport.request(this.service, this.service.methods.updateStudent, request));
  }

  /** Einladung senden: each person gets her invitation (UJ-01.S1); who cannot be invited is skipped with the reason. */
  invite(ids: readonly string[]): Promise<InvitePeopleResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.invitePeople, {
        idempotencyKey: crypto.randomUUID(),
        ids: [...ids],
      }),
    );
  }

  /** The invitations page (slice 1A.7): who waits, the email per language, the sent waves. */
  invitations(): Promise<GetInvitationsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getInvitations, {}));
  }

  /** Erneut senden (a wave) or Erneut einladen (a person): the open invitations get a new link. */
  resend(target: { waveId: string } | { personId: string }): Promise<ResendInvitationsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.resendInvitations, {
        idempotencyKey: crypto.randomUUID(),
        waveId: 'waveId' in target ? target.waveId : '',
        personId: 'personId' in target ? target.personId : '',
      }),
    );
  }

  /** Adresse korrigieren: an address the mail server refused (UJ-17.S16). */
  async correctEmail(id: string, email: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.correctEmail, {
        idempotencyKey: crypto.randomUUID(),
        id,
        email,
      }),
    );
  }

  /** Korrektur aufheben: the field takes the source's value again. */
  async removeCorrection(id: string, field: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.removeCorrection, {
        idempotencyKey: crypto.randomUUID(),
        id,
        field,
      }),
    );
  }

  async linkGuardian(request: LinkGuardianRequest): Promise<string> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.linkGuardian, request)))
      .guardianId;
  }

  /** The rights the school proposes for a guardian added by hand (slice 9B.2). */
  async guardianDefaults(): Promise<GuardianFlags | undefined> {
    const call = this.service.methods.getGuardianDefaults;
    return (await firstValueFrom(this.transport.request(this.service, call, {}))).flags;
  }

  async setGuardianFlags(request: SetGuardianFlagsRequest): Promise<void> {
    await firstValueFrom(this.transport.request(this.service, this.service.methods.setGuardianFlags, request));
  }

  async unlinkGuardian(studentId: string, guardianId: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.unlinkGuardian, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        guardianId,
      }),
    );
  }

  /**
   * Saves the roles of a staff member with their days (UJ-01.S11, UJ-11.S61). A sensitive action: when the server asks for the second factor again, the
   * step-up prompt opens and the same request, with the same idempotency key, is sent once more (UJ-11.S2); Abbrechen rejects with StepUpCancelled.
   */
  async setRoles(request: SetRolesRequest): Promise<void> {
    await this.stepUp.run(
      () => firstValueFrom(this.transport.request(this.service, this.service.methods.setRoles, request)),
      'shell.stepUp.action.roles',
    );
  }

  /** *Wer kann Coach sein* (UJ-17.E128); it gives the role to everybody with coachees, so it asks for the second factor. */
  async saveCoachSettings(roleRequired: boolean, expectedVersion: bigint): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), roleRequired, expectedVersion };
    await this.stepUp.run(
      () => firstValueFrom(this.transport.request(this.service, this.service.methods.saveCoachSettings, request)),
      'shell.stepUp.action.roles',
    );
  }

  /** The role *Coach* beside the other roles of a teacher. */
  async setCoachRole(id: string, coach: boolean): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), id, coach };
    await firstValueFrom(this.transport.request(this.service, this.service.methods.setCoachRole, request));
  }

  /** Adresse und Telefon of a guardian (UJ-17.S59): her household's address and her numbers. */
  async updateGuardianContact(request: UpdateGuardianContactRequest): Promise<void> {
    await firstValueFrom(this.transport.request(this.service, this.service.methods.updateGuardianContact, request));
  }

  /** Liste exportieren (UJ-17.S60): the class list of the filtered students; the server audits it. */
  exportClassList(request: ExportClassListRequest): Promise<ExportClassListResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.exportClassList, request));
  }

  /** Konto sperren or entsperren. */
  async setLocked(id: string, locked: boolean): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), id };
    if (locked) await firstValueFrom(this.transport.request(this.service, this.service.methods.lockAccount, request));
    else await firstValueFrom(this.transport.request(this.service, this.service.methods.unlockAccount, request));
  }
}
