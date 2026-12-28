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
  viewChild,
} from '@angular/core';
import { DOCUMENT } from '@angular/common';
import { RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import { focusAfterRender } from '../../core/focus';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { YearReport, YearReportChapter, YearReportField } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { checked, gradeText, numericDate } from '../../core/people/labels';
import { officeView } from '../../core/people/office';
import { LastChoice } from '../../core/rpc/last-choice';
import { SessionStore } from '../../core/rpc/session.store';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { SavedChoice } from '../../ui/saved-choice';
import { fieldName, keyText, openIn, sameKey, scopeText, stageName } from './labels';
import { LearningApi, refusalOf } from './learning.api';
import { Held } from './held';
import { ExtraField } from './extra-field';
import { FinishPanel } from './finish-panel';
import { FinishedReport } from './finished-report';
import { LeaveAsk, Leaving } from './leave';
import { OverviewTable } from './overview-table';
import { ReadingPanel } from './reading-panel';
import { ReportField } from './report-field';
import { SectionNotes } from './section-notes';
import { queryParam, routeParam } from './params';
import { Withdrawal } from './withdrawal';

/**
 * The report of one child (board YearReport; slice 6B.2; REQ-CUST-ACAD-071, REQ-CUST-GOV-046; UJ-02.S82, S83, E80, E95): the sections as they will be
 * printed, each field editable in its place, the guide one click away, and for the coach what is asked of her about the child. On a
 * phone one section is open at a time. It follows live; a field somebody is writing in keeps her words.
 */
@Component({
  selector: 'sk-yr-report-page',
  imports: [
    BackLink,
    Button,
    Chip,
    ExtraField,
    FinishPanel,
    FinishedReport,
    Icon,
    LeaveAsk,
    OverviewTable,
    ReadingPanel,
    ReportField,
    RouterLink,
    SavedChoice,
    SectionNotes,
    Withdrawal,
  ],
  templateUrl: './report.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearReportPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly session = inject(SessionStore);
  private readonly leaving = inject(Leaving);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  /** One section at a time on a phone (FRONTEND-AND-UX, *Year report screens*). */
  protected readonly phone = inject(DOCUMENT).defaultView?.matchMedia?.('(max-width: 699.98px)').matches === true;

  /** The route parameter. */
  readonly studentId = routeParam('studentId');
  /** The query parameter: the school year of an earlier report. */
  readonly year = queryParam('year');
  /** The query parameter: the field a link leads to (*Schreiben* on *Noch offen*). */
  private readonly field = queryParam('field');

  /** The report of the child in the address; another child or year starts anew, with fields of its own. */
  protected readonly held = new Held<YearReport>(() => this.api.report(this.studentId(), this.year()));
  protected readonly report = this.held.value;
  protected readonly failed = signal<'' | 'load' | 'denied' | 'closed'>('');
  protected readonly guide = signal(false);
  protected readonly keyText = keyText;
  /** There is nothing to write: the finished text stands there, also for whoever may not write in an open correction. */
  protected readonly reading = computed(() => {
    const r = this.report();
    return r?.version !== undefined && r.sections.length === 0;
  });
  /** She finishes the report just now: the focus follows to the finished one. */
  protected readonly finishing = signal(false);
  private readonly panel = viewChild(FinishPanel);
  /** The question before finishing stands there: the fields rest. */
  protected readonly locked = computed(() => this.panel()?.locks() === true);
  protected readonly error = signal('');
  /** The section that is open first on a phone: the first one with something to do. */
  private first = '';

  protected readonly meta = computed(() => {
    const r = this.report();
    if (!r) return '';
    const g = gradeText(r.grade);
    const coach = r.coachName ? this.i18n.t('learning.coachIs', { name: r.coachName }) : '';
    return [this.i18n.t(g.key, g.params), r.className, coach].filter((x) => x !== '').join(' · ');
  });
  /** The office has the page to edit, every teacher the one to read; care staff have none. */
  protected readonly personLink = computed(() => {
    const view = this.session.view();
    if (officeView(view)) return `/people/${this.studentId()}`;
    return view === Role.ROLE_TEACHER ? `/student/${this.studentId()}` : '';
  });

  constructor() {
    this.api.opened = this.studentId();
    const moves = this.api.follow(() => this.studentId(), inject(DestroyRef));
    // Before the load below: what stands on the page for another child is saved for her and goes.
    effect(() => {
      this.studentId();
      this.year();
      untracked(() => {
        this.held.reset();
        this.first = '';
        this.guide.set(false);
        this.finishing.set(false);
        this.error.set('');
      });
    });
    effect(() => {
      this.api.changes();
      this.api.modules();
      moves();
      this.studentId();
      this.year();
      untracked(() => void this.load());
    });
  }

  protected async load(): Promise<void> {
    const [student, year] = [this.studentId(), this.year()];
    const here = () => student === this.studentId() && year === this.year();
    try {
      const r = await this.held.reload();
      if (!here()) return;
      this.first ||=
        this.wanted(r) ||
        ((r.sections.find((s) => s.fields.some((f) => openIn(f) > 0)) ?? r.sections[0])?.sectionId ?? '');
      this.failed.set('');
      this.toField(r);
    } catch (error) {
      if (!here()) return;
      console.warn('the report did not load', error);
      const { code } = refusalOf(error);
      const why =
        code === GrpcStatus.PERMISSION_DENIED ? 'denied' : code === GrpcStatus.FAILED_PRECONDITION ? 'closed' : 'load';
      // What somebody is writing stays on the screen while the connection is away.
      if (why !== 'load') this.held.reset();
      this.failed.set(why);
    }
  }

  private wanted(r: YearReport): string {
    const field = this.field();
    if (!field) return '';
    return r.sections.find((s) => s.fields.some((f) => keyText(f.key) === field))?.sectionId ?? '';
  }

  private led = '';

  /** Leads once to the field of the address. */
  private toField(r: YearReport): void {
    const field = this.field();
    if (!field || this.led === field || !this.wanted(r)) return;
    this.led = field;
    afterNextRender(() => this.showField(`yr-${field}`), { injector: this.injector });
  }

  private showField(id: string): void {
    const at = this.host.querySelector<HTMLElement>(`#${id}`);
    const section = at?.closest('details');
    if (section) section.open = true;
    at?.scrollIntoView({ block: 'center' });
    at?.focus({ preventScroll: true });
  }

  protected readonly scopeText = scopeText;

  /** "Beim Gegenlesen: Petra Lang", else the stage with its day. */
  protected stageText(r: YearReport): string {
    if (r.reading?.withReader) return this.i18n.t('learning.reading.with', { name: r.reading.readerName });
    const s = r.stage!;
    const name = stageName(this.i18n, s.stage, s.name);
    return s.dueOn ? `${name} · ${this.i18n.t('learning.stage.day', { date: numericDate(s.dueOn) })}` : name;
  }
  protected readonly switching = signal(false);
  protected readonly switchFailed = signal(false);

  /** "Julia ist seit 10.05.2027 auf der Stufe Oberstufe. Dieser Bericht folgt der Vorlage Mittelstufe · Lernwil." */
  protected otherText(r: YearReport): string {
    const o = r.otherTemplate!;
    const follows = this.i18n.t('learning.other.follows', { scope: scopeText(this.i18n, r) });
    if (!o.newLevel) return follows;
    const [name, level] = [r.firstName, o.newLevel];
    const since = o.since
      ? this.i18n.t('learning.other.level', { name, level, date: numericDate(o.since) })
      : this.i18n.t('learning.other.levelNow', { name, level });
    return `${since} ${follows}`;
  }

  /** Words that still wait are saved first: their field may not be there afterwards. */
  protected async switchTemplate(templateId: string): Promise<void> {
    this.switching.set(true);
    this.switchFailed.set(false);
    try {
      if (!(await this.leaving.mayLeave())) return;
      await this.held.act((r) => this.api.switchTemplate(r.studentId, r.academicYearId, templateId));
    } catch (error) {
      console.warn('the template was not changed', error);
      this.switchFailed.set(true);
    } finally {
      this.switching.set(false);
    }
  }

  /** The fields are back: the focus goes to what says so. */
  protected readonly corrected = (): void => {
    this.finishing.set(false);
    focusAfterRender(this.injector, this.host, '[data-e2e="yr.correction"]');
  };

  /** Closing the guide gives the focus back to its button. */
  protected closeGuide(): void {
    this.guide.set(false);
    this.host.querySelector<HTMLElement>('[data-e2e="yr.report.guide"]')?.focus();
  }

  protected openAtFirst(s: YearReportChapter): boolean {
    return !this.phone || s.sectionId === this.first;
  }

  protected openFields(s: YearReportChapter): number {
    return s.fields.reduce((n, f) => n + openIn(f), 0);
  }

  /** A report of one text has no title above it: it is called by its field. */
  protected titleOf(s: YearReportChapter): string {
    const alone = this.report()?.sections.length === 1 ? s.fields[0]?.name : undefined;
    return s.title || alone || this.i18n.t('learning.section.untitled');
  }

  protected idOf(f: YearReportField): string {
    return `yr-${keyText(f.key)}`;
  }

  protected nameOf(f: YearReportField): string {
    return fieldName(this.i18n, f);
  }

  /** Goes to the first text the coach should check. */
  protected toCheck(): void {
    const key = this.report()?.form?.first;
    const f = this.report()
      ?.sections.flatMap((s) => s.fields)
      .find((x) => sameKey(x.key, key));
    if (!f) return;
    this.showField(this.idOf(f));
  }

  private readonly choices = new LastChoice();

  protected setForm(event: Event): Promise<unknown> {
    this.error.set('');
    const on = checked(event);
    return this.choices.save(
      'form',
      () => this.held.act((r) => this.api.setFirstNameForm(r.studentId, on)),
      () => this.error.set(this.i18n.t('learning.failed.save')),
    );
  }

  protected async seen(): Promise<void> {
    try {
      await this.held.act((r) => this.api.seeFacts(r.studentId, r.academicYearId, JSON.stringify(r.form)));
    } catch (error) {
      console.warn('the note stays', error);
    }
  }
}
