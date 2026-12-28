import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { SchoolSettings, SettingsServiceDefinition, Subject } from '../../../../gen/schulkern/core/v1/settings';
import {
  CatalogServiceDefinition,
  CancelOfferingResponse,
  CopyOfferingResponse,
  GetOfferingResponse,
  ListMyOfferingsResponse,
  ReleaseOfferingResponse,
  SavedWeek,
  StudentOption,
  UpdateOfferingResponse,
} from '../../../../gen/schulkern/epochs/v1/catalog';
import {
  ListAllModulesResponse,
  Module,
  ModuleFields,
  ModuleRule,
  ModuleServiceDefinition,
  UpdateModuleResponse,
} from '../../../../gen/schulkern/epochs/v1/modules';
import { EnrolmentRuleServiceDefinition, GridPriority } from '../../../../gen/schulkern/epochs/v1/enrolment_rules';
import { Offering, OfferingFields, ProgrammeWeek } from '../../../../gen/schulkern/epochs/v1/offerings';
import {
  GetOfferingTimeWarningsRequest,
  TeamDayServiceDefinition,
  TeamWarning,
} from '../../../../gen/schulkern/epochs/v1/teamday';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** The type of the live event of an offering (scope: its teachers and the office, or school once released). */
export const OFFERING_EVENT = 'schulkern.epochs.v1.OfferingChanged';
/** The type of the live event of a change of the Arten of a grid (scope school; slice 2D.11). */
const TYPES_EVENT = 'schulkern.epochs.v1.OfferingTypesChanged';
/** The type of the live event of a plan that was submitted or returned to a draft (scope: the office; slice 2B.7). */
export const PLAN_EVENT = 'schulkern.epochs.v1.PlanChanged';

/**
 * The module catalog (ModuleService, slice 2A.2) and the own offerings (CatalogService, slice 2A.4) for
 * the pages Modules, ModuleEdit and OfferingEdit, and the school's settings that every signed-in person
 * reads (subjects, rooms, time windows). `changes` moves with every OfferingChanged event, every change
 * of the school settings (a renamed room or subject, slice 2A.8) and every reload the stream asks for,
 * so a page that shows offerings loads them again ("live").
 */
@Injectable()
export class ModulesApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ModuleServiceDefinition;
  private readonly catalog = CatalogServiceDefinition;
  private readonly settings = SettingsServiceDefinition;
  /** Moves when an offering changed (an event) or the stores must reload (a snapshot). */
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const live = events?.of(OFFERING_EVENT).subscribe(() => this.changes.update((n) => n + 1));
    const plans = events?.of(PLAN_EVENT).subscribe(() => this.changes.update((n) => n + 1));
    const types = events?.of(TYPES_EVENT).subscribe(() => this.changes.update((n) => n + 1));
    const settings = events?.of(SETTINGS_CHANGED).subscribe(() => this.changes.update((n) => n + 1));
    const snapshots = events?.snapshots.subscribe(() => this.changes.update((n) => n + 1));
    inject(DestroyRef).onDestroy(() => {
      live?.unsubscribe();
      plans?.unsubscribe();
      types?.unsubscribe();
      settings?.unsubscribe();
      snapshots?.unsubscribe();
    });
  }

  /** The caller's modules in use, or with archived = true the archived ones (slice 2A.9). */
  async mine(archived = false): Promise<Module[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.listMyModules, { archived }),
    );
    return answer.modules;
  }

  async all(archived = false): Promise<Module[]> {
    return (await this.school(archived)).modules;
  }

  /** Every module of the school with the released offerings of the school year (*Alle Module der Schule*). */
  school(archived = false): Promise<ListAllModulesResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.listAllModules, { archived, applyScope: true }),
    );
  }

  async get(moduleId: string): Promise<Module | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getModule, { moduleId }),
    );
    return answer.module;
  }

  /** The school's settings: subjects, rooms and the weekly grid. */
  /** The grades the school's default gives priority to, by time grid (wish 441). */
  async gridPriorities(): Promise<GridPriority[]> {
    const service = EnrolmentRuleServiceDefinition;
    return (await firstValueFrom(this.transport.request(service, service.methods.getPlacePriority, {}))).grids;
  }

  async schoolSettings(): Promise<SchoolSettings | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.settings, this.settings.methods.getSchoolSettings, {}),
    );
    return answer.settings;
  }

  /** The school's subjects, in the settings' order. */
  async subjects(): Promise<Subject[]> {
    return (await this.schoolSettings())?.subjects ?? [];
  }

  async create(idempotencyKey: string, fields: ModuleFields): Promise<Module | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.createModule, { idempotencyKey, fields }),
    );
    return answer.module;
  }

  async setRules(idempotencyKey: string, moduleId: string, rules: ModuleRule[]): Promise<Module | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.setModuleRules, { idempotencyKey, moduleId, rules }),
    );
    return answer.module;
  }

  /** Saves a module; with warnings in the answer nothing was saved, and the same call with a reason saves it. */
  update(
    idempotencyKey: string,
    moduleId: string,
    fields: ModuleFields,
    overrideReason: string,
  ): Promise<UpdateModuleResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.updateModule, {
        idempotencyKey,
        moduleId,
        fields,
        overrideReason,
      }),
    );
  }

  /** Deletes a module that was never offered (slice 2A.9). */
  async deleteModule(idempotencyKey: string, moduleId: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.deleteModule, { idempotencyKey, moduleId }),
    );
  }

  async archiveModule(idempotencyKey: string, moduleId: string): Promise<Module | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.archiveModule, { idempotencyKey, moduleId }),
    );
    return answer.module;
  }

  async restoreModule(idempotencyKey: string, moduleId: string): Promise<Module | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.restoreModule, { idempotencyKey, moduleId }),
    );
    return answer.module;
  }

  /** The offerings the caller teaches and the epochs of the school year. */
  myOfferings(): Promise<ListMyOfferingsResponse> {
    return firstValueFrom(this.transport.request(this.catalog, this.catalog.methods.listMyOfferings, {}));
  }

  async offering(offeringId: string): Promise<Offering | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.catalog, this.catalog.methods.getOffering, { offeringId }),
    );
    return answer.offering;
  }

  /** An offering with what its form could link it with as a series (slice 2D.22). */
  offeringForm(offeringId: string): Promise<GetOfferingResponse> {
    return firstValueFrom(this.transport.request(this.catalog, this.catalog.methods.getOffering, { offeringId }));
  }

  /** Links the offering with the others as a series, or changes its series (slice 2D.22). */
  async saveSeries(
    idempotencyKey: string,
    offeringId: string,
    linkedOfferingIds: string[],
    wholeYear = false,
  ): Promise<Offering | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.catalog, this.catalog.methods.saveOfferingSeries, {
        idempotencyKey,
        offeringId,
        linkedOfferingIds,
        wholeYear,
      }),
    );
    return answer.offering;
  }

  /** Dissolves the series of the offering (slice 2D.22). */
  async dissolveSeries(idempotencyKey: string, offeringId: string): Promise<Offering | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.catalog, this.catalog.methods.dissolveOfferingSeries, { idempotencyKey, offeringId }),
    );
    return answer.offering;
  }

  /** Creates a draft; teacherId names the teacher it is for (the school admin, slice 2A.7), "" the caller. */
  async createOffering(
    idempotencyKey: string,
    moduleId: string,
    fields: OfferingFields,
    teacherId = '',
  ): Promise<Offering | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.catalog, this.catalog.methods.createOffering, {
        idempotencyKey,
        moduleId,
        fields,
        teacherId,
      }),
    );
    return answer.offering;
  }

  /** The students enrolled today whose name contains the text: the person picker (slice 2B.4). */
  async searchStudents(query: string): Promise<StudentOption[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.catalog, this.catalog.methods.searchStudents, { query }),
    );
    return answer.students;
  }

  async updateOffering(
    idempotencyKey: string,
    offeringId: string,
    fields: OfferingFields,
  ): Promise<Offering | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.catalog, this.catalog.methods.updateOffering, {
        idempotencyKey,
        offeringId,
        fields,
        message: '',
        overrideReason: '',
        preview: false,
        teacherId: '',
      }),
    );
    return answer.offering;
  }

  /**
   * Changes an offering in any state (slice 2D.2): the message goes into the notice of a released offering, a
   * reason saves over CAPACITY, a preview only computes the effect, a teacher hands it over (school admin).
   */
  changeOffering(
    idempotencyKey: string,
    offeringId: string,
    fields: OfferingFields,
    options: { message?: string; overrideReason?: string; preview?: boolean; teacherId?: string } = {},
  ): Promise<UpdateOfferingResponse> {
    return firstValueFrom(
      this.transport.request(this.catalog, this.catalog.methods.updateOffering, {
        idempotencyKey,
        offeringId,
        fields,
        message: options.message ?? '',
        overrideReason: options.overrideReason ?? '',
        preview: options.preview ?? false,
        teacherId: options.teacherId ?? '',
      }),
    );
  }

  /** What does not fit about the time of an offering for its teachers, asked before it is saved (issue 565). */
  async timeWarnings(request: GetOfferingTimeWarningsRequest): Promise<TeamWarning[]> {
    const service = TeamDayServiceDefinition;
    return (await firstValueFrom(this.transport.request(service, service.methods.getOfferingTimeWarnings, request)))
      .warnings;
  }

  /** Releases a draft; a reason releases it over TEACHER_BUSY. The answer names the warnings that held it back. */
  releaseOffering(idempotencyKey: string, offeringId: string, overrideReason = ''): Promise<ReleaseOfferingResponse> {
    return firstValueFrom(
      this.transport.request(this.catalog, this.catalog.methods.releaseOffering, {
        idempotencyKey,
        offeringId,
        overrideReason,
      }),
    );
  }

  /** Copies an offering into an epoch as a draft, without its topic (slice 2A.6); the answer names the weeks that did not fit. */
  copyOffering(
    idempotencyKey: string,
    offeringId: string,
    epochId: string,
    withEnrolments = false,
  ): Promise<CopyOfferingResponse> {
    return firstValueFrom(
      this.transport.request(this.catalog, this.catalog.methods.copyOffering, {
        idempotencyKey,
        offeringId,
        epochId,
        withEnrolments,
      }),
    );
  }

  /** The week programme of an offering: one entry per school week of its epoch (slice 2A.10). */
  async weekProgramme(offeringId: string): Promise<readonly ProgrammeWeek[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.catalog, this.catalog.methods.getWeekProgramme, { offeringId }),
    );
    return answer.weeks;
  }

  /** Replaces the week programme (slice 2A.10). */
  async saveWeekProgramme(
    idempotencyKey: string,
    offeringId: string,
    weeks: readonly SavedWeek[],
  ): Promise<readonly ProgrammeWeek[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.catalog, this.catalog.methods.saveWeekProgramme, {
        idempotencyKey,
        offeringId,
        weeks: [...weeks],
      }),
    );
    return answer.weeks;
  }

  /**
   * Cancels a released offering, also with enrolments for the school admin (slice 2D.3): `preview` only reads the
   * enrolments it ends and the warnings (EPOCH_STARTED); after the start the reason saves it.
   */
  cancelWith(
    idempotencyKey: string,
    offeringId: string,
    options: { overrideReason?: string; message?: string; preview?: boolean; onlyIfEmpty?: boolean },
  ): Promise<CancelOfferingResponse> {
    return firstValueFrom(
      this.transport.request(this.catalog, this.catalog.methods.cancelOffering, {
        idempotencyKey,
        offeringId,
        overrideReason: options.overrideReason ?? '',
        message: options.message ?? '',
        preview: options.preview ?? false,
        onlyIfEmpty: options.onlyIfEmpty ?? false,
      }),
    );
  }
}
