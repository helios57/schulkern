import { DOCUMENT, DestroyRef, Injectable, computed, inject, signal } from '@angular/core';
import { ConnectionState, GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { Observable, firstValueFrom } from 'rxjs';
import {
  GetYearReportPeopleResponse,
  ListYearReportTemplatesResponse,
  SaveYearReportBlockRequest,
  SaveYearReportTemplateRequest,
  YearReportLine,
  YearReportPart,
  YearReportStart,
  YearReportTemplate,
  YearReportTemplateServiceDefinition,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import {
  ListYearReportsResponse,
  SaveYearReportFieldRequest,
  YearReport,
  YearReportChanged,
  YearReportServiceDefinition,
} from '../../../gen/schulkern/learning/v1/year_report';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Attempt, contentOf } from '../../core/rpc/attempt';
import { injectConnects } from '../../core/rpc/connects';
import { EventStream } from '../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../core/rpc/session.store';

/** The live events of the feature: IDs only, the pages load again. */
const REPORT = 'schulkern.learning.v1.YearReportChanged';
const TEMPLATE = 'schulkern.learning.v1.YearReportTemplateChanged';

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
  ): Promise<A> {
    if (!this.connected()) throw new Error('no connection');
    const session = this.session.signal;
    const attempt = this.attempts.get(command) ?? new Attempt();
    this.attempts.set(command, attempt);
    const answer = await until(
      send(attempt.keyFor(command, contentOf(request))),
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
  }): Promise<string> {
    const method = this.templatesOf.methods.createYearReportTemplate;
    const answer = await this.once('create', request, (idempotencyKey) =>
      this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
    );
    return answer.templateId;
  }

  saveTemplate(request: Unkeyed<SaveYearReportTemplateRequest>, stop?: AbortSignal): Promise<Saved> {
    const method = this.templatesOf.methods.saveYearReportTemplate;
    return this.once(
      'template',
      request,
      (idempotencyKey) => this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
      stop,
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
    await this.once('archive', request, (idempotencyKey) =>
      this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
    );
  }

  async restore(templateId: string, part: YearReportPart, id: string): Promise<void> {
    const method = this.templatesOf.methods.restoreYearReportPart;
    const request = { templateId, part, id };
    await this.once('restore', request, (idempotencyKey) =>
      this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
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

  async saveSentence(sentenceId: string, text: string, rowVersion: bigint, stop?: AbortSignal): Promise<Saved> {
    const method = this.templatesOf.methods.saveYearReportSentence;
    const request = { sentenceId, text, rowVersion };
    const answer = await this.once(
      'sentence',
      request,
      (idempotencyKey) => this.transport.request(this.templatesOf, method, { idempotencyKey, ...request }),
      stop,
    );
    return savedOf(answer);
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

  async setFirstNameForm(studentId: string, firstName: boolean): Promise<void> {
    const method = this.reportsOf.methods.setFirstNameForm;
    const request = { studentId, firstName };
    await this.once('tick', request, (idempotencyKey) =>
      this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
    );
  }

  async seeFacts(studentId: string, academicYearId: string): Promise<void> {
    const method = this.reportsOf.methods.seeYearReportFacts;
    const request = { studentId, academicYearId };
    await this.once('facts', request, (idempotencyKey) =>
      this.transport.request(this.reportsOf, method, { idempotencyKey, ...request }),
    );
  }
}
