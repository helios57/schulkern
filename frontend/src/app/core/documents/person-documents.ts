import { DOCUMENT, NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  DocumentMark,
  DocumentState,
  DocumentStatus,
  PersonDocuments,
  SchoolDocument,
} from '../../../gen/schulkern/core/v1/documents';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { StepUp, StepUpCancelled } from '../auth/step-up';
import { focusAfterRender } from '../focus';
import { I18n, I18nKey } from '../i18n/i18n';
import { numericDate, parseDate, value, zurichDay } from '../people/labels';
import { saveFile } from '../save-file';
import { DocumentRefused, DocumentsApi, Owner, idOf, refused } from './documents.api';
import { statusLook } from './status';

/** What a form of the page does: it is one of them at a time. */
type Action = 'send' | 'return' | 'delete' | 'correct' | 'unneeded' | 'paper' | 'gone';

/** What somebody types, bound to the kind and the document it is about: a live change never resets it. */
interface Draft {
  readonly action: Action;
  readonly kindId: string;
  readonly documentId: string;
  readonly text: string;
  readonly day: string;
  readonly until: string;
  /** The person a document belongs to; "" blocks it. */
  readonly to: string;
  readonly key: string;
  readonly touched: boolean;
}

/** Somebody that a document can be moved to. */
interface Person {
  readonly id: string;
  readonly name: string;
}

const REFUSED: Readonly<Record<DocumentRefused['problem'], I18nKey>> = {
  type: 'documents.refused.type',
  size: 'documents.refused.size',
  too_many: 'documents.refused.tooMany',
  day: 'documents.refused.day',
  other: 'documents.failed',
};

/** What a text about a family is for a member of the team. */
const FOR_TEAM: Partial<Record<I18nKey, I18nKey>> = {
  'documents.internal': 'documents.team.internal',
  'documents.none': 'documents.team.none',
  'documents.unneeded.help': 'documents.team.unneeded.help',
  'documents.return.help': 'documents.team.return.help',
  'documents.done.returned': 'documents.team.done.returned',
};

const DONE: Readonly<Record<Action, I18nKey>> = {
  send: 'documents.done.sent',
  return: 'documents.done.returned',
  delete: 'documents.done.deleted',
  correct: 'documents.done.corrected',
  unneeded: 'documents.done.noted',
  paper: 'documents.done.noted',
  gone: 'documents.done.deleted',
};

const iso = (d: LocalDate | undefined) =>
  d ? `${d.year}-${String(d.month).padStart(2, '0')}-${String(d.day).padStart(2, '0')}` : '';

/**
 * The documents of one person, kind by kind (boards SchoolDocuments, ChildDocuments; slices 9B.47, 9B.48; REQ-CUST-GOV-086, -087, -089; UJ-17.S200, S201, S204): the status, what lies there,
 * what an earlier year left, and what the reader may do. The family, or the member of the team herself, sends, the office checks, notes and deletes, the school leadership restores and corrects. The page
 * around it reads the documents and gives them anew after `changed`.
 */
@Component({
  selector: 'sk-person-documents',
  imports: [Button, Chip, DateDots, Field, Icon, Input, NgTemplateOutlet, RouterLink],
  templateUrl: './person-documents.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PersonDocumentsView {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DocumentsApi);
  private readonly stepUp = inject(StepUp);
  private readonly document = inject(DOCUMENT);
  private readonly injector = inject(Injector);
  private readonly host: HTMLElement = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly value = value;
  protected readonly date = numericDate;
  protected readonly look = statusLook;
  protected readonly max = 300;

  readonly person = input.required<PersonDocuments>();
  /** Her guardian or she herself reads it: no second factor is asked for. */
  readonly family = input(false);
  readonly changed = output<void>();

  protected readonly draft = signal<Draft | null>(null);
  protected readonly working = signal(false);
  protected readonly sending = signal(false);
  /** The kind that the last answer is about, and what became of it. */
  protected readonly about = signal('');
  protected readonly done = signal('');
  protected readonly problem = signal('');
  protected readonly others = signal<readonly Person[]>([]);

  protected readonly kinds = computed(() =>
    this.person().states.map((s) => ({
      state: s,
      look: statusLook(s.status),
      current: s.documents.filter((d) => d.current || !d.checkedAt),
      other: s.documents.filter((d) => !d.current && d.checkedAt),
      noted: s.status === DocumentStatus.DOCUMENT_STATUS_NOT_NEEDED || !!s.paperOn,
    })),
  );

  constructor() {
    // Another person: nothing of the one before stays.
    let shown = '';
    effect(() => {
      const id = idOf(this.person());
      untracked(() => {
        if (shown && shown !== id) {
          this.draft.set(null);
          this.quiet();
        }
        shown = id;
      });
    });
  }

  /** Whose documents these are, as a request names her. */
  private owner(): Owner {
    const { studentId, userId } = this.person();
    return { studentId, userId };
  }

  /** The key of the text for a member of the team where it speaks of a family. */
  protected wording(key: I18nKey): I18nKey {
    return (this.person().userId && FOR_TEAM[key]) || key;
  }

  /** Something is typed or on its way that was not saved: the page asks before she goes. */
  typed(): boolean {
    return !!this.draft()?.touched || this.sending();
  }

  close(): void {
    const d = this.draft();
    this.draft.set(null);
    this.problem.set('');
    if (d) focusAfterRender(this.injector, this.host, `[data-kind="${d.kindId}"] button`);
  }

  private quiet(): void {
    this.about.set('');
    this.done.set('');
    this.problem.set('');
  }

  protected is(action: Action, kindId: string, documentId = ''): boolean {
    const d = this.draft();
    return d?.action === action && d.kindId === kindId && d.documentId === documentId;
  }

  protected begin(action: Action, state: DocumentState, doc?: SchoolDocument): void {
    this.quiet();
    this.draft.set({
      action,
      kindId: state.kindId,
      documentId: doc?.documentId ?? '',
      text: '',
      day: '',
      until: '',
      to: '',
      key: crypto.randomUUID(),
      touched: false,
    });
    focusAfterRender(this.injector, this.host, '[data-form] textarea, [data-form] input, [data-form] button');
    if (action === 'correct' && this.others().length === 0) void this.readOthers();
  }

  /** Whom a document can be moved to. */
  private async readOthers(): Promise<void> {
    try {
      const { people } = await this.api.states(!!this.person().userId);
      this.others.set(
        people
          .map((p) => ({
            id: idOf(p),
            name: `${p.lastName} ${p.firstName}${p.className ? `, ${p.className}` : ''}`,
          }))
          .sort((a, b) => a.name.localeCompare(b.name, this.i18n.locale())),
      );
    } catch (error) {
      console.warn('the people did not load', error);
      this.problem.set(this.i18n.t('documents.failed'));
    }
  }

  protected type(change: Partial<Pick<Draft, 'text' | 'day' | 'until' | 'to'>>): void {
    // Other content is another command.
    this.draft.update((d) => (d ? { ...d, ...change, touched: true, key: crypto.randomUUID() } : d));
  }

  /** Runs what changes or opens something, one after the other, and says what became of it. */
  private async work(kindId: string, command: () => Promise<void>, done: I18nKey | null): Promise<boolean> {
    if (this.working()) return false;
    const id = idOf(this.person());
    const here = () => id === idOf(this.person());
    this.quiet();
    this.about.set(kindId);
    this.working.set(true);
    try {
      await (this.family() ? command() : this.stepUp.run(command, 'documents.stepup'));
      if (!here()) return false;
      if (done) {
        this.done.set(this.i18n.t(this.wording(done)));
        this.changed.emit();
      }
      return true;
    } catch (error) {
      if (!here() || error instanceof StepUpCancelled) return false;
      console.warn('a document was not handled', error);
      this.problem.set(this.i18n.t(why(error)));
      if (refused(error, GrpcStatus.NOT_FOUND) || refused(error, GrpcStatus.FAILED_PRECONDITION, 'checked'))
        this.changed.emit();
      return false;
    } finally {
      this.working.set(false);
    }
  }

  protected open(state: DocumentState, doc: SchoolDocument): Promise<boolean> {
    const owner = this.owner();
    return this.work(
      state.kindId,
      async () => saveFile(this.document, await this.api.open(owner, doc.documentId)),
      null,
    );
  }

  protected openLetter(state: DocumentState): Promise<boolean> {
    return this.work(state.kindId, async () => saveFile(this.document, await this.api.openLetter(state.kindId)), null);
  }

  protected check(state: DocumentState, doc: SchoolDocument): Promise<boolean> {
    const [key, owner] = [crypto.randomUUID(), this.owner()];
    return this.work(state.kindId, () => this.api.check(key, owner, doc.documentId), 'documents.done.checked');
  }

  protected restore(state: DocumentState, doc: SchoolDocument): Promise<boolean> {
    const [key, owner] = [crypto.randomUUID(), this.owner()];
    return this.work(state.kindId, () => this.api.settle(key, owner, doc.documentId, true), 'documents.done.restored');
  }

  protected takeBack(state: DocumentState): Promise<boolean> {
    const [idempotencyKey, owner] = [crypto.randomUUID(), this.owner()];
    const mark = DocumentMark.DOCUMENT_MARK_UNSPECIFIED;
    const request = { idempotencyKey, ...owner, kindId: state.kindId, mark, reason: '', day: undefined };
    return this.work(
      state.kindId,
      () => this.api.mark({ ...request, validUntil: undefined }),
      'documents.done.takenBack',
    );
  }

  /** A day as it is typed; an empty one is none, anything else that is no day is refused here. */
  private days(d: Draft, state: DocumentState): { day?: LocalDate; until?: LocalDate } | null {
    const [day, until] = [parseDate(d.day), parseDate(d.until)];
    const bad = (d.day.trim() && !day) || (state.needsUntil && !until) || (d.action === 'paper' && !day);
    if (!bad) return { day, until };
    this.about.set(d.kindId);
    this.problem.set(this.i18n.t('documents.refused.day'));
    return null;
  }

  protected async upload(state: DocumentState, event: Event): Promise<void> {
    const box = event.target as HTMLInputElement;
    const file = box.files?.[0];
    // The same file again is a choice too.
    box.value = '';
    if (!file || this.working()) return;
    const draft = this.draft();
    const days = draft?.action === 'send' && draft.kindId === state.kindId ? this.days(draft, state) : {};
    if (!days) return;
    const to = {
      ...this.owner(),
      kindId: state.kindId,
      day: iso(days.day),
      until: iso(days.until),
    };
    this.sending.set(true);
    const sent = await this.work(
      state.kindId,
      () => this.api.send(to, file),
      this.family() ? 'documents.done.sent' : 'documents.done.filed',
    );
    this.sending.set(false);
    if (sent && this.draft() === draft) this.draft.set(null);
  }

  protected async save(state: DocumentState): Promise<void> {
    const d = this.draft();
    if (!d) return;
    const { key: idempotencyKey, documentId, kindId, text } = d;
    const owner = this.owner();
    if ((d.action === 'return' || d.action === 'correct' || d.action === 'unneeded') && !text.trim()) {
      this.about.set(kindId);
      this.problem.set(this.i18n.t('documents.reason.missing'));
      return;
    }
    const days = d.action === 'paper' ? this.days(d, state) : {};
    if (!days) return;
    const mark = (what: DocumentMark) =>
      this.api.mark({
        idempotencyKey,
        ...owner,
        kindId,
        mark: what,
        reason: text,
        day: days.day,
        validUntil: days.until,
      });
    const commands: Record<Action, () => Promise<void>> = {
      send: () => Promise.resolve(),
      return: () => this.api.sendBack(idempotencyKey, owner, documentId, text),
      delete: () => this.api.remove(idempotencyKey, owner, documentId),
      gone: () => this.api.settle(idempotencyKey, owner, documentId, false),
      correct: () => this.api.correct({ idempotencyKey, ...owner, documentId, to: d.to, reason: text }),
      unneeded: () => mark(DocumentMark.DOCUMENT_MARK_NOT_NEEDED),
      paper: () => mark(DocumentMark.DOCUMENT_MARK_PAPER),
    };
    if ((await this.work(kindId, commands[d.action], DONE[d.action])) && this.draft() === d) this.draft.set(null);
  }

  protected meta(f: SchoolDocument, archive: boolean): string {
    const t = (key: I18nKey, params: Record<string, string>) => this.i18n.t(key, params);
    return [
      f.uploadedBy
        ? t('documents.sentBy', { date: zurichDay(f.uploadedAt), name: f.uploadedBy })
        : t('documents.sentOn', { date: zurichDay(f.uploadedAt) }),
      numericDate(f.datedOn) === zurichDay(f.uploadedAt) ? '' : t('documents.dated', { date: numericDate(f.datedOn) }),
      f.validUntil ? t('documents.until', { date: numericDate(f.validUntil) }) : '',
      // A kind that archives by now deletes nothing any more.
      f.inBinUntil && archive ? this.i18n.t('documents.inBin.stays') : '',
      f.inBinUntil && !archive ? t('documents.inBin', { date: numericDate(f.inBinUntil) }) : '',
      f.blocked ? this.i18n.t('documents.blocked') : '',
    ]
      .filter(Boolean)
      .join(' · ');
  }

  /** The page of documents that another area keeps: the letters of the school or those about diagnoses. */
  protected elsewhereLink(about: string): readonly string[] {
    const student = this.person().studentId;
    if (about === 'LETTERS') return this.family() ? ['/letters/mine'] : ['/letters/of', student];
    return this.family() ? ['/health'] : ['/lists/diagnoses', student];
  }

  protected elsewhere(count: number, newest: LocalDate | undefined): string {
    return this.i18n.t(count === 1 ? 'documents.elsewhere.one' : 'documents.elsewhere.other', {
      n: count,
      date: numericDate(newest),
    });
  }
}

function why(error: unknown): I18nKey {
  if (error instanceof DocumentRefused) return REFUSED[error.problem];
  if (refused(error, GrpcStatus.NOT_FOUND)) return 'documents.gone';
  if (refused(error, GrpcStatus.INVALID_ARGUMENT, 'day') || refused(error, GrpcStatus.INVALID_ARGUMENT, 'valid_until'))
    return 'documents.refused.day';
  for (const [message, key] of [
    ['checked', 'documents.already'],
    ['archived', 'documents.archived'],
    ['unreadable', 'documents.unreadable'],
    ['too_many', 'documents.refused.tooMany'],
  ] as const)
    if (refused(error, GrpcStatus.FAILED_PRECONDITION, message)) return key;
  return 'documents.failed';
}
