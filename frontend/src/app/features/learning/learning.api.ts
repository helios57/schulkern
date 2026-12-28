import { DOCUMENT, DestroyRef, Injectable, computed, inject, signal } from '@angular/core';
import { ConnectionState, GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { Observable, firstValueFrom } from 'rxjs';
import {
  GetYearReportPeopleResponse,
  ListYearReportTemplatesResponse,
  SaveYearReportBlockRequest,
  SaveYearReportReaderRequest,
  SaveYearReportTemplateRequest,
  SaveYearReportTimelineRequest,
  SaveYearReportTextSuggestionRequest,
  YearReportLine,
  YearReportPart,
  YearReportStart,
  YearReportTemplate,
  YearReportTemplateServiceDefinition,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import {
  FinishYearReportRequest,
  GetFinishedYearReportResponse,
  ListOpenFieldsResponse,
  ListMyYearReportsResponse,
  ListYearReportsResponse,
  PreviewYearReportResponse,
  RequestYearReportPrintRequest,
  SaveYearReportExtraFieldRequest,
  SaveYearReportFieldRequest,
  SaveYearReportNoteRequest,
  StudentYearReport,
  YearReport,
  YearReportChanged,
  YearReportFeedbackMark,
  YearReportFieldKey,
  YearReportFilePart,
  YearReportServiceDefinition,
} from '../../../gen/schulkern/learning/v1/year_report';
import { FamilyServiceDefinition } from '../../../gen/schulkern/core/v1/family';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Attempt, contentOf } from '../../core/rpc/attempt';
import { injectConnects } from '../../core/rpc/connects';
import { EventStream } from '../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../core/rpc/session.store';

/** The live events of the feature: IDs only, the pages load again. */
const REPORT = 'schulkern.learning.v1.YearReportChanged';
const TEMPLATE = 'schulkern.learning.v1.YearReportTemplateChanged';
const PRINT = 'schulkern.learning.v1.YearReportPrintChanged';
/** What changes the modules of a child and the texts about them, from the feature that has them; it is off when none of these comes. */
const MODULES = [
  'schulkern.epochs.v1.PlanChanged',
  'schulkern.epochs.v1.OfferingFeedbackChanged',
  'schulkern.epochs.v1.YearSummaryChanged',
  'schulkern.epochs.v1.CompletionsChanged',
];

/** What the server answered instead of doing what was asked. */
export interface Refusal {
  readonly code: GrpcStatus | undefined;
  readonly message: string;
}

export function refusalOf(error: unknown): Refusal {
  return error instanceof GrpcError ? { code: error.code, message: error.message } : { code: undefined, message: '' };
}

/** What a save answers: the new version and when the server saved it. */
export interface Saved {
  readonly version: bigint;
  readonly at: Date | undefined;
}

const savedOf = (a: { rowVersion: bigint; savedAt: Date | undefined }): Saved => ({
  version: a.rowVersion,
  at: a.savedAt,
});

/** What a request without its key looks like: `Keys` adds it. */
type Unkeyed<T> = Omit<T, 'idempotencyKey'>;

/** When a sentence is suggested: for a module of another level, for one from a grade on. */
export interface SuggestWhen {
  readonly otherLevel: boolean;
  readonly fromGrade: number | undefined;
}

/** A child whose reports the caller reads. */
export interface ReaderOf {
  readonly id: string;
  readonly name: string;
  readonly infoOnly: boolean;
}

/** A PDF from the server. */
export interface PdfFile {
  readonly data: Uint8Array;
  readonly fileName: string;
  readonly contentType: string;
}

/** Reads a file in its parts: one answer holds at most 256 KiB. */
async function whole(read: (offset: number) => Promise<{ part: YearReportFilePart | undefined }>): Promise<PdfFile> {
  const first = (await read(0)).part!;
  const data = new Uint8Array(first.size);
  data.set(first.data);
  for (let at = first.data.length; at < first.size;) {
    const next = (await read(at)).part!;
    if (next.data.length === 0 || next.sha256 !== first.sha256) throw new Error('the file is another one');
    data.set(next.data, at);
    at += next.data.length;
  }
  return { data, fileName: first.fileName, contentType: 'application/pdf' };
}

/** The answer of a command, unless it is taken back first: then the client sends it no more. */
function until<A>(call: Observable<A>, stop: AbortSignal): Promise<A> {
  return new Promise((resolve, reject) => {
    if (stop.aborted) {
      reject(new Error('taken back'));
      return;
    }
    const end = () => {
      sent.unsubscribe();
      reject(new Error('taken back'));
    };
    stop.addEventListener('abort', end, { once: true });
    const sent = call.subscribe({ next: resolve, error: reject, complete: () => reject(new Error('no answer')) });
    sent.add(() => stop.removeEventListener('abort', end));
  });
}

/**
 * The year report (milestone 6B): the templates of the school and the report of one child. `changes` moves with every change of a
 * template, of the settings and with every reload the stream asks for; `reports` also with every saved field, for the lists. A page
 * of one child follows her with `follow`.
 */
@Injectable()
export class LearningApi {
  private readonly client = inject(NG_GO_RPC_CLIENT);
  private readonly transport = this.client.createTransport();
  /** The device knows that it has no network, long before the client gives its silent socket up. */
  private readonly online = signal(true);
  /** While this is false no command is sent: nobody knows when its answer comes, or under whose name it would go. */
  readonly connected = computed(() => this.online() && this.client.connectionState() === ConnectionState.Connected);
  private readonly templatesOf = YearReportTemplateServiceDefinition;
  private readonly reportsOf = YearReportServiceDefinition;
  private readonly events = inject(EventStream, { optional: true });
  /** One attempt for each command: several texts of a page are saved side by side. */
  private readonly attempts = new Map<string, Attempt>();
  private session = new AbortController();
  readonly changes = signal(0);
  readonly reports = signal(0);
  /** Moves when an enrolment or a text about a module changed: the opening sentences and the drafts may be others now. */
  readonly modules = signal(0);
  /** The child whose report was opened last: the list goes back to her row. */
  opened = '';
  /** A text that could not be saved while the socket was away is sent when this moves (DraftField.resume). */
  readonly connects = injectConnects();

  constructor() {
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      this.events?.of(TEMPLATE).subscribe(bump),
      this.events?.of(SETTINGS_CHANGED).subscribe(bump),
      this.events?.snapshots.subscribe(bump),
      this.events?.of(REPORT).subscribe(() => this.reports.update((n) => n + 1)),
      // The last print is part of the list.
      this.events?.of(PRINT).subscribe(() => this.reports.update((n) => n + 1)),
      ...MODULES.map((type) => this.events?.of(type).subscribe(() => this.modules.update((n) => n + 1))),
    ];
    const view = inject(DOCUMENT).defaultView;
    const look = () => this.online.set(view?.navigator.onLine !== false);
    look();
    view?.addEventListener('online', look);
    view?.addEventListener('offline', look);
    inject(DestroyRef).onDestroy(() => {
      subs.forEach((s) => s?.unsubscribe());
      view?.removeEventListener('online', look);
      view?.removeEventListener('offline', look);
    });
  }

  /** Moves with every change of the report of one child, until `destroyed`. */
  follow(studentId: () => string, destroyed: DestroyRef) {
    const moves = signal(0);
    const sub = this.events?.of(REPORT).subscribe((e) => {
      if (YearReportChanged.decode(e.payload).studentId === studentId()) moves.update((n) => n + 1);
    });
    destroyed.onDestroy(() => sub?.unsubscribe());
    return moves.asReadonly();
  }

  /**
   * The person signs out: whatever still waits is taken back, so nothing of hers is sent under the next one's name, and the words of the
   * last commands are forgotten.
   */
  end(): void {
    this.session.abort();
    this.session = new AbortController();
    this.attempts.clear();
    this.opened = '';
  }

  /** Sends a command once per content: `send` gets the key. Without a connection it fails at once; `stop` takes it back while it waits. */
  private async once<A>(
    command: string,
    request: object,
    send: (idempotencyKey: string) => Observable<A>,
    stop?: AbortSignal,
    state = '',
  ): Promise<A> {
    if (!this.connected()) throw new Error('no connection');
    const session = this.session.signal;
    const attempt = this.attempts.get(command) ?? new Attempt();
    this.attempts.set(command, attempt);
    const answer = await until(
      send(attempt.keyFor(command, contentOf({ request, state }))),
      stop ? AbortSignal.any([session, stop]) : session,
    );
    attempt.done();
    return answer;
  }

  templates(): Promise<ListYearReportTemplatesResponse> {
    return firstValueFrom(
      this.transport.request(this.templatesOf, this.templatesOf.methods.listYearReportTemplates, {}),
    );
  }

  async template(templateId: string): Promise<YearReportTemplate> {
    const method = this.templatesOf.methods.getYearReportTemplate;
    return (await firstValueFrom(this.transport.request(this.templatesOf, method, { templateId }))).template!;
  }

  async create(request: {
    levelId: string;
    siteId: string;
    start: YearReportStart;
    language: string;
    copyFrom: string;
  }): Promise<string> {
    const method = this.templatesOf.methods.createYearReportTemplate;
    const answer = await this.once('create', request, (idempotencyKey) =>
      this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
    );
    return answer.templateId;
  }

  /** Saves what `change` names of a template; the rest stays. */
  saveTemplate(
    change: Partial<SaveYearReportTemplateRequest> & { templateId: string; rowVersion: bigint },
    stop?: AbortSignal,
  ): Promise<Saved> {
    const method = this.templatesOf.methods.saveYearReportTemplate;
    const request = {
      title: undefined,
      guide: undefined,
      enclosesOverview: undefined,
      enclosesYear: undefined,
      visibleFrom: undefined,
      signer: undefined,
      signLine: undefined,
      tellFamilies: false,
      ...change,
    };
    return this.once(
      'template',
      request,
      (idempotencyKey) => this.transport.request(this.templatesOf, method, { ...request, idempotencyKey }),
      stop,
    ).then(savedOf);
  }

  /** Saves the timeline of a template as a whole. */
  saveTimeline(request: Unkeyed<SaveYearReportTimelineRequest>): Promise<Saved> {
    const method = this.templatesOf.methods.saveYearReportTimeline;
    return this.once('timeline', request, (idempotencyKey) =>
      this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
    ).then(savedOf);
  }
  async deleteTemplate(templateId: string): Promise<void> {
    const method = this.templatesOf.methods.deleteYearReportTemplate;
    await this.once('delete', { templateId }, (idempotencyKey) =>
      this.transport.request(this.templatesOf, method, { idempotencyKey, templateId }),
    );
  }

  /** Saves the title of a section, or adds one; its ID and version. */
  saveSection(
    templateId: string,
    sectionId: string,
    title: string,
    rowVersion: bigint,
    stop?: AbortSignal,
  ): Promise<Saved & { sectionId: string }> {
    const method = this.templatesOf.methods.saveYearReportSection;
    const request = { templateId, sectionId, title, rowVersion };
    return this.once(
      `section ${sectionId}`,
      request,
      (idempotencyKey) => this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
      stop,
    ).then((a) => ({ ...savedOf(a), sectionId: a.sectionId }));
  }

  /** Saves what `change` names of a block, or adds one; its ID and version. */
  saveBlock(change: Partial<SaveYearReportBlockRequest>, stop?: AbortSignal): Promise<Saved & { blockId: string }> {
    const method = this.templatesOf.methods.saveYearReportBlock;
    const request = {
      blockId: '',
      sectionId: '',
      kind: 0,
      rowVersion: 0n,
      name: undefined,
      heading: undefined,
      beginsWith: undefined,
      text: undefined,
      maxLength: undefined,
      mayBeEmpty: undefined,
      responsible: undefined,
      people: undefined,
      moduleSettings: undefined,
      showsFeedback: undefined,
      ...change,
    };
    return this.once(
      `block ${request.blockId}`,
      request,
      (idempotencyKey) => this.transport.request(this.templatesOf, method, { ...request, idempotencyKey }),
      stop,
    ).then((a) => ({ ...savedOf(a), blockId: a.blockId }));
  }

  async move(templateId: string, part: YearReportPart, id: string, up: boolean, orderVersion: bigint): Promise<void> {
    const method = this.templatesOf.methods.moveYearReportPart;
    const request = { templateId, part, id, up, orderVersion };
    await this.once('move', request, (idempotencyKey) =>
      this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
    );
  }

  async archive(templateId: string, part: YearReportPart, id: string): Promise<void> {
    const method = this.templatesOf.methods.archiveYearReportPart;
    const request = { templateId, part, id };
    await this.once(
      `part ${id}`,
      request,
      (idempotencyKey) => this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
      undefined,
      'out',
    );
  }

  async restore(templateId: string, part: YearReportPart, id: string): Promise<void> {
    const method = this.templatesOf.methods.restoreYearReportPart;
    const request = { templateId, part, id };
    await this.once(
      `part ${id}`,
      request,
      (idempotencyKey) => this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
      undefined,
      'back',
    );
  }

  check(blockId: string, lines: string): Promise<{ lines: YearReportLine[]; tooMany: boolean }> {
    const method = this.templatesOf.methods.checkYearReportSentences;
    return firstValueFrom(this.transport.request(this.templatesOf, method, { blockId, lines }));
  }

  async addSentences(blockId: string, lines: string): Promise<number> {
    const method = this.templatesOf.methods.addYearReportSentences;
    const request = { blockId, lines };
    const answer = await this.once('sentences', request, (idempotencyKey) =>
      this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
    );
    return answer.added;
  }

  /** Saves a sentence, with the conditions of its suggestion. */
  async saveSentence(
    sentenceId: string,
    text: string,
    rowVersion: bigint,
    when: SuggestWhen,
    stop?: AbortSignal,
  ): Promise<Saved> {
    const method = this.templatesOf.methods.saveYearReportSentence;
    const request = {
      sentenceId,
      text,
      rowVersion,
      suggestOtherLevel: when.otherLevel,
      suggestFromGrade: when.fromGrade ?? -1,
    };
    const answer = await this.once(
      'sentence',
      request,
      (idempotencyKey) => this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
      stop,
    );
    return savedOf(answer);
  }

  /** Adds or changes a text suggestion of the running text, and releases it. */
  async saveSuggestion(request: Unkeyed<SaveYearReportTextSuggestionRequest>): Promise<void> {
    const method = this.templatesOf.methods.saveYearReportTextSuggestion;
    await this.once('suggestion', request, (idempotencyKey) =>
      this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
    );
  }

  people(templateId: string): Promise<GetYearReportPeopleResponse> {
    const method = this.templatesOf.methods.getYearReportPeople;
    return firstValueFrom(this.transport.request(this.templatesOf, method, { templateId }));
  }

  async saveTeam(request: {
    templateId: string;
    rowVersion: bigint;
    teachers: boolean;
    care: boolean;
    userIds: string[];
  }): Promise<void> {
    const method = this.templatesOf.methods.saveYearReportTeam;
    await this.once('team', request, (idempotencyKey) =>
      this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
    );
  }

  /** The reports that belong to the chosen view. */
  list(view: Role, academicYearId = ''): Promise<ListYearReportsResponse> {
    const method = this.reportsOf.methods.listYearReports;
    return firstValueFrom(this.transport.request(this.reportsOf, method, { academicYearId, view }));
  }

  async report(studentId: string, academicYearId = ''): Promise<YearReport> {
    const method = this.reportsOf.methods.getYearReport;
    return (await firstValueFrom(this.transport.request(this.reportsOf, method, { studentId, academicYearId })))
      .report!;
  }

  /** Saves a field; its new version. ABORTED "stale" when another person saved it since. */
  saveField(request: Unkeyed<SaveYearReportFieldRequest>, stop?: AbortSignal): Promise<Saved> {
    const method = this.reportsOf.methods.saveYearReportField;
    return this.once(
      `field ${request.studentId} ${JSON.stringify(request.key)}`,
      request,
      (idempotencyKey) => this.transport.request(this.reportsOf, method, { ...request, idempotencyKey }),
      stop,
    ).then(savedOf);
  }

  /** Adds a field to the report of one child, or changes it. */
  async saveExtra(request: Unkeyed<SaveYearReportExtraFieldRequest>): Promise<void> {
    const method = this.reportsOf.methods.saveYearReportExtraField;
    await this.once(`extra ${request.extraId}`, request, (idempotencyKey) =>
      this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
    );
  }

  async removeExtra(studentId: string, academicYearId: string, extraId: string, withText: boolean): Promise<void> {
    const method = this.reportsOf.methods.removeYearReportExtraField;
    const request = { studentId, academicYearId, extraId, withText };
    await this.once(`extra ${extraId}`, request, (idempotencyKey) =>
      this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
    );
  }

  /** Says what the coach did with the feedback of an offering. Two clicks after each other are two actions. */
  async markFeedback(
    studentId: string,
    academicYearId: string,
    moduleId: string,
    mark: YearReportFeedbackMark,
  ): Promise<void> {
    const method = this.reportsOf.methods.markYearReportFeedback;
    const request = { studentId, academicYearId, moduleId, mark };
    await this.once(`mark ${studentId} ${moduleId}`, request, (idempotencyKey) =>
      this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
    );
  }

  /** The caller's own fields about modules and offerings. */
  openFields(academicYearId = ''): Promise<ListOpenFieldsResponse> {
    const method = this.reportsOf.methods.listOpenFields;
    return firstValueFrom(this.transport.request(this.reportsOf, method, { academicYearId }));
  }

  /** The finished reports of a child, for her person page. */
  async ofStudent(studentId: string): Promise<StudentYearReport[]> {
    const method = this.reportsOf.methods.listStudentYearReports;
    return (await firstValueFrom(this.transport.request(this.reportsOf, method, { studentId }))).reports;
  }
  /** Gives a report to its second reader; `notes` tells one round from the next. */
  async handOn(studentId: string, academicYearId: string, notes: number): Promise<void> {
    const method = this.reportsOf.methods.handOnYearReport;
    const request = { studentId, academicYearId };
    await this.once(
      `reading ${studentId}`,
      request,
      (idempotencyKey) => this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
      undefined,
      `on ${notes}`,
    );
  }
  async closeReading(studentId: string, academicYearId: string): Promise<void> {
    const method = this.reportsOf.methods.closeYearReportReading;
    const request = { studentId, academicYearId };
    await this.once(
      `reading ${studentId}`,
      request,
      (idempotencyKey) => this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
      undefined,
      'done',
    );
  }
  /** Takes a report up again that she had read. */
  async reopenReading(studentId: string, academicYearId: string): Promise<void> {
    const method = this.reportsOf.methods.reopenYearReportReading;
    const request = { studentId, academicYearId };
    await this.once(
      `reading ${studentId}`,
      request,
      (idempotencyKey) => this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
      undefined,
      'again',
    );
  }
  /** Writes a note, or takes one out with an empty text. */
  async saveNote(request: Unkeyed<SaveYearReportNoteRequest>): Promise<void> {
    const method = this.reportsOf.methods.saveYearReportNote;
    await this.once(`note ${request.studentId} ${request.noteId}`, request, (idempotencyKey) =>
      this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
    );
  }
  async tickNote(studentId: string, academicYearId: string, noteId: string, done: boolean): Promise<void> {
    const method = this.reportsOf.methods.tickYearReportNote;
    const request = { studentId, academicYearId, noteId, done };
    await this.once(`note ${studentId} ${noteId}`, request, (idempotencyKey) =>
      this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
    );
  }
  /** Chooses who reads the reports of a coach. */
  async savePair(request: Unkeyed<SaveYearReportReaderRequest>): Promise<void> {
    const method = this.templatesOf.methods.saveYearReportReader;
    await this.once('pair', request, (idempotencyKey) =>
      this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
    );
  }
  /** Reminds the people of a field; once a day. */
  async remind(studentId: string, academicYearId: string, key: YearReportFieldKey): Promise<void> {
    const method = this.reportsOf.methods.remindYearReportField;
    const request = { studentId, academicYearId, key };
    await this.once(`remind ${studentId} ${JSON.stringify(key)}`, request, (idempotencyKey) =>
      this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
    );
  }
  /** Gives a report another template. */
  async switchTemplate(studentId: string, academicYearId: string, templateId: string): Promise<void> {
    const method = this.reportsOf.methods.switchYearReportTemplate;
    const request = { studentId, academicYearId, templateId };
    await this.once(`switch ${studentId}`, request, (idempotencyKey) =>
      this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
    );
  }
  /** Saves the description of an offering for all children. */
  async saveGeneral(
    request: { moduleId: string; academicYearId: string; rowVersion: bigint; text: string },
    stop?: AbortSignal,
  ): Promise<Saved> {
    const method = this.reportsOf.methods.saveGeneralDescription;
    const answer = await this.once(
      `general ${request.moduleId}`,
      request,
      (idempotencyKey) => this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
      stop,
    );
    return savedOf(answer);
  }

  /** The report as it would be finished now: the PDF with *Entwurf*, what is empty, who will read it. */
  preview(studentId: string, academicYearId: string): Promise<PreviewYearReportResponse> {
    const method = this.reportsOf.methods.previewYearReport;
    return firstValueFrom(this.transport.request(this.reportsOf, method, { studentId, academicYearId }));
  }

  /** Finishes a report. ABORTED "stale" when it is not the one of the preview any more, FAILED_PRECONDITION "gaps" without a reason. */
  async finish(request: Unkeyed<FinishYearReportRequest>): Promise<void> {
    const method = this.reportsOf.methods.finishYearReport;
    await this.once(`finish ${request.studentId}`, request, (idempotencyKey) =>
      this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
    );
  }

  /** Begins a correction of a version. */
  async correct(studentId: string, academicYearId: string, version: number): Promise<void> {
    const method = this.reportsOf.methods.correctYearReport;
    const request = { studentId, academicYearId };
    await this.once(
      `correct ${studentId}`,
      request,
      (idempotencyKey) => this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
      undefined,
      `${version}`,
    );
  }

  /** Chooses whether the open correction takes the earlier versions back from the family. */
  async withdraw(studentId: string, academicYearId: string, withdrawsEarlier: boolean): Promise<void> {
    const method = this.reportsOf.methods.setYearReportWithdrawal;
    const request = { studentId, academicYearId, withdrawsEarlier };
    await this.once(`withdraw ${studentId}`, request, (idempotencyKey) =>
      this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
    );
  }

  /** The PDF of a finished version, in the view that asks. */
  reportFile(studentId: string, academicYearId: string, version: number, view: Role): Promise<PdfFile> {
    const method = this.reportsOf.methods.getYearReportFile;
    return whole((offset) =>
      firstValueFrom(
        this.transport.request(this.reportsOf, method, { studentId, academicYearId, version, offset, view }),
      ),
    );
  }

  /** The children whose reports she reads, also those without one: her links with custody, academic view or for information. */
  async children(): Promise<ReaderOf[]> {
    const family = FamilyServiceDefinition;
    const answer = await firstValueFrom(this.transport.request(family, family.methods.listMyChildren, {}));
    return answer.children
      .filter((c) => c.seesTimetable)
      .map((c) => ({ id: c.studentId, name: c.firstName, infoOnly: c.infoOnly }));
  }

  /** The finished reports of the family. */
  mine(): Promise<ListMyYearReportsResponse> {
    return firstValueFrom(this.transport.request(this.reportsOf, this.reportsOf.methods.listMyYearReports, {}));
  }

  /** A finished report as the family reads it; version 0 is the last one. */
  finished(studentId: string, academicYearId: string, version: number): Promise<GetFinishedYearReportResponse> {
    const method = this.reportsOf.methods.getFinishedYearReport;
    return firstValueFrom(this.transport.request(this.reportsOf, method, { studentId, academicYearId, version }));
  }

  /** Asks for a print; `last` is the one she had: the same asked again after it is another action. */
  async requestPrint(request: Unkeyed<RequestYearReportPrintRequest>, last: string): Promise<void> {
    const method = this.reportsOf.methods.requestYearReportPrint;
    await this.once(
      'print',
      request,
      (idempotencyKey) => this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
      undefined,
      last,
    );
  }

  printFile(printId: string): Promise<PdfFile> {
    const method = this.reportsOf.methods.getYearReportPrintFile;
    return whole((offset) => firstValueFrom(this.transport.request(this.reportsOf, method, { printId, offset })));
  }

  async setFirstNameForm(studentId: string, firstName: boolean): Promise<void> {
    const method = this.reportsOf.methods.setFirstNameForm;
    const request = { studentId, firstName };
    await this.once('tick', request, (idempotencyKey) =>
      this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
    );
  }

  /** Clicks the note about a changed name away; `state` tells one note from the next. */
  async seeFacts(studentId: string, academicYearId: string, state: string): Promise<void> {
    const method = this.reportsOf.methods.seeYearReportFacts;
    const request = { studentId, academicYearId };
    await this.once(
      'facts',
      request,
      (idempotencyKey) => this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
      undefined,
      state,
    );
  }
}
