import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  ElementRef,
  Injector,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import { map } from 'rxjs';
import {
  ChildFieldKind,
  ChildValue,
  FamilyFormItem,
  FamilyFormSection,
  FamilyFormWaiting,
  GetFamilyFormResponse,
} from '../../../gen/schulkern/core/v1/family_form';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { StepUp, StepUpCancelled, needsStepUp } from '../auth/step-up';
import { BackLink } from '../back-link';
import { focusAfterRender } from '../focus';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { numericDate, zurichDay } from '../people/labels';
import { saveFile } from '../save-file';
import { FormApi, refused } from './form.api';
import { problemKey } from './problems';
import { ValueEdit } from './value-edit';
import { ValueView } from './value-view';
import { blockName, fieldName, fieldNote, readersOf } from './values';

/** What somebody types into a field, bound to what she saw when she opened it: a live change never resets it. */
interface Draft {
  readonly value: ChildValue | undefined;
  readonly noDate: boolean;
  readonly seen: string;
  readonly rowVersion: bigint;
  readonly key: string;
  readonly touched: boolean;
  /** The answer holds for the brothers and sisters too, who have the same now. */
  readonly forAll: boolean;
}

/** Whose numbers the phone list of the parents shows, as the server names it. */
const LIST_OF: Readonly<Record<string, I18nKey>> = { LEVEL: 'form.phones.level', CLASS: 'form.phones.class' };

/**
 * *Organisatorisches* of a child (boards FamilyForm, FamilyFormPhone; slice 9B.18; REQ-CUST-GOV-075; UJ-17.S161, E161): the form is filled in with what the school has.
 * A guardian corrects a field and keeps it, goes on later, and confirms at the end; then the office checks. What somebody else changed meanwhile stands beside
 * her answer until she has decided. Live. The office opens the same page for a guardian and enters what she wrote on paper (UJ-17.S192), with its second factor.
 */
@Component({
  selector: 'sk-family-form-page',
  imports: [BackLink, Button, Chip, Icon, LeaveQuestion, RouterLink, ValueEdit, ValueView],
  providers: [Leave],
  templateUrl: './form.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FamilyFormPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(FormApi);
  private readonly leave = inject(Leave);
  private readonly stepUp = inject(StepUp);
  private readonly document = inject(DOCUMENT);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly params = inject(ActivatedRoute).paramMap;
  protected readonly id = toSignal(this.params.pipe(map((p) => p.get('id') ?? '')), { initialValue: '' });
  /** The guardian whose paper the office enters; empty for her own form. */
  protected readonly guardian = toSignal(this.params.pipe(map((p) => p.get('guardian') ?? '')), { initialValue: '' });
  /** What the page is about: another child or guardian is another form. */
  private readonly about = computed(() => `${this.id()} ${this.guardian()}`);
  /** The office did not give its second factor: nothing is shown until it opens the page again. */
  protected readonly closed = signal(false);
  protected readonly printing = signal(false);
  protected readonly printFailed = signal(false);

  protected readonly form = signal<GetFamilyFormResponse | undefined>(undefined);
  protected readonly missing = signal(false);
  protected readonly failed = signal(false);
  private readonly drafts = signal<Readonly<Record<string, Draft>>>({});
  protected readonly errors = signal<Readonly<Record<string, string>>>({});
  protected readonly saving = signal('');
  protected readonly confirming = signal(false);
  protected readonly problem = signal('');
  protected readonly done = signal('');
  private confirmKey = { seen: '', key: '' };
  private latest = 0;

  protected readonly deadline = computed(() => {
    const day = this.form()?.state?.deadline;
    return day ? this.i18n.t('form.deadline', { date: numericDate(day) }) : '';
  });
  protected readonly name = computed(() => this.form()?.state?.firstName ?? '');
  protected readonly sections = computed(() =>
    (this.form()?.sections ?? []).map((s) => ({
      section: s,
      id: s.block!.id,
      title: blockName(this.i18n, s.block),
      hint: this.hint(s),
      readers: readersOf(this.i18n, s.block),
      documents: s.block?.builtin === 'DIAGNOSES',
      items: s.items.map((item) => ({
        item,
        key: item.field!.key,
        field: item.field!,
        name: fieldName(this.i18n, item.field),
        note: fieldNote(this.i18n, item.field!),
        draft: this.drafts()[item.field!.key],
        by: this.by(item.waiting),
        locked: item.unreadable,
        same: this.siblings(item),
        also: item.sameFor.length > 0 && !item.answer?.outdated,
      })),
    })),
  );
  private readonly items = computed(() => (this.form()?.sections ?? []).flatMap((s) => s.items));
  /** The answers that wait for the confirmation, and those that somebody else overtook. */
  protected readonly answers = computed(() => this.items().filter((i) => i.answer).length);
  protected readonly outdated = computed(() => this.items().filter((i) => i.answer?.outdated).length);
  protected readonly open = computed(() => Object.keys(this.drafts()).length > 0);
  protected readonly confirmed = computed(() => {
    const s = this.form()?.state;
    if (!s?.confirmedAt) return this.i18n.t('form.confirmed.never');
    const by = this.i18n.t('form.confirmed.by', { name: s.confirmedByName, date: zurichDay(s.confirmedAt) });
    return s.enteredByName ? `${by} · ${this.i18n.t('form.entered.by', { name: s.enteredByName })}` : by;
  });
  protected readonly summary = computed(() => {
    const n = this.answers();
    if (n === 0) return this.i18n.t(this.guardian() ? 'form.paper.nothing' : 'form.confirm.nothing');
    return this.i18n.t(n === 1 ? 'form.confirm.one' : 'form.confirm.many', { count: n });
  });

  constructor() {
    let shown = '';
    effect(() => {
      const change = this.api.changed();
      const id = this.id();
      const about = this.about();
      untracked(() => {
        const other = shown !== about;
        shown = about;
        if (other) this.reset();
        else if ((change?.studentId && change.studentId !== id) || this.closed()) return;
        // Only she herself is asked for the second factor, never a live change.
        if (id) void this.load(other);
      });
    });
    this.leave.watch({
      dirty: () => Object.values(this.drafts()).some((d) => d.touched),
      discard: () => this.drafts.set({}),
    });
  }

  mayLeave(): boolean | Promise<boolean> {
    return this.leave.mayLeave();
  }

  private reset(): void {
    this.latest++;
    this.form.set(undefined);
    this.missing.set(false);
    this.failed.set(false);
    this.closed.set(false);
    this.printFailed.set(false);
    this.drafts.set({});
    this.errors.set({});
    this.saving.set('');
    this.problem.set('');
    this.done.set('');
  }

  /** Reads the form; only the newest answer counts. */
  protected async load(ask = false): Promise<void> {
    const mine = ++this.latest;
    try {
      const read = () => this.api.form(this.id(), this.guardian());
      const form = await (ask ? this.sure(read) : read());
      if (mine !== this.latest) return;
      this.failed.set(false);
      this.closed.set(false);
      this.withoutGone(form);
      this.form.set(form);
    } catch (error) {
      if (mine !== this.latest) return;
      if (error instanceof StepUpCancelled || needsStepUp(error)) {
        // What is typed stays in the page: it is there again once she has given her second factor.
        this.form.set(undefined);
        this.closed.set(true);
        return;
      }
      console.warn('the form did not load', error);
      if (refused(error, GrpcStatus.PERMISSION_DENIED)) {
        // The right to it has ended: nothing of the child stays on the screen.
        this.reset();
        this.missing.set(true);
      } else this.failed.set(true);
    }
  }

  /** The office gives its second factor for what it does for a family; a guardian needs none. */
  private sure<T>(command: () => Promise<T>): Promise<T> {
    return this.guardian() ? this.stepUp.run(command, 'form.paper.stepUp') : command();
  }

  private siblings(item: FamilyFormItem): string {
    const names = (this.form()?.siblings ?? []).filter((s) => item.sameFor.includes(s.studentId));
    return names.map((s) => s.firstName).join(', ');
  }

  protected async print(): Promise<void> {
    if (this.printing()) return;
    this.printing.set(true);
    this.printFailed.set(false);
    try {
      saveFile(this.document, await this.sure(() => this.api.paper(this.id(), this.guardian())));
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      console.warn('the form was not printed', error);
      this.printFailed.set(true);
    } finally {
      this.printing.set(false);
    }
  }

  /** What is typed for a field that the form does not hold any more goes, and she reads that: it would keep her from confirming. */
  private withoutGone(form: GetFamilyFormResponse): void {
    const now = new Set(form.sections.flatMap((s) => s.items).map((i) => i.field!.key));
    const gone = Object.keys(this.drafts()).filter((key) => !now.has(key));
    if (gone.length === 0) return;
    const names = this.items().filter((i) => gone.includes(i.field!.key));
    gone.forEach((key) => this.put(key, undefined));
    const list = names.map((i) => fieldName(this.i18n, i.field)).join(', ');
    this.problem.set(this.i18n.t('form.gone', { names: list }));
  }

  private hint(s: FamilyFormSection): string {
    if (s.block?.note) return s.block.note;
    if (s.block?.builtin === 'PHONES') {
      const list = LIST_OF[s.items[0]?.field?.options[0]?.builtin ?? ''];
      return `${this.i18n.t('form.phones.agree')}${list ? ' ' + this.i18n.t(list) : ''}`;
    }
    if (s.block?.builtin === 'CONTACTS') return this.i18n.t('form.contact.hint');
    if (s.block?.builtin === 'IMPORTANT') return this.i18n.t('form.important.hint');
    if (s.items.some((i) => i.field?.dated)) return this.i18n.t('form.dated.hint');
    return '';
  }

  private by(w: FamilyFormWaiting | undefined): string {
    return w ? this.i18n.t('form.waiting', { name: w.byName, date: zurichDay(w.at) }) : '';
  }

  /** Opens a field on what is typed already, else on what waits, else on what holds. */
  protected edit(item: FamilyFormItem): void {
    this.done.set('');
    const key = item.field!.key;
    const value = item.answer ? item.answer.value : item.waiting ? item.waiting.value : item.value;
    this.put(key, {
      value: value ?? (item.field!.kind === ChildFieldKind.CHILD_FIELD_KIND_WEEK ? item.value : undefined),
      noDate: false,
      seen: item.seen,
      rowVersion: item.answer?.rowVersion ?? 0n,
      key: crypto.randomUUID(),
      touched: false,
      forAll: true,
    });
    this.say(key, '');
    this.focus(key, 'input, select, textarea, button');
  }

  protected type(key: string, change: Partial<Pick<Draft, 'value' | 'noDate' | 'forAll'>>): void {
    const d = this.drafts()[key];
    if (d) this.put(key, { ...d, ...change, key: crypto.randomUUID(), touched: true });
  }

  protected close(key: string): void {
    this.put(key, undefined);
    this.say(key, '');
    this.focus(key, 'button');
  }

  protected async keep(item: FamilyFormItem): Promise<void> {
    const key = item.field!.key;
    const d = this.drafts()[key];
    if (!d || d.noDate || this.saving()) return;
    const also = d.forAll ? item.sameFor : [];
    if (await this.send(key, { value: d.value, seen: d.seen, rowVersion: d.rowVersion, key: d.key }, false, also)) {
      this.put(key, undefined);
      this.focus(key, 'button');
    }
  }

  /** Forgets her answer: what holds stays. */
  protected async drop(item: FamilyFormItem): Promise<void> {
    if (this.saving()) return;
    const rowVersion = item.answer?.rowVersion ?? 0n;
    const answer = { value: undefined, seen: item.seen, rowVersion, key: crypto.randomUUID() };
    if (await this.send(item.field!.key, answer, true, item.sameFor)) this.focus(item.field!.key, 'button');
  }

  /** She has seen what somebody else changed, or who reads it now, and her answer stays. */
  protected async again(item: FamilyFormItem): Promise<void> {
    if (this.saving()) return;
    const { value, rowVersion } = item.answer ?? { value: item.waiting?.value, rowVersion: 0n };
    const answer = { value, seen: item.seen, rowVersion, key: crypto.randomUUID() };
    if (await this.send(item.field!.key, answer, false)) this.focus(item.field!.key, 'button');
  }

  private async send(
    field: string,
    answer: { value: ChildValue | undefined; seen: string; rowVersion: bigint; key: string },
    drop: boolean,
    alsoStudentIds: readonly string[] = [],
  ): Promise<boolean> {
    const studentId = this.id();
    const about = this.about();
    this.say(field, '');
    this.saving.set(field);
    try {
      const request = {
        idempotencyKey: answer.key,
        studentId,
        fieldKey: field,
        value: answer.value,
        drop,
        rowVersion: answer.rowVersion,
        seen: answer.seen,
        forUserId: this.guardian(),
        alsoStudentIds: [...alsoStudentIds],
      };
      await this.sure(() => this.api.answer(request));
      if (about === this.about()) await this.load();
      return about === this.about();
    } catch (error) {
      if (about !== this.about() || error instanceof StepUpCancelled) return false;
      console.warn('an answer was not kept', error);
      if (refused(error, GrpcStatus.ABORTED)) {
        // Another of her devices kept an answer: it is shown, and what is typed here stays to be kept over it.
        await this.load();
        const now = this.items().find((i) => i.field?.key === field);
        const d = this.drafts()[field];
        if (d && now) this.put(field, { ...d, seen: now.seen, rowVersion: now.answer?.rowVersion ?? 0n });
        this.say(field, this.i18n.t('form.stale'));
      } else this.say(field, this.i18n.t(problemKey(error, 'form.problem.other')));
      return false;
    } finally {
      this.saving.set('');
    }
  }

  protected async confirm(): Promise<void> {
    const seen = this.form()?.seen ?? '';
    const studentId = this.id();
    const about = this.about();
    if (this.confirming()) return;
    this.problem.set('');
    this.done.set('');
    if (this.open() || this.outdated() > 0) {
      this.problem.set(this.i18n.t(this.open() ? 'form.confirm.open' : 'form.confirm.outdated'));
      return;
    }
    if (this.confirmKey.seen !== seen) this.confirmKey = { seen, key: crypto.randomUUID() };
    this.confirming.set(true);
    try {
      const request = { idempotencyKey: this.confirmKey.key, studentId, seen, forUserId: this.guardian() };
      const out = await this.sure(() => this.api.confirm(request));
      if (about !== this.about()) return;
      const told = out.toldNames.length ? ' ' + this.i18n.t('form.told', { names: out.toldNames.join(', ') }) : '';
      const what = this.guardian() ? 'form.paper.done' : out.changes > 0 ? 'form.done.changes' : 'form.done.same';
      this.done.set(this.i18n.t(what) + told);
      this.confirmKey = { seen: '', key: '' };
      await this.load();
    } catch (error) {
      if (about !== this.about() || error instanceof StepUpCancelled) return;
      console.warn('the form was not confirmed', error);
      const stale = refused(error, GrpcStatus.ABORTED);
      if (stale) await this.load();
      this.problem.set(this.i18n.t(stale ? 'form.confirm.stale' : problemKey(error, 'form.confirm.failed')));
    } finally {
      this.confirming.set(false);
    }
  }

  private put(key: string, draft: Draft | undefined): void {
    this.drafts.update((all) => {
      const next = { ...all };
      if (draft) next[key] = draft;
      else delete next[key];
      return next;
    });
  }

  private say(key: string, text: string): void {
    this.errors.update((all) => ({ ...all, [key]: text }));
  }

  private focus(key: string, what: string): void {
    focusAfterRender(this.injector, this.host, `[data-field="${key}"] :is(${what})`);
  }
}
