import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { GrpcError, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { Role } from '../../../gen/schulkern/core/v1/session';
import {
  GetWeekPlanStartResponse,
  GetWeekPlansResponse,
  ListWeekPlansResponse,
  NewWeekPlanTask,
  SaveWeekPlanRequest,
  SaveWeekPlanResponse,
  WeekPlanChoice,
  WeekPlanLevel,
  WeekPlanServiceDefinition,
  WeekPlanSettingsServiceDefinition,
} from '../../../gen/schulkern/weekplans/v1/weekplans';
import { Commands } from '../../core/rpc/attempt';
import { EventStream } from '../../core/rpc/events';

const CHANGED = 'schulkern.weekplans.v1.WeekPlansChanged';

/** The view of a person with several roles, which the client fills in where it matters (core/rpc/view.ts). */
const view = Role.ROLE_UNSPECIFIED;

/** What the server refused, by its word; '' for a lost connection. */
export const reasonOf = (error: unknown): string => (error instanceof GrpcError ? error.message : '');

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

  saveOwn(planId: string, taskId: string, areaId: string, text: string): Promise<unknown> {
    return this.commands.send('saveOwnWeekPlanTask', { planId, taskId, areaId, text }, (request) =>
      this.transport.request(this.rpc, this.rpc.methods.saveOwnWeekPlanTask, request),
    );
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
