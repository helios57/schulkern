import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  Absence,
  AbsenceCategory,
  AbsenceChild,
  AbsenceEffect,
  AbsenceState,
  PreviewAbsenceResponse,
  ReportAbsenceResponse,
} from '../../../gen/schulkern/absences/v1/absences';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { longDate } from '../../core/format/local-date';
import { Leave, LeaveQuestion } from '../../core/leave';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { formatPhone } from '../../core/people/contact';
import { value } from '../../core/people/labels';
import { newestOf } from '../../core/rpc/live-api';
import { SessionStore } from '../../core/rpc/session.store';
import { EditState } from '../../core/settings/edit-state';
import { SaveNote } from '../../core/settings/save-note';
import { DailyTabs } from '../../core/shell/daily-tabs';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { EffectLine } from '../../ui/effect-line';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { AbsenceChange } from './absence-change';
import { StateLook, categoryText, daysText, first, halfText, shortDay, spanText, stateLook } from './absence-text';
import { AbsencesApi } from './absences.api';
import { DayErrors, ReportDraft, SPANS, reportDays, reportDraft } from './report-form';

/**
 * A guardian reports a child absent and sees what she reported (board AbsenceReport; slice 6C.1, UJ-03.S73, E8, E73): how long, which day,
 * why, a note, and before she sends it for which school days it counts, what follows by itself and who is told. A live event reads the list
 * again and never touches the open report or the open change, also when somebody else withdrew that absence.
 */
@Component({
  selector: 'sk-family-absences',
  imports: [
    AbsenceChange,
    Button,
    Chip,
    DailyTabs,
    DateDots,
    EffectLine,
    Field,
    Icon,
    Input,
    LeaveQuestion,
    NgTemplateOutlet,
    SaveNote,
  ],
  providers: [Leave],
  templateUrl: './family.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FamilyAbsencesPage {
  private readonly leave = inject(Leave);
  protected readonly i18n = inject(I18n);
  private readonly api = inject(AbsencesApi);
  private readonly session = inject(SessionStore);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  protected readonly value = value;
  protected readonly spans = SPANS;

  protected readonly children = signal<readonly AbsenceChild[] | undefined>(undefined);
  protected readonly categories = signal<readonly AbsenceCategory[]>([]);
  protected readonly absences = signal<readonly Absence[]>([]);
  /** The number of the school office, E.164; "" when the school gave none. */
  protected readonly phone = signal('');
  protected readonly failed = signal(false);
  protected readonly form = new EditState<ReportDraft>();
  protected readonly preview = signal<PreviewAbsenceResponse | undefined>(undefined);
  /** What follows by itself, apart from what the family still has to do. */
  protected readonly follows = computed(() => (this.preview()?.effects ?? []).filter((e) => !e.toDo));
  protected readonly tells = computed(() => (this.preview()?.effects ?? []).filter((e) => e.toDo));
  protected readonly asEffects = (list: unknown) => list as readonly AbsenceEffect[];
  /** The days hold no school day of the child. */
  protected readonly noSchool = signal(false);
  /** The preview did not come; the report can be sent all the same, and the server says then what is wrong. */
  protected readonly unchecked = signal(false);
  /** The running preview; a click on *Abmelden* waits for it. */
  private checking: Promise<void> = Promise.resolve();
  private call = 0;
  /** A report was answered with "these days are over", although the preview did not say so. */
  private readonly warned = signal(false);
  /** The absence whose change is open, and its place in the list: it stays there also when somebody else withdraws it. */
  protected readonly changing = signal<{ absence: Absence; at: number } | undefined>(undefined);
  protected readonly saved = signal('');
  protected readonly notTaken = signal('');
  /** After a report: what does not follow by itself (the bus still has to be told), and the other children for the same days. */
  protected readonly todo = signal<readonly AbsenceEffect[]>([]);
  /** What followed by itself from the report just sent, with what to know about it (the missed deadline of the lunch). */
  protected readonly followed = signal<{ effects: readonly AbsenceEffect[]; past: boolean } | undefined>(undefined);
  protected readonly others = signal<readonly AbsenceChild[]>([]);
  private last: ReportDraft | undefined;

  private readonly today = computed(() => this.session.me()?.today ?? { year: 1970, month: 1, day: 1 });
  protected readonly todayText = computed(() => longDate(this.today(), this.i18n.locale()));
  protected readonly child = computed(() => this.children()?.find((c) => c.studentId === this.form.draft()?.studentId));
  protected readonly rows = computed(() => {
    const list = this.absences();
    const open = this.changing();
    if (!open || list.some((a) => a.id === open.absence.id)) return list;
    return [...list.slice(0, open.at), open.absence, ...list.slice(open.at)];
  });
  protected readonly gone = computed(() => {
    const open = this.changing();
    return !!open && !this.absences().some((a) => a.id === open.absence.id);
  });
  private readonly days = computed((): ReturnType<typeof reportDays> => {
    const d = this.form.draft();
    return d ? reportDays(d) : { errors: {} };
  });
  protected readonly errors = computed((): DayErrors => {
    if (this.noSchool()) return { first: 'absences.error.noSchool' };
    return this.form.tried() ? this.days().errors : {};
  });
  protected readonly past = computed(() => {
    const p = this.preview();
    return this.warned() || (!!p && p.pastDays.length + p.waitingDays.length > 0);
  });
  protected readonly note = computed(() => {
    const errors = this.errors();
    if (this.form.tried() && (errors.first || errors.last)) return this.i18n.t('absences.error.entry');
    return this.form.refusal() ? this.i18n.t('absences.error.save') : '';
  });
  /** What the preview is about: only the child and the days ask the server again, not every letter of the note. */
  private readonly asked = computed(() => {
    const days = this.days().days;
    const id = this.form.draft()?.studentId;
    return days && id ? JSON.stringify([id, days.firstDay, days.lastDay, days.half]) : '';
  });

  /** The guard of the route. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  constructor() {
    inject(DestroyRef).onDestroy(this.leave.watch(this.form));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
    // Other days or another child: what the server said about the ones before goes at once.
    effect(() => {
      this.asked();
      untracked(() => {
        this.warned.set(false);
        this.preview.set(undefined);
        this.noSchool.set(false);
        this.check();
      });
    });
    effect(() => {
      this.api.changes();
      untracked(() => this.check());
    });
  }

  /** Asks the server what the open report means; what it said about the same days stays until the answer is there. */
  protected check(): void {
    const call = ++this.call;
    const id = this.form.draft()?.studentId;
    const days = this.days().days;
    this.unchecked.set(false);
    if (!id || !days) return;
    this.checking = this.api.preview(id, days).then(
      (answer) => {
        if (call !== this.call) return;
        this.preview.set(answer);
        const known = [answer.days, answer.pastDays, answer.reportedDays, answer.waitingDays];
        this.noSchool.set(!answer.withSchool && known.every((list) => list.length === 0));
      },
      (error: unknown) => {
        console.warn('the preview did not load', error);
        if (call === this.call) this.unchecked.set(true);
      },
    );
  }

  private readonly loads = newestOf();

  /** Reads the page; a failed call throws. An answer that a later call has overtaken shows nothing. */
  private async read(): Promise<readonly Absence[]> {
    const newest = this.loads();
    const answer = await this.api.family();
    if (!newest()) return answer.absences;
    this.children.set(answer.children);
    this.categories.set(answer.categories);
    this.absences.set(answer.absences);
    this.phone.set(answer.schoolPhone);
    this.failed.set(false);
    return answer.absences;
  }

  protected async load(): Promise<void> {
    const opening = this.children() === undefined;
    try {
      await this.read();
      // The page opens on the report, like the board; afterwards it opens only on a click.
      if (opening && !this.form.draft()) this.open(this.children()?.[0]);
    } catch (error) {
      console.warn('the absences did not load', error);
      this.failed.set(true);
    }
  }

  /** For *Neuen Stand laden* in an open change. */
  protected readonly fresh = async (id: string): Promise<Absence | undefined> => {
    return (await this.read()).find((a) => a.id === id);
  };

  private open(child: AbsenceChild | undefined, like?: ReportDraft): void {
    if (!child) return;
    this.said('');
    const draft = reportDraft(child.studentId, this.categories()[0]?.id ?? '', child.nextDay ?? this.today());
    this.form.open(like ? { ...draft, span: like.span, first: like.first, last: like.last } : draft);
  }

  /** What the page says about the last thing done; a new act takes it away. */
  private said(text: string): void {
    this.saved.set(text);
    this.notTaken.set('');
    this.todo.set([]);
    this.followed.set(undefined);
    this.others.set([]);
  }

  protected start(): void {
    this.open(this.children()?.[0]);
    this.focus('form button, form input');
  }

  /** *Auch Mia abmelden*: the same days for the next child. */
  protected also(child: AbsenceChild): void {
    this.open(child, this.last);
    this.focus('form button, form input');
  }

  protected close(): void {
    this.form.close();
    this.focus('[data-e2e="absences.new"]');
  }

  /** The button that was clicked is gone after the next look of the page: the focus goes to the first of these that is there. */
  private focus(...selectors: string[]): void {
    afterNextRender(() => first(this.host, selectors)?.focus(), { injector: this.injector });
  }

  protected set(patch: Partial<ReportDraft>): void {
    this.form.set(patch);
  }

  protected text(key: I18nKey | undefined): string {
    return key ? this.i18n.t(key) : '';
  }

  protected phoneText(): string {
    return formatPhone(this.phone());
  }

  protected category(c: AbsenceCategory | undefined): string {
    return categoryText(this.i18n, c);
  }

  protected dayList(days: readonly LocalDate[]): string {
    return days.map((d) => shortDay(d, this.i18n.locale())).join(' · ');
  }

  protected look(a: Absence): StateLook {
    return stateLook(a);
  }

  /** "Leo · Di, 17.11.2026" */
  protected title(a: Absence): string {
    return `${a.studentName} · ${spanText(this.i18n, a)}`;
  }

  /** "Ganzer Tag · Krankheit", without the reason for one that somebody else reported. */
  protected facts(a: Absence): string {
    const parts = [halfText(this.i18n, a.half), this.category(a.category)];
    if (!a.category) parts.push(this.i18n.t('absences.by', { name: a.reportedBy }));
    return parts.filter(Boolean).join(' · ');
  }

  /** Who decided and why; the reason only for whoever reported it. */
  protected decision(a: Absence): string {
    if (!a.decidedBy) return '';
    if (!a.decisionReason) return this.i18n.t('absences.decided.confirmed.by', { name: a.decidedBy });
    const declined = a.state === AbsenceState.ABSENCE_STATE_DECLINED;
    return this.i18n.t(declined ? 'absences.decided.declined' : 'absences.decided.confirmed', {
      name: a.decidedBy,
      reason: a.decisionReason,
    });
  }

  protected submitText(): string {
    if (this.preview()?.withSchool) return this.i18n.t('absences.send.school');
    if (this.past()) return this.i18n.t('absences.send.past');
    return this.i18n.t('absences.send', { name: this.child()?.firstName ?? '' });
  }

  protected async send(): Promise<void> {
    this.form.tried.set(true);
    await this.checking;
    const draft = this.form.draft();
    const days = this.days().days;
    if (!draft || !days || this.noSchool()) return;
    const child = this.child();
    let answer: ReportAbsenceResponse | undefined;
    const done = await this.form.run(async (d, keyOf) => {
      const request = {
        studentId: d.studentId,
        days,
        categoryId: d.categoryId,
        note: d.note.trim(),
        sendRequest: this.past(),
      };
      answer = await this.api.report({ ...request, idempotencyKey: keyOf(request) });
    });
    if (!done || !answer) return;
    if (answer.warnings.length > 0) {
      this.warned.set(true);
      return;
    }
    const past = this.past();
    this.last = draft;
    this.form.close();
    this.said(this.result(answer, child?.firstName ?? ''));
    this.todo.set(answer.effects.filter((e) => e.toDo));
    const effects = answer.effects.filter((e) => !e.toDo);
    this.followed.set(effects.length > 0 ? { effects, past } : undefined);
    this.others.set(this.children()?.filter((c) => c.studentId !== draft.studentId) ?? []);
    this.focus('[data-e2e="absences.also"]', '[data-e2e="absences.new"]');
    await this.load();
  }

  /** What the report did, as the server counted it. */
  private result(answer: ReportAbsenceResponse, name: string): string {
    const parts: string[] = [];
    if (answer.reported.length > 0)
      parts.push(this.i18n.t('absences.saved', { name, days: daysText(this.i18n, answer.reported) }));
    if (answer.request?.state === AbsenceState.ABSENCE_STATE_WITH_SCHOOL)
      parts.push(this.i18n.t('absences.saved.school'));
    else if (answer.request) parts.push(this.i18n.t('absences.saved.request'));
    if (answer.already) parts.push(this.i18n.t('absences.saved.already', { name }));
    return parts.join(' ');
  }

  /** The open report, if there is one, stays open and as typed. */
  protected change(a: Absence, at: number): void {
    this.said('');
    this.changing.set({ absence: a, at });
  }

  protected closeChange(): void {
    const id = this.changing()?.absence.id;
    this.changing.set(undefined);
    this.focus(`[data-change="${id}"]`, '#absences-list');
  }

  protected async changed(said: string): Promise<void> {
    this.said(said);
    this.closeChange();
    await this.load();
  }

  private take = { id: '', key: '' };

  /** *Gesuch zurückziehen*: the secretary has not decided yet. A click after a lost answer is the same command. */
  protected async takeBack(a: Absence): Promise<void> {
    this.said('');
    if (this.take.id !== a.requestId) this.take = { id: a.requestId, key: crypto.randomUUID() };
    try {
      await this.api.takeBack({ requestId: a.requestId, idempotencyKey: this.take.key });
      this.said(this.i18n.t('absences.takenBack'));
    } catch (error) {
      console.warn('the report was not taken back', error);
      const decided = error instanceof GrpcError && error.code === GrpcStatus.NOT_FOUND;
      this.notTaken.set(this.i18n.t(decided ? 'absences.error.decided' : 'absences.error.save'));
    }
    this.focus('#absences-list');
    await this.load();
  }
}
