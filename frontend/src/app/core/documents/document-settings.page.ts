import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  DocumentFrequency,
  DocumentKind,
  DocumentOffice,
  DocumentScope,
  GetDocumentSettingsResponse,
} from '../../../gen/schulkern/core/v1/documents';
import type { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { StepUp, StepUpCancelled } from '../auth/step-up';
import { BackLink } from '../back-link';
import { focusAfterRender } from '../focus';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { GRADES, STAFF_ROLES, checked, gradePick, numericDate, parseDate, value } from '../people/labels';
import { ROLE_KEYS } from '../shell/shell';
import { SaveNote } from '../settings/save-note';
import { DocumentRefused, DocumentsApi, refused } from './documents.api';

/** What becomes of a document that is deleted. */
type Handling = 'bin' | 'archive' | 'atOnce';

/** A kind while it is changed: the numbers and days as they are typed. */
interface Draft {
  readonly kind: DocumentKind;
  readonly handling: Handling;
  readonly everyYears: string;
  readonly warnDays: string;
  readonly keptYears: string;
  readonly sendOn: string;
  readonly dueOn: string;
  readonly remindDays: string;
  readonly dropFile: boolean;
  readonly key: string;
  readonly touched: boolean;
}

/** The lists of the scope that are ticked. */
type Ticked = 'siteIds' | 'levelIds' | 'classNames' | 'studentIds' | 'userIds';

/** What the server or the page finds wrong. */
const PROBLEMS: Readonly<Record<string, I18nKey>> = {
  name: 'documents.set.problem.name',
  every_years: 'documents.set.problem.everyYears',
  warn_days: 'documents.set.problem.warnDays',
  kept_years: 'documents.set.problem.keptYears',
  scope: 'documents.set.problem.scope',
  send_on: 'documents.refused.day',
  due_on: 'documents.set.problem.dueOn',
  remind_days: 'documents.set.problem.remindDays',
  notice_text: 'documents.set.problem.text',
  archived: 'documents.set.problem.archived',
  in_use: 'documents.set.problem.inUse',
};

const number = (text: string): number => (/^\d{1,3}$/.test(text.trim()) ? Number(text) : -1);

/**
 * *Dokumente* in the school settings (boards DocumentSettings, DocumentSettingsPhone; slices 9B.47, 9B.48; REQ-CUST-GOV-086, -089; UJ-17.S203, S206): which documents the school keeps, from
 * whom, how often, who reads and checks them, how long they stay, and the letter about each.
 */
@Component({
  selector: 'sk-document-settings',
  imports: [BackLink, Button, Chip, DateDots, Field, Icon, Input, LeaveQuestion, PeopleSearch, RouterLink, SaveNote],
  providers: [Leave],
  templateUrl: './document-settings.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DocumentSettingsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DocumentsApi);
  private readonly stepUp = inject(StepUp);
  private readonly leave = inject(Leave);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly Years = DocumentFrequency.DOCUMENT_FREQUENCY_YEARS;
  protected readonly Until = DocumentFrequency.DOCUMENT_FREQUENCY_UNTIL;
  protected readonly frequencies = [
    { id: DocumentFrequency.DOCUMENT_FREQUENCY_ONCE, key: 'documents.set.often.once' },
    { id: DocumentFrequency.DOCUMENT_FREQUENCY_YEARLY, key: 'documents.set.often.yearly' },
    { id: DocumentFrequency.DOCUMENT_FREQUENCY_YEARS, key: 'documents.set.often.years' },
    { id: DocumentFrequency.DOCUMENT_FREQUENCY_UNTIL, key: 'documents.set.often.until' },
  ] as const;
  protected readonly offices = [
    { id: DocumentOffice.DOCUMENT_OFFICE_CHECKS, key: 'documents.set.office.checks' },
    { id: DocumentOffice.DOCUMENT_OFFICE_READS, key: 'documents.set.office.reads' },
    { id: DocumentOffice.DOCUMENT_OFFICE_NONE, key: 'documents.set.office.none' },
  ] as const;
  protected readonly handlings = [
    { id: 'bin', key: 'documents.set.handling.bin' },
    { id: 'archive', key: 'documents.set.handling.archive' },
    { id: 'atOnce', key: 'documents.set.handling.atOnce' },
  ] as const;

  protected readonly data = signal<GetDocumentSettingsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly draft = signal<Draft | undefined>(undefined);
  protected readonly removing = signal('');
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  protected readonly problem = signal('');
  protected readonly stale = signal(false);
  /** How many documents the next night deletes for good with what is typed; she is asked before it is saved. */
  protected readonly deletes = signal(0);
  protected readonly search = new ListSearch();
  private readonly children = signal<readonly { id: string; name: string; className: string }[]>([]);
  private latest = 0;

  protected readonly groups = computed(() => [
    { id: 'children', key: 'documents.team.children' as const, rows: this.rows(false) },
    { id: 'team', key: 'documents.team.title' as const, rows: this.rows(true) },
  ]);
  private rows(team: boolean) {
    return (this.data()?.kinds ?? [])
      .filter((k) => k.team === team)
      .map((kind) => ({
        kind,
        meta: [
          this.i18n.t(kind.required ? 'documents.set.required' : 'documents.set.ifThere'),
          this.often(kind),
          this.i18n.t(kind.documents === 1 ? 'documents.set.count.one' : 'documents.set.count.other', {
            n: kind.documents,
          }),
        ].join(' · '),
      }));
  }
  protected readonly roles = STAFF_ROLES.map((id) => ({ id, key: ROLE_KEYS[id]! }));
  protected readonly grades = computed(() => GRADES.map((g) => ({ id: g, name: gradePick(this.i18n, g) })));
  protected readonly classes = computed(() => {
    // A class that is chosen and has nobody any more can still be taken back.
    const all = new Set([...(this.data()?.classNames ?? []), ...(this.draft()?.kind.scope?.classNames ?? [])]);
    return [...all].map((name) => ({ id: name, name }));
  });
  private readonly choice = computed(() =>
    this.draft()?.kind.team
      ? (this.data()?.team ?? []).map((x) => ({ id: x.id, name: x.name, className: '' }))
      : this.children(),
  );
  protected readonly found = computed(() => this.search.find(this.choice(), (c) => [c.name, c.className]));
  protected readonly of = computed(() => this.choice().length);

  constructor() {
    effect(() => {
      this.api.changed();
      untracked(() => void this.load());
    });
    this.leave.watch({ dirty: () => !!this.draft()?.touched, discard: () => this.draft.set(undefined) });
  }

  mayLeave(): boolean | Promise<boolean> {
    return this.leave.mayLeave();
  }

  private often(kind: DocumentKind): string {
    const key = this.frequencies.find((f) => f.id === kind.frequency)?.key ?? 'documents.set.often.once';
    return kind.frequency === this.Years
      ? this.i18n.t('documents.set.everyN', { n: kind.everyYears })
      : this.i18n.t(key);
  }

  /** Reads the settings. What is being changed stays as it is; saving it says that somebody else saved. */
  protected async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const data = await this.api.settings();
      if (mine !== this.latest) return;
      this.data.set(data);
      this.failed.set(false);
    } catch (error) {
      console.warn('the kinds of documents did not load', error);
      if (mine === this.latest) this.failed.set(true);
    }
  }

  private clear(): void {
    this.saved.set('');
    this.problem.set('');
    this.stale.set(false);
    this.deletes.set(0);
    this.removing.set('');
  }

  protected async edit(from?: DocumentKind): Promise<void> {
    if (this.draft()?.touched && !(await this.leave.mayLeave())) return;
    this.clear();
    const kind =
      from ??
      DocumentKind.fromPartial({
        required: true,
        frequency: DocumentFrequency.DOCUMENT_FREQUENCY_ONCE,
        warnDays: 60,
        bin: true,
        office: DocumentOffice.DOCUMENT_OFFICE_CHECKS,
        keptYears: 1,
        scope: {},
        letter: {},
      });
    this.draft.set({
      kind,
      handling: kind.archive ? 'archive' : kind.bin ? 'bin' : 'atOnce',
      everyYears: kind.everyYears ? `${kind.everyYears}` : '',
      warnDays: `${kind.warnDays}`,
      keptYears: kind.keptYears === undefined ? '' : `${kind.keptYears}`,
      sendOn: numericDate(kind.letter?.sendOn),
      dueOn: numericDate(kind.letter?.dueOn),
      remindDays: kind.letter?.remindDays ? `${kind.letter.remindDays}` : '',
      dropFile: false,
      key: crypto.randomUUID(),
      touched: false,
    });
    if (kind.scope?.onlyPeople && !kind.team) void this.readChildren();
    focusAfterRender(this.injector, this.host, '[data-e2e="documents.set.name"]');
  }

  protected close(): void {
    this.clear();
    this.draft.set(undefined);
  }

  protected type(change: Partial<Omit<Draft, 'key' | 'touched' | 'kind'>>): void {
    this.draft.update((d) => (d ? { ...d, ...change, key: crypto.randomUUID(), touched: true } : d));
    this.problem.set('');
    this.deletes.set(0);
  }

  protected handle(id: string): void {
    this.type({ handling: this.handlings.find((h) => h.id === id)?.id ?? 'bin' });
  }

  protected set(change: Partial<DocumentKind>): void {
    const d = this.draft();
    if (d) {
      this.draft.set({ ...d, kind: { ...d.kind, ...change } });
      this.type({});
    }
  }

  protected letter(text: string): void {
    const letter = this.draft()?.kind.letter;
    if (letter) this.set({ letter: { ...letter, text } });
  }

  private scope(change: Partial<NonNullable<DocumentKind['scope']>>): void {
    const scope = this.draft()?.kind.scope;
    if (scope) this.set({ scope: { ...scope, ...change } });
  }

  protected tick(list: Ticked, id: string, on: boolean): void {
    const now = this.draft()?.kind.scope?.[list] ?? [];
    this.scope({ [list]: on ? [...now, id] : now.filter((x) => x !== id) });
  }

  /** A new kind for the children or the team: whom it was for and who reads it belongs to the other. */
  protected forTeam(team: boolean): void {
    this.set({
      team,
      scope: DocumentScope.fromPartial({}),
      office: team ? DocumentOffice.DOCUMENT_OFFICE_NONE : DocumentOffice.DOCUMENT_OFFICE_CHECKS,
      coachReads: false,
      teamReads: false,
    });
  }

  protected tickRole(role: Role, on: boolean): void {
    const now = this.draft()?.kind.scope?.roles ?? [];
    this.scope({ roles: on ? [...now, role] : now.filter((x) => x !== role) });
  }

  protected tickGrade(grade: number, on: boolean): void {
    const now = this.draft()?.kind.scope?.grades ?? [];
    this.scope({ grades: on ? [...now, grade] : now.filter((x) => x !== grade) });
  }

  protected single(on: boolean): void {
    this.scope({ onlyPeople: on });
    if (on && !this.draft()?.kind.team && this.children().length === 0) void this.readChildren();
  }

  private async readChildren(): Promise<void> {
    try {
      const { people } = await this.api.states(false);
      this.children.set(
        people
          .map((p) => ({ id: p.studentId, name: `${p.lastName} ${p.firstName}`, className: p.className }))
          .sort((a, b) => a.name.localeCompare(b.name, this.i18n.locale())),
      );
    } catch (error) {
      console.warn('the children did not load', error);
      this.problem.set(this.i18n.t('documents.unloaded'));
    }
  }

  /** The kind as it is typed, or the field that is wrong. */
  private wanted(d: Draft): DocumentKind | string {
    const everyYears = d.kind.frequency === this.Years ? number(d.everyYears) : 0;
    const [warnDays, keptYears] = [number(d.warnDays), d.keptYears.trim() ? number(d.keptYears) : undefined];
    const [sendOn, dueOn] = [parseDate(d.sendOn), parseDate(d.dueOn)];
    const remindDays = d.remindDays.trim() ? number(d.remindDays) : 0;
    if (everyYears < 0) return 'every_years';
    if (warnDays < 0) return 'warn_days';
    if (keptYears !== undefined && keptYears < 0) return 'kept_years';
    if (d.sendOn.trim() && !sendOn) return 'send_on';
    if (d.dueOn.trim() && !dueOn) return 'due_on';
    if (remindDays < 0) return 'remind_days';
    return {
      ...d.kind,
      everyYears,
      warnDays,
      keptYears,
      archive: d.handling === 'archive',
      bin: d.handling === 'bin',
      letter: { ...d.kind.letter!, sendOn, dueOn, remindDays },
    };
  }

  private refuse(error: unknown): void {
    if (error instanceof StepUpCancelled) return;
    console.warn('the kind of document was not saved', error);
    this.stale.set(refused(error, GrpcStatus.ABORTED));
    if (error instanceof DocumentRefused) {
      const key = error.problem === 'size' ? 'documents.refused.size' : 'documents.refused.type';
      this.problem.set(this.i18n.t(error.problem === 'other' ? 'documents.failed' : key));
      return;
    }
    const said = error instanceof GrpcError ? PROBLEMS[error.message] : undefined;
    const taken = refused(error, GrpcStatus.ALREADY_EXISTS);
    const stale = this.stale() ? 'documents.set.stale' : undefined;
    this.problem.set(this.i18n.t(stale ?? (taken ? 'documents.set.problem.taken' : (said ?? 'documents.failed'))));
  }

  protected async save(): Promise<void> {
    const d = this.draft();
    if (!d || this.busy()) return;
    const confirmed = this.deletes();
    this.clear();
    const kind = this.wanted(d);
    if (typeof kind === 'string') {
      this.problem.set(this.i18n.t(PROBLEMS[kind]!));
      return;
    }
    this.busy.set(true);
    try {
      const answer = await this.stepUp.run(
        () => this.api.saveKind(d.key, kind, d.dropFile, confirmed),
        'documents.stepup',
      );
      if (answer.deletes > 0) {
        if (this.draft() === d) this.deletes.set(answer.deletes);
        return;
      }
      await this.load();
      if (this.draft() === d) await this.shown(answer.kind!);
      this.saved.set(this.i18n.t('documents.set.saved'));
    } catch (error) {
      this.refuse(error);
    } finally {
      this.busy.set(false);
    }
  }

  /** The form goes on with what is saved, so the file of the letter can follow. */
  private async shown(kind: DocumentKind): Promise<void> {
    this.draft.set(undefined);
    await this.edit(kind);
  }

  protected async reload(): Promise<void> {
    const id = this.draft()?.kind.kindId;
    this.close();
    await this.load();
    const kind = this.data()?.kinds.find((k) => k.kindId === id);
    if (kind) await this.edit(kind);
  }

  protected async upload(event: Event): Promise<void> {
    const box = event.target as HTMLInputElement;
    const file = box.files?.[0];
    box.value = '';
    const d = this.draft();
    if (!file || !d || d.touched || this.busy()) return;
    this.clear();
    this.busy.set(true);
    try {
      await this.stepUp.run(() => this.api.sendLetterFile(d.kind.kindId, file), 'documents.stepup');
      await this.load();
      const now = this.data()?.kinds.find((k) => k.kindId === d.kind.kindId);
      if (now && this.draft() === d) await this.shown(now);
      this.saved.set(this.i18n.t('documents.set.saved'));
    } catch (error) {
      this.refuse(error);
    } finally {
      this.busy.set(false);
    }
  }

  protected async remove(kind: DocumentKind): Promise<void> {
    if (this.busy()) return;
    const key = crypto.randomUUID();
    this.clear();
    this.busy.set(true);
    try {
      await this.stepUp.run(() => this.api.removeKind(key, kind.kindId), 'documents.stepup');
      await this.load();
      this.saved.set(this.i18n.t('documents.set.removed'));
    } catch (error) {
      this.refuse(error);
    } finally {
      this.busy.set(false);
    }
  }
}
