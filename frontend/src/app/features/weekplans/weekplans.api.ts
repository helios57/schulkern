import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { Role } from '../../../gen/schulkern/core/v1/session';
import {
  GetWeekPlanSettingsResponse,
  GetWeekPlanStartResponse,
  GetWeekPlansResponse,
  ListWeekPlansResponse,
  NewWeekPlanTask,
  SaveOwnWeekPlanTaskRequest,
  SaveWeekPlanRequest,
  SaveWeekPlanResponse,
  WeekPlanChoice,
  WeekPlanLevel,
  WeekPlanOption,
  WeekPlanPaper,
  WeekPlanServiceDefinition,
  WeekPlanSettingsServiceDefinition,
} from '../../../gen/schulkern/weekplans/v1/weekplans';
import { UnusableImageError, imageBytes } from '../../core/feedback/image';
import type { I18nKey } from '../../core/i18n/i18n';
import { pdfOf } from '../../core/lists/lists.api';
import { Commands } from '../../core/rpc/attempt';
import { injectConnects } from '../../core/rpc/connects';
import { EventStream } from '../../core/rpc/events';

const CHANGED = 'schulkern.weekplans.v1.WeekPlansChanged';

/** The view of a person with several roles, which the client fills in where it matters (core/rpc/view.ts). */
const view = Role.ROLE_UNSPECIFIED;

/** What the server refused, by its word; '' for a lost connection. */
export const reasonOf = (error: unknown): string => (error instanceof GrpcError ? error.message : '');

const REFUSED = [
  GrpcStatus.INVALID_ARGUMENT,
  GrpcStatus.NOT_FOUND,
  GrpcStatus.PERMISSION_DENIED,
  GrpcStatus.FAILED_PRECONDITION,
];

/** The server refused, and would refuse the same again. Otherwise the answer was lost: the change may be saved or not. */
export const answered = (error: unknown): boolean =>
  error instanceof GrpcError && (REFUSED.includes(error.code) || error.message === 'stale');

/** A picture with more pixels is made smaller before it is sent, also where the file is small: the server opens none that takes too much of its memory. */
const MAX_PIXELS = 2_000_000;

/** How many children get a paper or a task at once; the server takes no more. */
export const MAX_AT_ONCE = 100;

/** Why a picture was not added. */
export function pictureProblem(error: unknown): I18nKey {
  const reason = reasonOf(error);
  if (error instanceof UnusableImageError || reason === 'data') return 'weekplans.picture.unusable';
  if (reason === 'colours') return 'weekplans.picture.colours';
  if (reason === 'too_many') return 'weekplans.picture.many';
  return reason === 'full' ? 'weekplans.picture.full' : 'weekplans.error.save';
}

/** The day so many days later, as the address holds it. */
export function isoOf(day: LocalDate, later = 0): string {
  return new Date(Date.UTC(day.year, day.month - 1, day.day + later)).toISOString().slice(0, 10);
}

/** A day of the address; undefined for none. */
export function dayOf(iso: string | null): LocalDate | undefined {
  const [, year, month, day] = /^(\d{4})-(\d\d)-(\d\d)$/.exec(iso ?? '') ?? [];
  return year ? { year: +year, month: +month!, day: +day! } : undefined;
}

/** The services of the feature weekplans. `changes` moves with every live change and every reload the stream asks for: an open page reads again. */
@Injectable()
export class WeekPlansApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly rpc = WeekPlanServiceDefinition;
  private readonly settings = WeekPlanSettingsServiceDefinition;
  private readonly commands = new Commands();
  /** Apart from the others: a choice is saved while a form waits for its answer. */
  private readonly choices = new Commands();
  readonly changes = signal(0);
  /** Moves each time the connection is there again. */
  readonly connects = injectConnects();

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [events?.of(CHANGED).subscribe(bump), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** The children of the staff; without a choice as she narrowed them last. */
  list(day: LocalDate | undefined, choice: WeekPlanChoice | undefined): Promise<ListWeekPlansResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listWeekPlans, { day, choice }));
  }

  async choose(choice: WeekPlanChoice): Promise<void> {
    await this.choices.send('saveWeekPlanChoice', { choice }, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.saveWeekPlanChoice, request),
    );
  }

  child(studentId: string, planId: string): Promise<GetWeekPlansResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getWeekPlans, { studentId, planId, view }));
  }

  /** With a day, a new plan is for the week of it. */
  start(studentId: string, planId: string, day?: LocalDate): Promise<GetWeekPlanStartResponse> {
    return firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.getWeekPlanStart, { studentId, planId, day }),
    );
  }

  save(plan: Omit<SaveWeekPlanRequest, 'idempotencyKey'>): Promise<SaveWeekPlanResponse> {
    return this.commands.send('saveWeekPlan', plan, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.saveWeekPlan, request),
    );
  }

  release(planId: string, rowVersion: bigint): Promise<unknown> {
    return this.commands.send('releaseWeekPlan', { planId, rowVersion }, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.releaseWeekPlan, request),
    );
  }

  remove(planId: string, rowVersion: bigint): Promise<unknown> {
    return this.commands.send('deleteWeekPlan', { planId, rowVersion }, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.deleteWeekPlan, request),
    );
  }

  async addToMany(planIds: string[], area: string, task: NewWeekPlanTask): Promise<number> {
    const answer = await this.commands.send('addTaskToWeekPlans', { planIds, area, task }, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.addTaskToWeekPlans, request),
    );
    return answer.plans;
  }

  /** A tick is an attempt of its own: several of them run side by side. */
  tick(taskId: string, stepId: string, done: boolean): Promise<unknown> {
    return new Commands().send('tickWeekPlanTask', { taskId, stepId, done, view }, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.tickWeekPlanTask, request),
    );
  }

  /** before is what the task said on her screen; the form brings its attempts. Returns the task. */
  async saveOwn(own: Omit<SaveOwnWeekPlanTaskRequest, 'idempotencyKey'>, commands: Commands): Promise<string> {
    const answer = await commands.send('saveOwnWeekPlanTask', own, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.saveOwnWeekPlanTask, request),
    );
    return answer.taskId;
  }

  removeOwn(taskId: string): Promise<unknown> {
    return this.commands.send('removeOwnWeekPlanTask', { taskId, view }, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.removeOwnWeekPlanTask, request),
    );
  }

  reflect(
    planId: string,
    rowVersion: bigint,
    texts: { insights: string; progress: string; challenges: string },
  ): Promise<unknown> {
    return this.commands.send('saveWeekPlanReflection', { planId, rowVersion, ...texts, view }, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.saveWeekPlanReflection, request),
    );
  }

  hide(planId: string, hidden: boolean): Promise<unknown> {
    return this.commands.send('hideWeekPlanReflection', { planId, hidden }, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.hideWeekPlanReflection, request),
    );
  }

  /** A cell is an attempt of its own: several of them are saved side by side. before is what stood in it when she began to type. */
  fill(taskId: string, line: number, position: number, before: string, text: string): Promise<unknown> {
    return new Commands().send('saveWeekPlanCell', { taskId, line, position, before, text, view }, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.saveWeekPlanCell, request),
    );
  }

  async picture(pictureId: string, taskId: string): Promise<Uint8Array> {
    const read = this.rpc.methods.getWeekPlanPicture;
    return (await firstValueFrom(this.transport.request(this.rpc, read, { pictureId, taskId, view }))).data;
  }

  async pictures(): Promise<WeekPlanOption[]> {
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listWeekPlanPictures, {}))).pictures;
  }

  /** A large photo is drawn smaller first; with a name the picture is for the collection of the school. */
  async addPicture(file: File, name = ''): Promise<string> {
    const data = await imageBytes(file, ['image/png', 'image/jpeg'], MAX_PIXELS);
    const answer = await this.commands.send('addWeekPlanPicture', { name, data, school: name !== '' }, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.addWeekPlanPicture, request),
    );
    return answer.pictureId;
  }

  removePicture(pictureId: string): Promise<unknown> {
    return this.commands.send('removeWeekPlanPicture', { pictureId }, (request) =>
      this.transport.request(this.settings, this.settings.methods.removeWeekPlanPicture, request),
    );
  }

  /** The plans with these ids as a PDF, or empty forms for the children with these. */
  async print(
    ids: string[],
    empty: boolean,
    paper: WeekPlanPaper,
    reflection: boolean,
  ): Promise<ReturnType<typeof pdfOf>> {
    const request = { planIds: empty ? [] : ids, studentIds: empty ? ids : [], paper, reflection, view };
    const pieces = this.transport.request(this.rpc, this.rpc.methods.printWeekPlans, request).pipe(toArray());
    return pdfOf((await firstValueFrom(pieces)).map((p) => p.file!));
  }

  /** All released plans of a child as one PDF. */
  async all(studentId: string): Promise<ReturnType<typeof pdfOf>> {
    const pieces = this.transport
      .request(this.rpc, this.rpc.methods.exportWeekPlans, { studentId, view })
      .pipe(toArray());
    return pdfOf((await firstValueFrom(pieces)).map((p) => p.file!));
  }

  keep(): Promise<GetWeekPlanSettingsResponse> {
    return firstValueFrom(this.transport.request(this.settings, this.settings.methods.getWeekPlanSettings, {}));
  }

  saveKeep(keepYears: number, rowVersion: bigint): Promise<unknown> {
    return this.commands.send('saveWeekPlanSettings', { keepYears, rowVersion }, (request) =>
      this.transport.request(this.settings, this.settings.methods.saveWeekPlanSettings, request),
    );
  }

  async levels(): Promise<WeekPlanLevel[]> {
    const methods = this.settings.methods;
    return (await firstValueFrom(this.transport.request(this.settings, methods.listWeekPlanLevels, {}))).levels;
  }

  saveLevel(level: WeekPlanLevel): Promise<unknown> {
    const { levelId, enabled, areas, rowVersion } = level;
    return this.commands.send('saveWeekPlanLevel', { levelId, enabled, areas, rowVersion }, (request) =>
      this.transport.request(this.settings, this.settings.methods.saveWeekPlanLevel, request),
    );
  }
}
