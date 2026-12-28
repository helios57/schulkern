import type { ListSearch } from '../../../../gen/schulkern/common/v1/types';
import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../../../gen/schulkern/epochs/v1/coach';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import {
  CoachRemark,
  ReportChoice,
  GetCoachStatisticsResponse,
  GetEpochReportResponse,
  ReportFilter,
  ReportServiceDefinition,
  SchoolStatistics,
  TeacherYear,
  YearReport,
} from '../../../../gen/schulkern/epochs/v1/reports';
import { EventStream } from '../../../core/rpc/events';

/** The live events that move a report: a completion, the plan of a student, an epoch, how a level is evaluated, a module. */
const EVENTS = [
  'schulkern.epochs.v1.CompletionsChanged',
  'schulkern.epochs.v1.PlanChanged',
  'schulkern.epochs.v1.EpochsChanged',
  'schulkern.epochs.v1.LevelEvaluationsChanged',
  'schulkern.epochs.v1.OfferingFeedbackChanged',
  // A module that does not count any more, or counts again.
  'schulkern.epochs.v1.OfferingChanged',
  // What the school explains about the overview.
  'schulkern.epochs.v1.OverviewSettingsChanged',
];

/** Whether two choices name the same. */
export function sameChoice(a: ReportChoice, b: ReportChoice): boolean {
  return a.siteId === b.siteId && a.levelId === b.levelId && a.coachUserId === b.coachUserId;
}

/**
 * ReportService (milestone 2G; REQ-CUST-ACAD-019): the reports of a student, computed by the server when they are asked for. `changes`
 * moves with every event that may change a figure and every reload the stream asks for, so the pages load again ("live").
 */
@Injectable()
export class ReportsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ReportServiceDefinition;
  readonly changes = signal(0);
  /** What the statistics are narrowed to (UJ-17.S151): the choice made on this page; without one the server says what was chosen last. */
  readonly choice = signal<ReportChoice | undefined>(undefined);
  /** The last choice could not be kept: it holds on this page alone. */
  readonly notKept = signal(false);
  /** The choice the server has kept last, its IDs; '' before the first. */
  readonly kept = signal('');
  private keeping: Promise<void> = Promise.resolve();
  private printing: Promise<void> = Promise.resolve();

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((e) => events?.of(e).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** The report of an epoch ("" for the one it opens with) of a student ("" for the caller). */
  epoch(studentId: string, epochId: string): Promise<GetEpochReportResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getEpochReport, { studentId, epochId }),
    );
  }

  /** The report of a school year ("" for the one that began last). */
  year(studentId: string, yearId: string): Promise<YearReport> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getYearReport, { studentId, yearId }),
    ).then((r) => r.report!);
  }

  epochPdf(studentId: string, epochId: string): Promise<ExportFile> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getEpochReportPdf, { studentId, epochId }),
    ).then((r) => r.file!);
  }

  yearPdf(studentId: string, yearId: string): Promise<ExportFile> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getYearReportPdf, { studentId, yearId }),
    ).then((r) => r.file!);
  }

  /** What was chosen counts at once, and is kept for the next time: each after the one before. */
  narrow(choice: ReportChoice): void {
    this.choice.set(choice);
    this.keep(choice);
  }

  /**
   * *Ganze Schule* has answered what applies: a part of the choice that fits nobody (any more) is all, and is not to come back later. The view of
   * one's own coachees never says so: what fits none of them may fit others.
   */
  understood(answer: ReportFilter | undefined): void {
    const mine = this.choice();
    // An answer to an earlier choice says nothing about the one made since.
    if (!mine || !answer?.choice || !answer.asked || !sameChoice(mine, answer.asked)) return;
    if (!sameChoice(mine, answer.choice)) this.narrow(answer.choice);
  }

  /**
   * The answer to a choice did not come, and the figures of the one before stay on the screen: the choice goes back to `shown`, so that the PDF is
   * of what is shown. Returns the choice when it went back.
   */
  back(shown: ReportChoice | undefined): ReportChoice | undefined {
    const mine = this.choice();
    if (!mine || !shown || sameChoice(mine, shown)) return undefined;
    this.narrow(shown);
    return shown;
  }

  private keep(choice: ReportChoice): void {
    this.notKept.set(false);
    this.keeping = this.keeping.then(async () => {
      try {
        await firstValueFrom(
          this.transport.request(this.service, this.service.methods.saveReportChoice, {
            idempotencyKey: crypto.randomUUID(),
            choice,
          }),
        );
        this.kept.set([choice.siteId, choice.levelId, choice.coachUserId].join(' '));
      } catch (error) {
        console.warn('the choice was not kept', error);
        if (this.choice() === choice) this.notKept.set(true);
      }
    });
  }

  /** Whether the target is printed on the PDFs of a student: each change after the one before, so the last click holds. */
  printTarget(studentId: string, print: boolean): Promise<void> {
    const sent = this.printing.then(async () => {
      await firstValueFrom(
        this.transport.request(this.service, this.service.methods.setReportTargetPrint, {
          idempotencyKey: crypto.randomUUID(),
          studentId,
          print,
        }),
      );
    });
    this.printing = sent.catch(() => undefined);
    return sent;
  }

  /** The statistics of a coach ("" for one's own) for an epoch ("" for the last one that started) or the school year. */
  coach(coachUserId: string, epochId: string, wholeYear: boolean): Promise<GetCoachStatisticsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getCoachStatistics, {
        coachUserId,
        epochId,
        wholeYear,
        yearId: '',
        choice: this.choice(),
      }),
    );
  }

  /** Saves the remark on the report of an epoch; an empty text removes it. `version` is that of the remark the writer saw. */
  setRemark(
    idempotencyKey: string,
    studentId: string,
    epochId: string,
    text: string,
    version: bigint,
  ): Promise<CoachRemark | undefined> {
    return firstValueFrom(
      this.transport.request(CoachServiceDefinition, CoachServiceDefinition.methods.setCoachRemark, {
        idempotencyKey,
        studentId,
        epochId,
        text,
        version,
      }),
    ).then((r) => r.remark);
  }

  /** The overview of a coach's group as a PDF, for the `choice` of the figures on the screen. */
  overviewPdf(
    coachUserId: string,
    epochId: string,
    wholeYear: boolean,
    choice: ReportChoice | undefined,
    search?: ListSearch,
  ): Promise<ExportFile> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getCoachOverviewPdf, {
        coachUserId,
        epochId,
        wholeYear,
        yearId: '',
        choice,
        search,
      }),
    ).then((r) => r.file!);
  }

  /** The reports of all coachees in one PDF. */
  allPdf(
    coachUserId: string,
    epochId: string,
    wholeYear: boolean,
    choice: ReportChoice | undefined,
    search?: ListSearch,
  ): Promise<ExportFile> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getCoachReportsPdf, {
        coachUserId,
        epochId,
        wholeYear,
        yearId: '',
        choice,
        search,
      }),
    ).then((r) => r.file!);
  }

  /** The statistics of the school for an epoch ("" for the last one that started) or the school year; no grades for all. */
  school(epochId: string, wholeYear: boolean, grades: number[]): Promise<SchoolStatistics> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getSchoolStatistics, {
        epochId,
        wholeYear,
        yearId: '',
        grades,
        choice: this.choice(),
      }),
    ).then((r) => r.statistics!);
  }

  schoolPdf(
    epochId: string,
    wholeYear: boolean,
    grades: number[],
    bySubject: boolean,
    search?: ListSearch,
  ): Promise<ExportFile> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getSchoolStatisticsPdf, {
        epochId,
        wholeYear,
        yearId: '',
        grades,
        bySubject,
        choice: this.choice(),
        search,
      }),
    ).then((r) => r.file!);
  }

  /** The students of a teacher ("" for the caller) in the school year or one epoch of it; a long list comes in parts. */
  async teacherYear(teacherUserId: string, epochId: string): Promise<TeacherYear> {
    const read = (offset: number) =>
      firstValueFrom(
        this.transport.request(this.service, this.service.methods.listTeacherYear, {
          teacherUserId,
          yearId: '',
          epochId,
          offset,
        }),
      ).then((r) => r.year!);
    const all = await read(0);
    let next = all.next;
    while (next > 0) {
      const more = await read(next);
      const known = new Set(all.generalTexts.map((t) => t.offeringId));
      all.students.push(...more.students);
      all.generalTexts.push(...more.generalTexts.filter((t) => !known.has(t.offeringId)));
      next = more.next;
    }
    return all;
  }

  /** The same list as one CSV, put together from its parts. */
  async teacherYearCsv(teacherUserId: string, epochId: string): Promise<ExportFile> {
    const read = (offset: number) =>
      firstValueFrom(
        this.transport.request(this.service, this.service.methods.exportTeacherYear, {
          teacherUserId,
          yearId: '',
          epochId,
          offset,
        }),
      );
    let part = await read(0);
    const file = part.file!;
    const parts = [file.data];
    let rows = file.rows;
    while (part.next > 0) {
      part = await read(part.next);
      parts.push(part.file!.data);
      rows += part.file!.rows;
    }
    const data = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
    let at = 0;
    for (const p of parts) {
      data.set(p, at);
      at += p.length;
    }
    return { ...file, data, rows };
  }
}
