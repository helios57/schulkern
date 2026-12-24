import { EnrolledBy } from '../../../../gen/schulkern/epochs/v1/enrolment_rules';
import { BackLink } from '../../../core/back-link';
import { WhoEnrols } from './who-enrols';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { map } from 'rxjs';
import { EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { EnrolmentStatus, GetOfferingInfoResponse, RuleCheck } from '../../../../gen/schulkern/epochs/v1/plans';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { KINDS, kindName, noHours } from '../teacher/labels';
import { artLabel, colourOf, date, epochLabel, roomText, slotText, weekDates } from '../teacher/offering-labels';
import { ruleText } from '../teacher/rules';
import { EnrolSheet } from './enrol-sheet';
import {
  Undo,
  bound,
  confirmedHint,
  epochOver,
  planConfirmed,
  rejectedBy,
  undoOf,
  takesEnrolments,
  tenths,
  trialChip,
} from './plan';
import { goesLine, warningLines } from './warnings';
import { offeringPriority } from '../priority';
import { Arrival, PlanApi } from './plan.api';
import { Action, actionOf, planLine, replacedKey, stateOf, weekRows } from './offering-info';
import { UndoToast } from './undo-toast';

/** The long names of the weekdays 1–5. */
const LONG_DAYS: readonly I18nKey[] = ['plan.day.1', 'plan.day.2', 'plan.day.3', 'plan.day.4', 'plan.day.5'];

/** A week of the programme as the page shows it. */
interface WeekView {
  position: number;
  title: string;
  closing: boolean;
  current: boolean;
  rows: { label: I18nKey; text: string }[];
}

/**
 * The offering page (board OfferingInfo, slice 2B.3; UJ-15.S11, S25, UJ-14.S2, S20, S21, S24): what a
 * student reads before she picks a module: the topic, where it sits in her plan, the module's texts, the
 * week programme with the current week marked, the rules as they apply to her (hints only), the places
 * and the one action. It loads again with every live change of the offerings. Warnings and decisions,
 * the alternative, the trial and the draw join with their slices.
 */
@Component({
  selector: 'sk-offering-info-page',
  imports: [Chip, EnrolSheet, Icon, RouterLink, UndoToast, WhoEnrols, BackLink],
  templateUrl: './offering-info.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OfferingInfoPage {
  /** The colour the offering carries: its Art's, else its subject's (slice 2D.11). */
  protected readonly colourOf = colourOf;
  protected readonly i18n = inject(I18n);
  protected readonly value = value;
  protected readonly api = inject(PlanApi);
  private readonly router = inject(Router);
  private readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    requireSync: true,
  });

  protected readonly info = signal<GetOfferingInfoResponse | undefined>(undefined);
  protected readonly notFound = signal(false);
  protected readonly failed = signal(false);
  protected readonly notStudent = signal(false);
  protected readonly error = signal(false);
  /** A removal found the window closed meanwhile: nothing was removed (slice 2D.27). */
  protected readonly closedNow = signal(false);
  protected readonly busy = signal(false);
  /** The sheet *Trotzdem einschreiben* is open. */
  protected readonly sheet = signal(false);
  /** The page took the student's own action: the line under the title. */
  protected readonly done = signal<'' | 'enrolled'>('');
  /** What a removal or a pick took out of the plan, which the toast offers to bring back. */
  protected readonly removed = signal<Undo | undefined>(undefined);
  /** The alternative picked for the place asked for ('' for *Kein Ersatz*). */
  protected readonly alt = signal('');
  private asked = 0;

  private readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));
  protected readonly offering = computed(() => this.info()?.offering);
  /** The enrolment window of the epoch is open: a place can be asked for and an alternative named. */
  protected readonly windowOpen = computed(() => takesEnrolments(this.info()?.epoch));
  /**
   * A pick is possible from the opening of the window until the epoch is over; after the window closed it carries
   * the warning *Einschreibefenster geschlossen* and waits for a decision (slice 2C.4; UJ-02.E6).
   */
  protected readonly canPick = computed(() => {
    const e = this.info()?.epoch;
    return (
      !!e &&
      this.canAct() &&
      !this.binding() &&
      (takesEnrolments(e) ||
        e.state === EpochState.EPOCH_STATE_RUNNING ||
        (e.state === EpochState.EPOCH_STATE_PLANNED && e.enrolmentClosed))
    );
  });
  protected readonly title = computed(() => {
    const o = this.offering();
    return o ? (o.fields?.groupLabel ? `${o.moduleTitle} · ${o.fields.groupLabel}` : o.moduleTitle) : '';
  });
  protected readonly over = computed(() => {
    const i = this.info();
    return i?.offering && i.epoch
      ? this.i18n.t('plan.info.over', { epoch: epochLabel(this.i18n, i.epoch), when: slotText(this.i18n, i.offering) })
      : '';
  });
  protected readonly when = computed(() => {
    const o = this.offering();
    return o ? slotText(this.i18n, o) : '';
  });
  /** "Dienstag, 13:30–15:45 (zwei Zeitfenster)"; an offering without a fixed time says so. */
  protected readonly windowText = computed(() => {
    const o = this.offering();
    const f = o?.fields;
    if (!o || !f || f.noFixedTime || f.weekday < 1) return o ? slotText(this.i18n, o) : '';
    return this.i18n.t(f.lastWindow > f.firstWindow ? 'plan.info.window.two' : 'plan.info.window', {
      day: this.i18n.t(LONG_DAYS[f.weekday - 1]),
      start: o.startsAt,
      end: o.endsAt,
    });
  });
  protected readonly line = computed(() => {
    const i = this.info();
    if (!i) return '';
    const state = planLine(i);
    return state === 'clash'
      ? this.i18n.t('plan.info.line.clash', { title: i.clashWith.map((c) => c.title).join(', ') })
      : this.i18n.t(state === 'in' ? 'plan.info.line.in' : 'plan.info.line.free');
  });
  protected readonly clash = computed(() => (this.info()?.clashWith.length ?? 0) > 0 && !this.info()?.enrolment);
  protected readonly studyTime = computed(() => this.offering()?.moduleKind === ModuleKind.MODULE_KIND_STUDY_TIME);
  protected readonly kind = computed(() => {
    const o = this.offering();
    if (!o) return '';
    return artLabel(o, this.studyTime() ? this.i18n.t('plan.kind.studyTime') : kindName(this.i18n, o.moduleKind));
  });
  protected readonly kindHelp = computed(() => {
    const k = KINDS.find((x) => x.kind === this.offering()?.moduleKind);
    return k ? this.i18n.t(k.help) : '';
  });
  protected readonly ws = computed(() => {
    const o = this.offering();
    if (!o) return '';
    return noHours(o.moduleKind) || o.workloadTenths === 0
      ? this.i18n.t('plan.search.noWs')
      : this.i18n.t('plan.ws', { n: tenths(o.workloadTenths, this.decimal()) });
  });
  protected readonly wsLine = computed(() => {
    const p = this.info()?.plan;
    if (this.offering()?.excludedFromEvaluation) return `${this.ws()} · ${this.i18n.t('plan.excluded.long')}`;
    if (!p || noHours(this.offering()?.moduleKind)) return this.ws();
    return this.i18n.t('plan.info.ws.target', {
      ws: this.ws(),
      min: tenths(p.targetMinTenths, this.decimal()),
      max: tenths(p.targetMaxTenths, this.decimal()),
    });
  });
  protected readonly room = computed(() => {
    const o = this.offering();
    return o ? roomText(this.i18n, o) : '';
  });
  protected readonly goals = computed(() => this.info()?.learningGoals ?? []);
  protected readonly ownTime = computed(() => !!this.offering()?.fields?.ownStart);
  /**
   * *Schnuppern*: before the pick, while choosing is open and the student has no enrolment in it. Staff who act for the student leave
   * the trial, the alternative and the conversion of a trial to her and her guardians, unless only the coach enrols her.
   */
  protected readonly canTrial = computed(
    () => this.canPick() && this.forFamily() && !!this.info() && !this.info()?.enrolment && !this.info()?.rejected,
  );
  /** Taking the enrolment back: inside the window, and for one that waits for a decision at any time. */
  protected readonly canRemove = computed(
    () =>
      this.canAct() &&
      !this.binding() &&
      !this.whole() &&
      !this.trial() &&
      (this.windowOpen() || this.info()?.enrolment?.status === EnrolmentStatus.ENROLMENT_STATUS_PENDING),
  );
  /** The coach confirmed the plan: the student and her guardians only read the offering (slice 2D.6; UJ-15.S37). */
  protected readonly binding = computed(() => bound(this.info()?.plan, this.api.behalf()));
  /** The hint shows only to someone who could otherwise change the plan (as on the planner). */
  protected readonly boundHint = computed(() => {
    return this.binding() && this.canAct() && !epochOver(this.info()?.epoch)
      ? confirmedHint(this.i18n, this.child())
      : '';
  });
  /** The child a guardian looks at. */
  protected readonly child = computed(() => this.api.children().find((c) => c.studentId === this.api.child()));
  /** The caller may change the plan (the rule of the student's level, issue 423); until the answer is there nothing says otherwise. */
  protected readonly canAct = computed(() => this.info()?.canAct ?? true);
  /** What else the family alone does (a trial, an alternative) is hers: of the family, or of the coach where only she enrols. */
  protected readonly forFamily = computed(
    () => !this.api.behalf() || this.info()?.enrolledBy === EnrolledBy.ENROLLED_BY_COACH,
  );
  /** The enrolment waits for a decision: its button reads *Einschreibung zurückziehen* (board OfferingInfo). */
  protected readonly waiting = computed(
    () => this.info()?.enrolment?.status === EnrolmentStatus.ENROLMENT_STATUS_PENDING,
  );
  protected readonly trial = computed(() => this.info()?.enrolment?.trial ?? false);
  protected readonly state = computed(() => {
    const t = trialChip(this.info()?.enrolment);
    if (t) return { key: t.key, tone: t.tone, icon: t.tone === 'ok' ? 'check' : 'clock' } as const;
    const key = stateOf(this.info()?.enrolment?.status);
    return key
      ? (
          {
            in: { key: 'plan.search.state.in', tone: 'ok', icon: 'check' },
            asked: { key: 'plan.asked', tone: 'accent', icon: 'clock' },
            waiting: { key: 'plan.waiting', tone: 'warn', icon: 'clock' },
            waitlisted: { key: 'plan.waitlisted', tone: 'warn', icon: 'clock' },
            drawn: { key: 'plan.confirmed', tone: 'ok', icon: 'check' },
          } as const
        )[key === 'in' && this.info()?.enrolment?.drawn ? 'drawn' : key]
      : undefined;
  });

  /** *Zurückgewiesen* with who decided and the comment (slice 2C.2; UJ-16.S7), empty without a rejection. */
  protected readonly rejectedBy = computed(() => {
    const r = this.info()?.rejected;
    return r ? rejectedBy(this.i18n, r) : '';
  });

  protected readonly weeks = computed<WeekView[]>(() =>
    (this.info()?.weeks ?? []).map((w) => ({
      position: w.position,
      title: this.i18n.t('modules.weeks.week', { n: w.position, dates: weekDates(w.weekStart, w.weekEnd) }),
      closing: w.closing,
      current: w.current,
      rows: weekRows(w.texts),
    })),
  );

  protected readonly rules = computed(() =>
    (this.info()?.rules ?? []).map((r: RuleCheck) => ({
      met: r.met,
      text: ruleText(this.i18n, r.rule!),
      detail: r.met && r.metEpoch > 0 ? this.i18n.t('plan.info.rule.metEpoch', { n: r.metEpoch }) : '',
    })),
  );

  /** The alternatives to choose from: only for a limited offering, before the place is asked for or while it waits for the draw. */
  protected readonly alternatives = computed(() =>
    (this.info()?.alternatives ?? []).map((a) => ({
      id: a.offeringId,
      title: a.title,
      label: [
        a.title,
        a.workloadTenths > 0 ? this.i18n.t('plan.ws', { n: tenths(a.workloadTenths, this.decimal()) }) : '',
        a.maxParticipants > 0 ? this.i18n.t('plan.info.alt.max', { max: a.maxParticipants }) : '',
      ]
        .filter(Boolean)
        .join(' · '),
    })),
  );
  protected readonly showAlt = computed(() => {
    const i = this.info();
    const st = i?.enrolment?.status;
    return (
      // Only a draw needs one: for a place that is asked for, not for a pick that waits for a decision.
      (i?.offering?.fields?.maxParticipants ?? 0) > 0 &&
      (!!i?.enrolment || this.action() === 'ask') &&
      !this.gaveUp() &&
      this.windowOpen() &&
      this.canAct() &&
      (this.forFamily() ? !this.api.behalf() || !i?.enrolment : false) &&
      !this.binding() &&
      this.alternatives().length > 0 &&
      (!i?.enrolment || st === EnrolmentStatus.ENROLMENT_STATUS_REQUESTED)
    );
  });
  /** She has just taken her enrolment here back: the page offers what else is at this time, each with its own button (issue 429). */
  protected readonly gaveUp = signal(false);
  protected readonly replacements = computed(() =>
    this.gaveUp() && !this.info()?.enrolment && this.canPick() ? this.alternatives() : [],
  );
  /** The replacement she chose, while its warnings are open in the sheet. */
  protected readonly chosen = signal<{ info: GetOfferingInfoResponse; title: string } | undefined>(undefined);
  protected readonly chosenLines = computed(() => {
    const i = this.chosen()?.info;
    return i ? warningLines(this.i18n, i.warnings, i.rules, i.clashWith) : [];
  });
  protected readonly chosenGoes = computed(() => {
    const goes = this.chosen()?.info.clashWith.filter((w) => w.goes) ?? [];
    return goes.length > 0
      ? goesLine(
          this.i18n,
          goes.map((w) => w.title),
        )
      : '';
  });
  /** *Platz angefragt. Am 09.10. erfährst du, ob er bestätigt ist; dein Ersatz ist Töpfern.* */
  protected readonly askedLine = computed(() => {
    const i = this.info();
    if (i?.enrolment?.status !== EnrolmentStatus.ENROLMENT_STATUS_REQUESTED) return '';
    const day = date(i.epoch?.dates?.enrolmentLastDay, false);
    // Before the window of its epoch opens (the year planning, slice 2D.21): the draw is at the close of that window.
    if (i.epoch?.yearPlanningOpen) return this.i18n.t('plan.info.asked.year', { n: String(i.epoch.number) });
    const alt = i.alternatives.find((a) => a.offeringId === i.enrolment?.alternativeOfferingId);
    return alt
      ? this.i18n.t('plan.info.asked.alt', { date: day, alt: alt.title })
      : this.i18n.t('plan.info.asked', { date: day });
  });

  /** "Vortritt: 11H". */
  protected readonly priority = computed(() => offeringPriority(this.i18n, this.offering()));

  protected readonly places = computed(() => {
    const o = this.offering();
    if (!o) return { big: '', percent: 0, over: false, max: 0, draw: '' };
    const max = o.fields?.maxParticipants ?? 0;
    const n = o.enrolled + o.requested;
    return {
      max,
      draw:
        max > 0 && n > max
          ? this.i18n.t('plan.info.places.draw', { date: date(this.info()?.epoch?.dates?.enrolmentLastDay, false) })
          : '',
      over: max > 0 && n > max,
      percent: max > 0 ? Math.min(100, Math.round((100 * n) / max)) : 0,
      big:
        max === 0
          ? this.i18n.t('plan.info.places.none', { n: o.enrolled })
          : n > max
            ? this.i18n.t('plan.info.places.over', { n, max })
            : this.i18n.t('plan.info.places.some', { n, max }),
    };
  });

  protected readonly action = computed<Action>(() => {
    const i = this.info();
    return i && !this.whole() ? actionOf(i, this.canPick()) : '';
  });
  protected readonly actionLabel = computed(() => {
    switch (this.action()) {
      case 'ask':
        return this.i18n.t('plan.search.act.ask');
      case 'warn':
        return this.i18n.t('plan.search.act.warn');
      case 'enrol':
        return this.i18n.t('plan.search.act.enrol');
      default:
        return '';
    }
  });
  /** The warnings a pick would be saved with, before the tap. */
  protected readonly warnings = computed(() => {
    const i = this.info();
    return i && !i.enrolment && !i.rejected && !this.binding()
      ? warningLines(this.i18n, i.warnings, i.rules, i.clashWith)
      : [];
  });
  /** The choices the pick takes out of the plan, named in the sheet before it is saved; "" for none. */
  protected readonly goes = computed(() => {
    const i = this.info();
    return i && !i.enrolment
      ? goesLine(
          this.i18n,
          i.clashWith.filter((w) => w.goes).map((w) => w.title),
        )
      : '';
  });
  /** *Für alle Epochen einschreiben* takes nothing out of a plan: what a single pick would take stays and clashes, and the page says so. */
  protected readonly seriesClash = computed(() => {
    const titles = (this.info()?.clashWith ?? []).filter((w) => w.goes).map((w) => w.title);
    return titles.length > 0 ? this.i18n.t('plan.series.clash', { titles: titles.join(', ') }) : '';
  });
  /** The offering is in a series marked *Nur für alle Epochen* (slice 2D.23): one action enrols in all, no single epoch is removed. */
  protected readonly whole = computed(() => !!this.offering()?.series?.wholeYear);
  /** The epochs of the series from this offering's epoch on: the choices of *Für alle Epochen einschreiben* (slice 2D.22); all of a whole-year series. */
  protected readonly seriesStarts = computed(() => {
    const o = this.offering();
    const epochs = o?.series?.epochs ?? [];
    return epochs.length > 1
      ? o?.series?.wholeYear
        ? [...epochs]
        : epochs.filter((n) => n >= (o?.epochNumber ?? 0))
      : [];
  });
  /** The epoch the series action starts from: the one chosen, else this offering's own. */
  protected readonly seriesFrom = signal(0);
  protected readonly seriesStart = computed(() => this.seriesFrom() || this.seriesStarts()[0] || 0);
  /** The enrolment in the whole series is offered while a single one is. */
  protected readonly canSeries = computed(
    () =>
      this.seriesStarts().length > 0 &&
      this.canPick() &&
      !this.trial() &&
      !this.rejectedBy() &&
      (!this.whole() || !this.info()?.enrolment),
  );
  /** *In 3 Epochen eingeschrieben: Epoche 3, 4, 5.* after the action. */
  protected readonly seriesDone = signal('');
  /** The status line under the title of the action bar after the student's own action. */
  protected readonly status = computed(() => {
    const d = this.done();
    return d ? this.i18n.t('plan.info.done.in', { title: this.title() }) : '';
  });

  constructor() {
    // The toast of a removal goes for good once the plan is bound or the window closed: a plan sent back or a
    // window opened again later shows no old *Rückgängig* (slice 2D.8).
    effect(() => {
      if (this.binding() || !this.windowOpen()) untracked(() => this.removed.set(undefined));
    });
    effect(() => {
      const id = this.id();
      this.api.changes();
      untracked(() => void this.load(id));
    });
  }

  private async load(id: string): Promise<void> {
    const mine = ++this.asked;
    try {
      const answer = await this.api.offeringInfo(id);
      if (mine !== this.asked) return;
      this.info.set(answer);
      // The alternative of the enrolment, else the choice made so far if it is still on offer.
      const kept = answer.enrolment
        ? answer.enrolment.alternativeOfferingId
        : answer.alternatives.some((a) => a.offeringId === this.alt())
          ? this.alt()
          : '';
      this.alt.set(kept);
      this.failed.set(false);
      this.notFound.set(false);
    } catch (e) {
      if (mine !== this.asked) return;
      if (e instanceof GrpcError && e.code === GrpcStatus.PERMISSION_DENIED) this.notStudent.set(true);
      else if (e instanceof GrpcError && e.code === GrpcStatus.NOT_FOUND) this.notFound.set(true);
      else this.failed.set(true);
    }
  }

  /** The action: a pick without a warning is saved; one with a warning opens the sheet. */
  protected async enrol(note = ''): Promise<void> {
    const i = this.info();
    if (!i || this.busy() || !this.action()) return;
    if ((this.action() === 'warn' || this.goes()) && !this.sheet()) {
      this.sheet.set(true);
      return;
    }
    const ask = (i.offering?.fields?.maxParticipants ?? 0) > 0 && i.warnings.length === 0;
    await this.change(async () => {
      const student = this.api.child();
      const got = await this.api.enrol(crypto.randomUUID(), i.offering!.id, '', note, this.showAlt() ? this.alt() : '');
      this.done.set(i.warnings.length > 0 || ask ? '' : 'enrolled');
      const went = i.clashWith.filter((w) => got.removedEnrolmentIds.includes(w.enrolmentId)).map((w) => w.title);
      this.removed.set(undoOf(student, got.removalId, went));
      this.settled();
    });
    this.sheet.set(false);
  }

  /** What the page offered after a withdrawal is over. */
  private settled(): void {
    this.gaveUp.set(false);
  }

  /** *Einschreiben* at a replacement: enrols in that offering; its warnings open the sheet first. */
  protected async replaceWith(id: string, title: string): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    try {
      const info = await this.api.offeringInfo(id);
      this.error.set(false);
      this.chosen.set({ info, title });
    } catch {
      this.error.set(true);
      return;
    } finally {
      this.busy.set(false);
    }
    if (this.chosenLines().length === 0 && !this.chosenGoes()) await this.enrolChosen();
  }

  protected async enrolChosen(note = ''): Promise<void> {
    const it = this.chosen();
    if (!it?.info.offering || this.busy()) return;
    const offering = it.info.offering;
    const gone = this.removed();
    let arrival = undefined as Arrival | undefined;
    await this.change(async () => {
      const student = this.api.child();
      const got = await this.api.enrol(crypto.randomUUID(), offering.id, '', note);
      const went = it.info.clashWith.filter((w) => got.removedEnrolmentIds.includes(w.enrolmentId)).map((w) => w.title);
      arrival = {
        studentId: student,
        epochId: it.info.epoch?.id ?? '',
        text: this.i18n.t(replacedKey(got.enrolment?.status), { title: it.title }),
        weekday: offering.fields?.weekday ?? 0,
        // What the new one took out comes back with it; else the offering of this page does, and the new one goes.
        undo:
          undoOf(student, got.removalId, went) ??
          (gone?.removal && got.enrolment ? { ...gone, took: got.enrolment.id } : undefined),
      };
    });
    this.chosen.set(undefined);
    if (!arrival) return;
    // What she came for is done: her week plan takes the place of the page of the old offering, which is no page to come back to.
    this.api.arrival = arrival;
    const student = this.api.behalf();
    await this.router.navigate(['/plan'], {
      queryParams: { epoch: arrival.epochId, ...(student ? { student } : {}) },
      replaceUrl: true,
    });
  }

  /** *Für alle Epochen einschreiben*: every offering of the series from the chosen epoch on, each under the rules of its epoch. */
  protected async enrolSeries(): Promise<void> {
    const i = this.info();
    const from = this.seriesStart();
    if (!i?.offering || !from || this.busy() || !this.canSeries()) return;
    this.seriesDone.set('');
    await this.change(async () => {
      const done = await this.api.enrolSeries(crypto.randomUUID(), i.offering!.id, from);
      const n = done.epochNumbers.length;
      const one = n === 1;
      this.seriesDone.set(
        this.i18n.t(one ? 'plan.series.done.one' : 'plan.series.done.other', {
          n,
          epochs: this.i18n.t(one ? 'plan.series.epochs.one' : 'plan.series.epochs.other', {
            list: done.epochNumbers.join(', '),
          }),
        }),
      );
      this.done.set('');
      this.removed.set(undefined);
      this.settled();
    });
  }

  /** *Schnuppern*: the first tap opens the sheet, its button saves the trial with the note. */
  protected async tryOut(): Promise<void> {
    const i = this.info();
    if (!i || this.busy() || !this.canTrial()) return;
    // A trial takes effect at once: no sheet, no note, nobody decides (slice 2F.8; REQ-CUST-ACAD-021).
    await this.change(async () => {
      await this.api.enrol(crypto.randomUUID(), i.offering!.id, '', '', '', true);
      this.done.set('');
      this.removed.set(undefined);
      this.settled();
    });
  }

  /** *Ausschreiben* of a trial: it disappears from the plan entirely, with no undo (slice 2F.8). */
  protected async removeTrial(): Promise<void> {
    const i = this.info();
    if (!i?.enrolment || this.busy() || !this.trial() || !this.canPick()) return;
    const id = i.enrolment.id;
    await this.change(async () => {
      await this.api.withdraw(crypto.randomUUID(), id);
      this.done.set('');
      this.removed.set(undefined);
      this.gaveUp.set(true);
    });
  }

  /** *Regulär einschreiben*: the trial becomes a regular enrolment, the normal rules apply. */
  protected async regular(): Promise<void> {
    const i = this.info();
    if (!i?.enrolment || this.busy() || !this.trial() || !this.canPick()) return;
    const id = i.enrolment.id;
    const alt = (i.offering?.fields?.maxParticipants ?? 0) > 0 ? this.alt() : '';
    await this.change(async () => {
      await this.api.convertTrial(crypto.randomUUID(), id, alt);
    });
  }

  /** *Aus dem Plan entfernen*: removes the enrolment; the toast offers *Rückgängig*. */
  protected async remove(): Promise<void> {
    const i = this.info();
    if (!i?.enrolment || this.busy() || !this.canPick()) return;
    const id = i.enrolment.id;
    const student = this.api.child();
    await this.change(async () => {
      const got = await this.api.withdraw(crypto.randomUUID(), id);
      this.closedNow.set(got.warnings.length > 0);
      if (got.warnings.length > 0) return;
      this.done.set('');
      this.removed.set(undoOf(student, got.removalId, [this.title()]));
      this.gaveUp.set(true);
    });
  }

  /** The choice of the alternative: saved at once while the place is asked for already. */
  protected async pickAlt(id: string): Promise<void> {
    const i = this.info();
    this.alt.set(id);
    if (!i?.enrolment || this.busy()) return;
    const enrolmentId = i.enrolment.id;
    await this.change(async () => {
      await this.api.setAlternative(crypto.randomUUID(), enrolmentId, id);
    });
  }

  protected async undo(): Promise<void> {
    const gone = this.removed();
    if (!gone || this.busy()) return;
    await this.change(async () => {
      this.removed.set((await this.api.undo(gone)).left);
      this.settled();
      // The pick of a swap is out of the plan again: its confirmation goes too.
      this.done.set('');
    });
  }

  private async change(call: () => Promise<void>): Promise<void> {
    this.busy.set(true);
    this.closedNow.set(false);
    try {
      await call();
      this.error.set(false);
    } catch (e) {
      // The coach confirmed the plan meanwhile: the reload shows the hint, which is the answer.
      this.error.set(!planConfirmed(e));
    } finally {
      this.busy.set(false);
    }
    await this.load(this.id());
  }
}
