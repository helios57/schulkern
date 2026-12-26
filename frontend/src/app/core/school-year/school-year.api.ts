import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  AddYearStudentRequest,
  GetYearSettingsResponse,
  ListYearStudentsResponse,
  PreviewYearResetResponse,
  SaveYearClassRequest,
  SchoolYearServiceDefinition,
  SetYearClassMoveRequest,
  YearPreparation,
  YearSettings,
  YearStudentSave,
  YearStudentVersion,
} from '../../../gen/schulkern/core/v1/school_year';
import { PEOPLE_EVENT } from '../people/people.api';
import { EventStream } from '../rpc/events';
import { SETTINGS_CHANGED } from '../rpc/session.store';

/** The live event of a part of the year that the team gets or loses. */
const PART_EVENT = 'schulkern.core.v1.YearPartChanged';

/** The live event of a change in the year in preparation (scope office). */
export const YEAR_EVENT = 'schulkern.core.v1.YearPreparationChanged';

/** What one step of the office wrote, for *Rückgängig* right after it (UJ-07.S21): the choices as they were and the versions they have now. */
export interface Undo {
  text: string;
  saves: YearStudentSave[];
}

/** The school year in preparation (SchoolYearService, slices 11A.2a, 11A.2b), for the office. */
@Injectable()
export class SchoolYearApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = SchoolYearServiceDefinition;
  /** Moves when the people or the settings changed: the proposal follows the current year. */
  readonly changes = signal(0);
  /** The step that can be taken back, while the office stays in the pages of the year. */
  readonly undo = signal<Undo | null>(null);

  constructor() {
    const events = inject(EventStream);
    const moved = () => this.changes.update((n) => n + 1);
    const live = [
      events.of(YEAR_EVENT).subscribe(moved),
      events.of(PEOPLE_EVENT).subscribe(moved),
      events.of(PART_EVENT).subscribe(moved),
      events.of(SETTINGS_CHANGED).subscribe(moved),
      events.snapshots.subscribe(moved),
    ];
    inject(DestroyRef).onDestroy(() => live.forEach((x) => x.unsubscribe()));
  }

  /** The year in preparation; undefined while there is none. */
  async preparation(): Promise<YearPreparation | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getYearPreparation, {}),
    );
    return answer.preparation;
  }

  /** The children of the year by name, or one of them. */
  students(studentId = ''): Promise<ListYearStudentsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listYearStudents, { studentId }));
  }

  /** Saves the choices of one or many children, all or none, and answers with their new versions. */
  async save(yearId: string, students: YearStudentSave[]): Promise<readonly YearStudentVersion[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveYearStudents, {
        idempotencyKey: crypto.randomUUID(),
        yearId,
        students,
      }),
    );
    return answer.versions;
  }

  async move(request: Omit<SetYearClassMoveRequest, 'idempotencyKey'>): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.setYearClassMove, {
        idempotencyKey: crypto.randomUUID(),
        ...request,
      }),
    );
  }

  async add(request: AddYearStudentRequest): Promise<string> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.addYearStudent, request),
    );
    return answer.studentId;
  }

  async saveClass(request: Omit<SaveYearClassRequest, 'idempotencyKey'>): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveYearClass, {
        idempotencyKey: crypto.randomUUID(),
        ...request,
      }),
    );
  }

  async removeClass(yearId: string, classId: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.removeYearClass, {
        idempotencyKey: crypto.randomUUID(),
        yearId,
        classId,
      }),
    );
  }

  settings(): Promise<GetYearSettingsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getYearSettings, {}));
  }

  async saveSettings(settings: YearSettings, opened: YearSettings): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveYearSettings, {
        idempotencyKey: crypto.randomUUID(),
        settings,
        opened,
      }),
    );
  }

  previewReset(yearId: string): Promise<PreviewYearResetResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.previewYearReset, { yearId }));
  }

  async reset(yearId: string, state: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.resetYearPreparation, {
        idempotencyKey: crypto.randomUUID(),
        yearId,
        state,
      }),
    );
    this.undo.set(null);
  }

  async remove(yearId: string, state: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.removeSchoolYear, {
        idempotencyKey: crypto.randomUUID(),
        yearId,
        state,
      }),
    );
    this.undo.set(null);
  }
}
