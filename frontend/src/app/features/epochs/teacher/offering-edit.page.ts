import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Room, TimeGrid, TimeWindow, TimeWindowKind } from '../../../../gen/schulkern/core/v1/settings';
import { Epoch, EpochState, OfferingEffect } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Module, ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import {
  BusyOffering,
  Offering,
  OfferingFields,
  OfferingStatus,
  OfferingType,
  PlacePriority,
  PriorityRule,
  ProgrammeWeek,
  TeacherOption,
} from '../../../../gen/schulkern/epochs/v1/offerings';
import type { GetOfferingTimeWarningsRequest, TeamWarning } from '../../../../gen/schulkern/epochs/v1/teamday';
import { StudentOption } from '../../../../gen/schulkern/epochs/v1/catalog';
import { GridPriority } from '../../../../gen/schulkern/epochs/v1/enrolment_rules';
import { injectOwnNavigation } from '../../../core/own-navigation';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { officeView } from '../../../core/people/office';
import { SessionStore } from '../../../core/rpc/session.store';
import { BackLink } from '../../../core/back-link';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { TakenWarning } from '../../../../gen/schulkern/epochs/v1/epoch_copies';
import { CancelPanel } from '../office/cancel-panel';
import { KindsApi } from '../office/kinds.api';
import { artOf, copiedArt, gridsWithArt, movedArt, pickedArt, sameArt } from './arts';
import { KINDS, WORKLOADS, hours, kindName, meta, noHours } from './labels';
import { SaveAnyway } from '../office/team-warnings';
import { PriorityChoice, complete } from '../priority';
import { ModulesApi } from './modules.api';
import { unfitTime } from './time-question';
import { SeriesForm } from './series-form';
import {
  DAYS,
  effectText,
  epochLabel,
  nextEpoch,
  roomText,
  seatsText,
  slotText,
  weekDates,
  windowText,
} from './offering-labels';
import { Start, startGrid, unusedGrid } from './start-grid';

/** A cell of the week grid's pick variant, placed by weekday (column) and window position (row). */
interface Cell {
  key: string;
  column: number;
  row: number;
  kind: 'time' | 'blank' | 'fixed' | 'free' | 'busy' | 'selected';
  label: string;
  aria: string;
  weekday: number;
  position: number;
}

/** The texts of the week programme, by field; the order of the form. */
const WEEK_FIELDS = ['topic', 'input', 'tasks', 'handIn', 'timeNeeded'] as const;
type WeekField = (typeof WEEK_FIELDS)[number];

const WEEK_LABELS: Record<WeekField, I18nKey> = {
  topic: 'modules.weeks.topic',
  input: 'modules.weeks.input',
  tasks: 'modules.weeks.tasks',
  handIn: 'modules.weeks.handIn',
  timeNeeded: 'modules.weeks.time',
};

/** Why the enrolment of a child taken along needs a reason (TakenWarning.warnings). */
const TAKEN_WHY: Readonly<Record<string, I18nKey | undefined>> = {
  RULE_GRADE: 'modules.offer.taken.why.grade',
  RULE_PREREQUISITE: 'modules.offer.taken.why.prerequisite',
  RULE_AGREEMENT: 'modules.offer.taken.why.agreement',
  CLASH: 'modules.offer.taken.why.clash',
  WINDOW_CLOSED: 'modules.offer.taken.why.closed',
  CAPACITY: 'modules.offer.taken.why.capacity',
};

/** The longest text of a cell of the week programme. */
const WEEK_MAX = 200;

/** A school week of the form: its entry and the texts as typed. */
interface WeekRow {
  week: ProgrammeWeek;
  values: Record<WeekField, string>;
  /** The fields over the limit after a save was tried. */
  tooLong: Partial<Record<WeekField, boolean>>;
}

/**
 * Offer a module for an epoch (board OfferingEdit; slice 2A.4, UJ-14.S15, E5): the epoch, one time
 * window picked on the week grid or *Ohne feste Zeit*, the room and the maximum; saved as a draft or
 * released. /modules/:id/offer starts a new offering; with ?offering=<id> it changes one, also a released one,
 * at once (wish 354). After a release the released card shows; *Angebot noch einmal ändern* opens the form again. Slice 2A.5
 * (UJ-14.S8, E9) adds the length of one or two consecutive windows and the minimum of places. Slice
 * 2A.6 adds the topic, *Weitere Angaben* (weekly hours, pass mark, second teacher, group), the warning
 * TEACHER_BUSY with a reason (UJ-14.E2), *Angebot absagen* on a released offering, and ?from=<id>:
 * a new offering with the values of an earlier one but its topic (*Mit anderer Zeit anbieten*,
 * UJ-14.S10). Slice 2A.7 adds the office state (UJ-14.S17): at /modules/offer the school admin picks
 * the module and the teacher it is for (the module's author first; the teacher is told), with the
 * epoch from ?epoch=<id>; for the office the way back leads to the offerings of the epoch. Slice 2A.10
 * adds the week programme (*Wochenprogramm*, UJ-14.S24, E19): one row per school week with five
 * optional texts, saved on its own in every state.
 */
@Component({
  selector: 'sk-offering-edit-page',
  imports: [
    RouterLink,
    Button,
    Chip,
    Field,
    Input,
    Icon,
    CancelPanel,
    PriorityChoice,
    SeriesForm,
    BackLink,
    SaveAnyway,
  ],
  templateUrl: './offering-edit.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OfferingEditPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ModulesApi);
  private readonly go = injectOwnNavigation();
  private readonly activated = inject(ActivatedRoute);
  private readonly route = this.activated.snapshot;

  private readonly kinds = inject(KindsApi);
  protected readonly moduleId: string = this.route.paramMap.get('id') ?? '';
  /** /modules/offer: the school admin picks the module and its teacher (slice 2A.7). */
  protected readonly pickModule = this.moduleId === '';
  /** The office's view: the way back leads to the catalog. */
  protected readonly office = officeView(inject(SessionStore).view());
  /** Every module of the school, by title, to pick from. */
  protected readonly modules = signal<readonly Module[]>([]);
  /** The teacher a new offering is for: "" for the caller. */
  protected readonly teacherId = signal('');
  protected readonly value = value;
  protected readonly epochLabel = (e: Epoch) => epochLabel(this.i18n, e);

  protected readonly module = signal<Module | null>(null);
  protected readonly epochs = signal<readonly Epoch[]>([]);
  protected readonly own = signal<readonly Offering[]>([]);
  protected readonly rooms = signal<readonly Room[]>([]);
  /** Every time window of the school; `windows` are those of the chosen grid. */
  private readonly allWindows = signal<readonly TimeWindow[]>([]);
  /** The school's time grids; the select shows from two on (slice 2D.10). */
  protected readonly grids = signal<readonly TimeGrid[]>([]);
  protected readonly manyGrids = computed(() => this.grids().length > 1);
  /** The grid of the form: the offering's own, else the default grid; empty with one grid. */
  protected readonly gridId = signal('');
  /** What the grid of a new offering follows from, and whether one was chosen by hand: then no other module or teacher changes it. */
  private start: Start = { offerings: [], teachers: [], studentsGridId: '' };
  private gridPicked = false;
  /** The hint under *Zeitraster* when no class uses the chosen grid (UJ-14.S40). */
  protected readonly gridHint = computed(() =>
    unusedGrid(this.grids(), this.gridId()) ? this.i18n.t('modules.offer.timeGrid.unused') : undefined,
  );
  protected readonly windows = computed(() =>
    this.manyGrids() ? this.allWindows().filter((w) => w.gridId === this.gridId()) : this.allWindows(),
  );
  /** The offering is of an ended epoch and its module changed since: it takes nothing over any more. */
  private readonly keepsPast = computed(() => {
    const o = this.offering();
    return !!o?.keepsPast && o.fields?.epochId === this.epochId();
  });
  /** The Modulform chosen for this offering alone; UNSPECIFIED takes the module's, which is only the template (issue 427). */
  protected readonly form = signal(ModuleKind.MODULE_KIND_UNSPECIFIED);
  /** The Modulform of the offering: the chosen one, else the module's; an offering of an ended epoch keeps the one it was held with. */
  protected readonly kind = computed(() =>
    this.keepsPast() ? this.offering()!.moduleKind : this.form() || this.module()?.kind,
  );
  protected readonly forms = KINDS;
  /** What was held is held: the Modulform of an epoch that has ended does not change any more. */
  protected readonly formFixed = computed(
    () => !!this.offering() && this.epoch()?.state === EpochState.EPOCH_STATE_DONE,
  );
  /** The kinds (*Arten*) of every grid (slice 2D.11): the field *Art* offers those of the form's grid for the Modulform. */
  private readonly types = signal<readonly OfferingType[]>([]);
  /** False when the kinds did not load: a save then sends the Art the offering has. */
  private readonly typesLoaded = signal(false);
  /** The Art the offering names; empty for none (it then takes over the module's, else shows the first of its kind). */
  protected readonly typeId = signal('');
  protected readonly typeOptions = computed(() =>
    this.types().filter((t) => t.gridId === this.gridId() && t.kind === this.kind()),
  );
  /** The Art the module names; undefined when it names none, the grid has none of that name or the offering keeps the past. */
  private readonly moduleType = computed(() => {
    const m = this.module();
    const art = m && !this.keepsPast() && !this.form() ? artOf(m) : '';
    return art
      ? this.typeOptions().find((t) => sameArt(artOf({ typeLabel: t.label, typeBuiltin: !t.label }), art))
      : undefined;
  });
  /** What the offering shows without a choice of its own: the module's Art, else the first of the kind in the grid. */
  private readonly taken = computed(() => (this.moduleType() ?? this.typeOptions()[0])?.id ?? '');
  /** The Art the field shows: the chosen one, else the one taken over. */
  protected readonly typeShown = computed(
    () => this.typeOptions().find((t) => t.id === this.typeId())?.id ?? this.taken(),
  );
  /**
   * *Art «Kochen» gibt es in diesem Raster nicht.*: the module's Art when the grid has none of that name. The built-in name
   * needs none: it shows anyway where the grid has no Art of the Modulform.
   */
  protected readonly typeMissing = computed(() => {
    const m = this.module();
    const builtin = !!m?.typeBuiltin && this.typeOptions().length > 0;
    const name = !m || this.keepsPast() || this.form() ? '' : builtin ? this.kindLabel() : m.typeLabel;
    return name && this.typesLoaded() && !this.moduleType() ? this.i18n.t('modules.offer.art.missing', { name }) : '';
  });
  /** The offering as saved; null while new. */
  protected readonly offering = signal<Offering | null>(null);
  protected readonly failed = signal(false);

  /** *Vortritt für Klassenstufen* (wish 441; REQ-CUST-ACAD-090): the rule of this offering, the default of the school until one is chosen. */
  protected readonly priority = signal<PlacePriority>({ rule: PriorityRule.PRIORITY_RULE_SCHOOL, grades: [] });
  protected readonly priorityRules = [
    PriorityRule.PRIORITY_RULE_SCHOOL,
    PriorityRule.PRIORITY_RULE_NONE,
    PriorityRule.PRIORITY_RULE_GRADES,
  ];
  /** What the default of the school gives in each time grid. */
  private readonly gridPriorities = signal<readonly GridPriority[]>([]);
  protected readonly schoolPriority = computed(() => {
    const list = this.gridPriorities();
    return (list.find((g) => g.gridId === this.gridId()) ?? (list.length === 1 ? list[0] : undefined))?.grades ?? [];
  });
  /** It holds only with a maximum, and the draw fixes it. */
  protected readonly priorityOff = computed(() => !!this.offering()?.priorityFixed || !this.max().trim());
  protected readonly priorityHelp = computed<I18nKey>(() =>
    this.offering()?.priorityFixed
      ? 'plan.priority.fixed'
      : this.max().trim()
        ? 'plan.priority.formHelp'
        : 'plan.priority.needsMax',
  );

  protected readonly epochId = signal('');
  protected readonly noFixedTime = signal(false);
  protected readonly weekday = signal(0);
  /** *Eigene Zeit* (slice 2A.12, UJ-14.S25): the weekday, a start and an end instead of windows. */
  protected readonly ownTime = signal(false);
  protected readonly ownStart = signal('');
  protected readonly ownEnd = signal('');
  /** The first chosen window (its position); the chosen windows are `length` consecutive ones from it. */
  protected readonly position = signal(0);
  /** *Dauer*: 1 or 2 time windows. */
  protected readonly length = signal<1 | 2>(1);
  protected readonly roomId = signal('');
  protected readonly min = signal('');
  protected readonly max = signal('');
  /** The further fields (slice 2A.6). */
  protected readonly topic = signal('');
  protected readonly group = signal('');
  /** The offerings of the module that become G1 when this second group is saved. */
  private relabel: Offering[] = [];
  protected readonly pass = signal('');
  /** What the school asks for a completion (REQ-CUST-ACAD-103): a new offering begins with it, until somebody types. */
  private proposedPass = '';
  /** Weekly hours in tenths; 0 until the module is loaded. */
  protected readonly workload = signal(0);
  protected readonly second = signal('');
  /** A personal offering (slice 2B.4, UJ-14.S13): the student it is for and her name; "" for everyone. */
  protected readonly personal = signal('');
  protected readonly personalName = signal('');
  protected readonly personalQuery = signal('');
  protected readonly personalFound = signal<readonly StudentOption[]>([]);
  private searched = 0;
  protected readonly teachers = signal<readonly TeacherOption[]>([]);
  /** The second teacher's choice: every teacher but the one it is for. */
  protected readonly seconds = computed(() => this.teachers().filter((t) => t.userId !== this.teacherId()));
  /** Where the form was opened: from the list of the epoch, from the teacher's offering page, else from the own modules. */
  private readonly back = this.route.queryParamMap.get('back');
  /** Where the way back leads: the page the form was opened from; the office always comes from the epoch's offerings. */
  protected readonly backLink = computed(() => {
    const id = this.route.queryParamMap.get('offering');
    if (this.back === 'offering' && id)
      return {
        path: `/modules/offering/${id}`,
        query: {},
        text: 'modules.offer.backOffering',
        to: 'modules.offer.backOffering',
      } as const;
    if (this.office || this.back === 'catalog')
      return {
        path: '/modules/catalog',
        query: { epoch: this.epochId() },
        text: 'modules.offer.backOffice',
        to: 'modules.offer.toCatalog',
      } as const;
    return { path: '/modules', query: {}, text: 'modules.mine', to: 'modules.offer.toModules' } as const;
  });
  /** *Weitere Angaben* open. */
  protected readonly more = signal(false);
  /** The offerings a teacher of it already teaches then: the release held back (TEACHER_BUSY). */
  protected readonly busy = signal<readonly BusyOffering[]>([]);
  /** The released offerings in the same room then: the release held back (ROOM_BUSY, slice 2A.8). */
  protected readonly roomBusy = signal<readonly BusyOffering[]>([]);
  /** What does not fit about its time for its teachers: nothing is saved before *Trotzdem speichern* (issue 565). */
  protected readonly unfit = signal<readonly TeamWarning[]>([]);
  /** What *Trotzdem speichern* goes on with, and the time and teachers that need no question (any more). */
  private asked: 'save' | 'release' = 'save';
  private settled = '';
  /** It has no lead teacher: the release held back (NO_LEAD). */
  protected readonly noLead = signal(false);
  /** The children of a copy whose enrolment needs a reason: the release held back (TAKEN_ALONG, issue 559). */
  protected readonly takenWarned = signal<readonly TakenWarning[]>([]);
  protected readonly enrolledLine = signal('');
  /** The room the warning ROOM_BUSY names, as the server answered it. */
  private readonly busyRoom = signal('');
  protected readonly reason = signal('');
  protected readonly triedReason = signal(false);
  /** The message of the notice of a change of a released offering (slice 2D.2). */
  protected readonly message = signal('');
  /** What saving the form would do to the enrolled students (slice 2D.2): a preview of the server, latest wins. */
  protected readonly effect = signal<OfferingEffect | undefined>(undefined);
  private previewed = 0;
  /** The maximum is below the confirmed students: nothing is saved without a reason (CAPACITY, UJ-14.E13). */
  protected readonly capacity = signal(false);
  /** The other Modulform leaves plans below their target: the reason is asked for too (WORKLOAD_LOW, UJ-02.S113). */
  protected readonly low = signal(false);
  protected readonly needsReason = computed(() => this.capacity() || this.low());
  protected readonly capacityReason = signal('');
  protected readonly triedCapacity = signal(false);
  /** Who the saved change told, for the line under the actions; "" when nobody was. */
  protected readonly informed = signal('');
  /** The school admin hands the offering to another teacher: "" keeps it. */
  protected readonly handOver = signal('');
  /** The week programme as the form holds it (slice 2A.10): empty until the offering exists. */
  protected readonly weeks = signal<readonly WeekRow[]>([]);
  protected readonly weekFields = WEEK_FIELDS;
  protected readonly weekLabels = WEEK_LABELS;
  protected readonly weekStatus = signal<I18nKey | null>(null);
  protected readonly weekFailed = signal(false);
  private weekKey = crypto.randomUUID();
  protected readonly weekDates = weekDates;
  /** *Angebot absagen*: the confirmation is shown. */
  protected readonly confirmCancel = signal(false);
  /**
   * What the server's cancel preview says about the offering: the enrolments a cancel ends (the school admin cancels
   * them with the panel of the office; a teacher's cancel is a request to her, UJ-14.E4).
   */
  protected readonly cancelHeld = signal(false);

  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  /** The released card instead of the form, right after a release. */
  protected readonly showReleased = signal(false);
  protected readonly status = signal<I18nKey | null>(null);
  protected readonly failedSave = signal(false);
  /** What the failed save says: the general text, or why the hand-over was refused (a locked account, slice 2D.8). */
  protected readonly failedText = signal<I18nKey>('modules.form.saveFailed');
  /** One key per save: a repeated click or a retry after a lost answer saves once. */
  private key = crypto.randomUUID();

  /** The epochs one can offer in: those that have not ended. */
  protected readonly openEpochs = computed(() =>
    this.epochs().filter((e) => e.state !== EpochState.EPOCH_STATE_DONE || e.id === this.epochId()),
  );
  protected readonly epoch = computed(() => this.epochs().find((e) => e.id === this.epochId()));
  /** The window of the epoch has not opened: a release makes the offering visible, enrolling follows. */
  protected readonly preWindow = computed(() => {
    const e = this.epoch();
    return !!e && e.state === EpochState.EPOCH_STATE_PLANNED && !e.enrolmentClosed;
  });
  protected readonly released = computed(() => this.offering()?.status === OfferingStatus.OFFERING_STATUS_RELEASED);
  /** The status a cancelled offering has; it has no series to form. */
  protected readonly cancelledStatus = OfferingStatus.OFFERING_STATUS_CANCELLED;
  protected readonly noHours = computed(() => noHours(this.kind()));
  /** An *Angebot* always has a fixed time: the form offers no *Ohne feste Zeit* (UJ-14.S33). */
  protected readonly needsTime = computed(() => this.kind() === ModuleKind.MODULE_KIND_OFFER);
  /** The weekly hours to pick: 1, 1,5, 2 and 3, and the module's own when it is another. */
  protected readonly workloads = computed(() => {
    const own = this.module()?.workloadTenths ?? 0;
    return own > 0 && !WORKLOADS.includes(own) ? [...WORKLOADS, own].sort((a, b) => a - b) : WORKLOADS;
  });
  protected readonly hours = (tenths: number) => hours(this.i18n, tenths);
  /** The line under *Weitere Angaben*: "2 WS · eine Lehrperson". */
  protected readonly moreSummary = computed(() => {
    const parts: string[] = [];
    if (!this.noHours()) parts.push(this.i18n.t('modules.ws', { n: hours(this.i18n, this.workload()) }));
    const second = this.teachers().find((t) => t.userId === this.second());
    parts.push(
      second ? this.i18n.t('modules.offer.more.with', { name: second.name }) : this.i18n.t('modules.offer.more.alone'),
    );
    if (this.pass().trim()) parts.push(this.i18n.t('modules.offer.more.pass', { n: this.pass().trim() }));
    if (this.group().trim()) parts.push(this.group().trim());
    if (this.personalName()) parts.push(this.i18n.t('modules.offer.personal.for', { name: this.personalName() }));
    return parts.join(' · ');
  });
  /**
   * The texts of the warnings that held the release back: TEACHER_BUSY ("Du unterrichtest am Di
   * 13:30–14:30 bereits «Holzwerkstatt II».") and ROOM_BUSY ("Der Raum «Zimmer 5» ist dann durch
   * «Robotik-Labor» belegt.").
   */
  protected readonly busyTexts = computed(() => [
    ...this.busy().map((b) =>
      this.i18n.t('modules.offer.busy', {
        slot: `${this.i18n.t(DAYS[b.weekday - 1])} ${b.startsAt}–${b.endsAt}`,
        title: b.moduleTitle,
      }),
    ),
    ...this.roomBusy().map((b) =>
      this.i18n.t('modules.offer.roomBusy', { room: this.busyRoom(), title: b.moduleTitle }),
    ),
    ...(this.noLead() ? [this.i18n.t('modules.offer.noLead')] : []),
    ...this.takenWarned().map((c) =>
      this.i18n.t('modules.offer.taken.warn', {
        name: c.name || this.i18n.t('modules.offer.taken.someone'),
        why: [...new Set(c.warnings.map((w) => this.i18n.t(TAKEN_WHY[w] ?? 'modules.offer.taken.why.other')))].join(
          ', ',
        ),
      }),
    ),
  ]);
  protected readonly overLine = computed(() => {
    const m = this.module();
    return m ? `${m.title} · ${meta(this.i18n, m)}` : '';
  });

  /** The chosen window, if any. */
  private readonly chosen = computed(() =>
    this.windows().find((w) => w.weekday === this.weekday() && w.position === this.position()),
  );
  /** The last chosen window: `length` windows from the first. */
  private readonly chosenLast = computed(() =>
    this.windows().find((w) => w.weekday === this.weekday() && w.position === this.position() + this.length() - 1),
  );
  protected readonly hasSlot = computed(() => !this.noFixedTime() && !this.ownTime() && !!this.chosen());
  /** The own time when the form holds a complete, valid one. */
  private readonly ownValid = computed(
    () =>
      !this.noFixedTime() &&
      this.ownTime() &&
      this.weekday() >= 1 &&
      !!this.ownStart() &&
      !!this.ownEnd() &&
      this.ownEnd() > this.ownStart(),
  );
  protected readonly slot = computed(() => {
    if (this.noFixedTime()) return this.i18n.t('modules.offer.noFixedTime');
    if (this.ownTime())
      return this.ownValid()
        ? `${this.i18n.t(DAYS[this.weekday() - 1])} ${this.ownStart()}–${this.ownEnd()}`
        : this.i18n.t('modules.offer.slot.none');
    const first = this.chosen();
    const last = this.chosenLast() ?? first;
    return first && last
      ? `${this.i18n.t(DAYS[first.weekday - 1])} ${first.startsAt}–${last.endsAt}`
      : this.i18n.t('modules.offer.slot.none');
  });

  protected readonly errors = computed(() => {
    const e: {
      time?: I18nKey;
      own?: I18nKey;
      min?: I18nKey;
      max?: I18nKey;
      minMax?: I18nKey;
      pass?: I18nKey;
      priority?: I18nKey;
    } = {};
    if (!this.priorityOff() && !complete(this.priority())) e.priority = 'plan.priority.missing';
    if (!this.noFixedTime() && this.ownTime()) {
      if (this.weekday() < 1 || !this.ownStart() || !this.ownEnd()) e.time = 'modules.offer.own.missing';
      else if (this.ownEnd() <= this.ownStart()) e.own = 'modules.offer.own.error';
    } else if (!this.noFixedTime() && !this.chosen()) e.time = 'modules.offer.time.error';
    const number = /^[1-9][0-9]{0,2}$/;
    const min = this.min().trim();
    const max = this.max().trim();
    if (min && !number.test(min)) e.min = 'modules.offer.max.error';
    if (max && !number.test(max)) e.max = 'modules.offer.max.error';
    if (!e.min && !e.max && min && max && Number(min) > Number(max)) e.minMax = 'modules.offer.minMax.error';
    const pass = this.pass().trim();
    if (pass && !(/^[0-9]{1,3}$/.test(pass) && Number(pass) >= 1 && Number(pass) <= 100))
      e.pass = 'modules.offer.pass.error';
    return e;
  });

  /** The week grid: one column per weekday, one row per window position; the caller's other offerings of the epoch in grey. */
  protected readonly cells = computed(() => {
    const ws = this.windows();
    const rows = Math.max(0, ...ws.map((w) => w.position));
    const busy = this.own().filter(
      (o) => o.id !== this.offering()?.id && o.fields?.epochId === this.epochId() && !o.fields.noFixedTime,
    );
    const out: Cell[] = [];
    for (let row = 1; row <= rows; row++) {
      out.push({
        key: `t${row}`,
        column: 1,
        row: row + 1,
        kind: 'time',
        label: String(row),
        aria: '',
        weekday: 0,
        position: row,
      });
      for (let day = 1; day <= 5; day++) {
        const base = { key: `${day}-${row}`, column: day + 1, row: row + 1, weekday: day, position: row };
        const w = ws.find((x) => x.weekday === day && x.position === row);
        const span = w ? `${this.i18n.t(DAYS[day - 1])} ${w.startsAt}–${w.endsAt}` : '';
        if (!w) {
          out.push({ ...base, kind: 'blank', label: '', aria: '' });
        } else if (w.kind === TimeWindowKind.TIME_WINDOW_KIND_FIXED) {
          out.push({ ...base, kind: 'fixed', label: w.label, aria: `${span}, ${w.label}` });
        } else if (
          this.ownValid()
            ? this.weekday() === day && this.ownStart() < w.endsAt && this.ownEnd() > w.startsAt
            : !this.noFixedTime() &&
              !this.ownTime() &&
              this.weekday() === day &&
              row >= this.position() &&
              row < this.position() + this.length()
        ) {
          // An own time stands in every window it overlaps, with its real times (placement rule).
          out.push({
            ...base,
            kind: 'selected',
            label: this.ownValid() ? `${this.ownStart()}–${this.ownEnd()}` : (this.module()?.code ?? ''),
            aria: this.i18n.t('modules.offer.cell.chosen', { slot: this.slot() }),
          });
        } else {
          const taken = busy.find((o) => o.fields!.weekday === day && o.startsAt < w.endsAt && o.endsAt > w.startsAt);
          out.push(
            taken
              ? {
                  ...base,
                  kind: 'busy',
                  label: taken.moduleCode,
                  aria: this.i18n.t('modules.offer.cell.busy', {
                    slot: span,
                    title: taken.moduleTitle,
                    code: taken.moduleCode,
                  }),
                }
              : {
                  ...base,
                  kind: 'free',
                  label: w.startsAt,
                  aria: this.i18n.t('modules.offer.cell.free', { slot: span }),
                },
          );
        }
      }
    }
    return out;
  });

  protected readonly days = DAYS;
  protected readonly roomText = (o: Offering) => roomText(this.i18n, o);
  protected readonly seatsText = (o: Offering) => seatsText(this.i18n, o);
  protected readonly slotText = (o: Offering) => slotText(this.i18n, o);
  protected readonly windowText = computed(() => windowText(this.i18n, this.epoch()));

  /** The line before saving: who is told, and how many plans get a double-booked window. */
  protected readonly effectLine = computed(() => {
    const o = this.offering();
    return o && this.released() ? effectText(this.i18n, this.effect(), o) : '';
  });
  /** *Die Wochenstunden ändern sich von 1 auf 0: 2 Kinder sind betroffen.* */
  protected readonly hoursLine = computed(() => {
    const e = this.effect();
    if (!e || e.hoursBefore === e.hoursAfter || e.hoursStudents === 0) return '';
    return this.i18n.t(e.hoursStudents === 1 ? 'modules.offer.form.hours.one' : 'modules.offer.form.hours.many', {
      old: hours(this.i18n, e.hoursBefore),
      new: hours(this.i18n, e.hoursAfter),
      n: e.hoursStudents,
    });
  });
  /** *Nora Keller: neu 21 WS, Ziel ab 22 WS.* */
  protected readonly shortLines = computed(() =>
    (this.effect()?.short ?? []).map((s) =>
      this.i18n.t('modules.offer.form.short', {
        name: s.name,
        n: hours(this.i18n, s.totalTenths),
        target: hours(this.i18n, s.targetTenths),
      }),
    ),
  );
  /** *11 / 6: Mehr bestätigte Einschreibungen als Plätze.* */
  protected readonly capacityText = computed(() =>
    this.overfull()
      ? this.i18n.t('modules.offer.capacity', { n: this.effect()?.confirmed ?? 0 })
      : this.i18n.t('modules.offer.capacity.fits'),
  );
  /** More are confirmed than the new maximum allows, as far as the reader's numbers say: the server may ask for a reason without it. */
  protected readonly overfull = computed(() => (this.effect()?.confirmed ?? 0) > this.fields().maxParticipants);

  /** What the effect depends on (time, room, places, teachers): typing in the other fields asks the server nothing. */
  private readonly previewKey = computed(() => {
    const f = this.fields();
    return JSON.stringify([
      f.noFixedTime,
      f.weekday,
      f.firstWindow,
      f.lastWindow,
      f.ownStart,
      f.ownEnd,
      f.roomId,
      f.maxParticipants,
      f.priority,
      f.secondTeacherId,
      f.kind,
      f.kind || this.offering()?.fields?.kind ? f.workloadTenths : 0,
      this.handOver(),
    ]);
  });

  constructor() {
    void this.load();
    // The effect of the form on the enrolled students, computed by the server for every state of the form.
    effect(() => {
      this.previewKey();
      const current = this.offering();
      const open = this.released() && !this.showReleased();
      untracked(() => {
        if (current && open) void this.preview(current.id, this.fields(), this.handOver());
        else {
          // No preview: an answer still on its way is stale and must not be applied.
          this.previewed++;
          this.effect.set(undefined);
          this.capacity.set(false);
          this.low.set(false);
        }
      });
    });
  }

  private async preview(offeringId: string, fields: OfferingFields, teacherId: string): Promise<void> {
    const mine = ++this.previewed;
    try {
      const answer = await this.api.changeOffering(crypto.randomUUID(), offeringId, fields, {
        preview: true,
        teacherId,
      });
      if (mine !== this.previewed) return;
      this.effect.set(answer.effect);
      this.capacity.set(answer.warnings.includes('CAPACITY'));
      this.low.set(answer.warnings.includes('WORKLOAD_LOW'));
    } catch {
      // A form the server refuses (a time still to choose) has no effect to show; saving says what is wrong.
      if (mine === this.previewed) {
        this.effect.set(undefined);
        this.capacity.set(false);
        this.low.set(false);
      }
    }
  }

  private async load(): Promise<void> {
    try {
      const offeringId = this.route.queryParamMap.get('offering');
      const fromId = this.route.queryParamMap.get('from');
      const [all, mine, settings, offering, from, types, priorities] = await Promise.all([
        this.pickModule ? this.api.all() : Promise.resolve([]),
        this.api.myOfferings(),
        this.api.schoolSettings(),
        offeringId ? this.api.offering(offeringId) : Promise.resolve(undefined),
        fromId && !offeringId ? this.api.offering(fromId) : Promise.resolve(undefined),
        // With the rest, so the form never shows before its *Art* and its epoch are known.
        this.kinds.list('').catch((error: unknown) => {
          console.warn('the kinds did not load', error);
          return null;
        }),
        this.api.gridPriorities().catch((error: unknown) => {
          console.warn('the priority of the school did not load', error);
          return [];
        }),
      ]);
      this.gridPriorities.set(priorities);
      const moduleId = this.moduleId || offering?.moduleId;
      const module = moduleId ? await this.api.get(moduleId) : undefined;
      this.modules.set(all);
      this.module.set(module ?? null);
      this.workload.set(module?.workloadTenths ?? 0);
      this.epochs.set(mine.epochs);
      this.own.set(mine.offerings);
      this.teachers.set(mine.teachers);
      if (this.pickModule && !offering && all[0]) this.chooseModule(all[0].id);
      this.rooms.set(settings?.rooms ?? []);
      this.allWindows.set(settings?.timeWindows ?? []);
      this.grids.set(settings?.timeGrids ?? []);
      this.types.set(types ?? []);
      this.typesLoaded.set(types !== null);
      this.start = mine;
      this.gridId.set(this.startsWith());
      if (offering) {
        this.take(offering);
        await this.loadWeeks(offering.id);
      } else {
        // *Mit anderer Zeit anbieten*: the values of the earlier offering, for the next epoch, without its topic.
        if (from) {
          this.values(from);
          this.gridPicked = true;
          this.topic.set('');
        }
        this.proposedPass = from ? '' : String(mine.proposedPassPercent || '');
        this.proposePass();
        const asked = this.route.queryParamMap.get('epoch');
        this.epochId.set(mine.epochs.find((e) => e.id === asked)?.id ?? nextEpoch(mine.epochs)?.id ?? '');
        if (from && module) {
          // Beside it in the same epoch it has the Modulform of that offering; in another one the module is the template again.
          const beside = from.fields?.epochId === this.epochId() && !!from.fields.kind;
          if (!beside) {
            this.form.set(ModuleKind.MODULE_KIND_UNSPECIFIED);
            this.typeId.set(copiedArt(from, module.kind));
            if (from.moduleKind !== module.kind) this.workload.set(module.workloadTenths);
          }
          if (this.needsTime()) this.noFixedTime.set(false);
        }
        // *Weitere Gruppe anbieten*: the next group's label, and the offering of the module without one becomes G1.
        const group = this.route.queryParamMap.get('group');
        if (group && module) {
          this.group.set(group);
          this.relabel = mine.offerings.filter(
            (o) =>
              o.moduleId === module.id &&
              o.fields?.epochId === this.epochId() &&
              o.status !== OfferingStatus.OFFERING_STATUS_CANCELLED &&
              !o.fields?.groupLabel,
          );
        }
      }
    } catch (error) {
      console.warn('the offering form did not load', error);
      this.failed.set(true);
    }
  }

  /** The office picks a module: its weekly hours, and its author as the teacher when she teaches. */
  protected chooseModule(id: string): void {
    const m = this.modules().find((x) => x.id === id);
    if (!m) return;
    this.module.set(m);
    this.workload.set(m.workloadTenths);
    this.typeId.set('');
    this.form.set(ModuleKind.MODULE_KIND_UNSPECIFIED);
    if (this.needsTime()) this.noFixedTime.set(false);
    const owner = this.teachers().some((t) => t.userId === m.ownerUserId) ? m.ownerUserId : '';
    this.teacherId.set(owner);
    if (this.second() === owner) this.second.set('');
    this.proposeGrid();
    this.proposePass();
    this.changed();
  }

  /** Only what ends with a completion begins with the percentage of the school. */
  private proposePass(): void {
    if (this.proposedPass) this.pass.set(this.noHours() ? '' : this.proposedPass);
  }

  protected typePass(text: string): void {
    this.proposedPass = '';
    this.pass.set(text);
    this.status.set(null);
  }

  /** The office picks the teacher the offering is for: her students' grid. */
  protected chooseTeacher(id: string): void {
    this.teacherId.set(id);
    if (this.second() === id) this.second.set('');
    this.proposeGrid();
    this.changed();
  }

  private proposeGrid(): void {
    if (this.gridPicked || this.offering() || this.grids().length === 0) return;
    this.useGrid(this.startsWith());
  }

  private startsWith(): string {
    const m = this.module();
    const withArt = m ? gridsWithArt(this.types(), m.kind, artOf(m)) : undefined;
    return startGrid(this.grids(), this.start, m?.id ?? '', this.teacherId(), withArt);
  }

  private take(o: Offering): void {
    this.offering.set(o);
    this.values(o);
    // What stands in the week already needs no question until its time or its teachers change.
    if (this.released()) this.settled = this.timeKey();
  }

  /**
   * *Angebot absagen*: reads what a cancel would do only now, not when the page opens (the preview of the school admin
   * would otherwise run on every visit). With enrolments the panel of the office opens (a teacher's cancel is a request,
   * UJ-14.E4), else the plain confirmation.
   */
  protected async askCancel(): Promise<void> {
    const current = this.offering();
    if (!current) return;
    try {
      const preview = await this.api.cancelWith(crypto.randomUUID(), current.id, { preview: true });
      this.cancelHeld.set(preview.held);
      this.confirmCancel.set(!preview.held);
    } catch (error) {
      console.warn('the cancel of the offering could not be previewed', error);
    }
  }

  /** The form's fields from an offering. */
  private values(o: Offering): void {
    const f = o.fields!;
    this.epochId.set(f.epochId);
    if (f.gridId && this.grids().some((g) => g.id === f.gridId)) this.gridId.set(f.gridId);
    this.typeId.set(f.typeId);
    this.form.set(f.kind);
    this.noFixedTime.set(f.noFixedTime);
    this.weekday.set(f.weekday);
    this.ownTime.set(f.ownStart !== '');
    this.ownStart.set(f.ownStart);
    this.ownEnd.set(f.ownEnd);
    this.position.set(f.firstWindow);
    this.length.set(f.lastWindow > f.firstWindow ? 2 : 1);
    this.roomId.set(f.roomId);
    this.min.set(f.minParticipants ? String(f.minParticipants) : '');
    this.max.set(f.maxParticipants ? String(f.maxParticipants) : '');
    if (f.priority) this.priority.set(f.priority);
    this.topic.set(f.topic);
    this.group.set(f.groupLabel);
    this.pass.set(f.passPercent ? String(f.passPercent) : '');
    this.workload.set(f.workloadTenths);
    this.second.set(f.secondTeacherId);
    this.personal.set(o.personalStudentId);
    this.personalName.set(o.personalStudentName);
  }

  /** The person picker: types a name, lists the students that match. */
  protected async searchPerson(text: string): Promise<void> {
    this.personalQuery.set(text);
    const mine = ++this.searched;
    const found = text.trim() ? await this.api.searchStudents(text) : [];
    if (mine === this.searched) this.personalFound.set(found);
  }

  protected personLabel(s: StudentOption): string {
    return s.className ? `${s.name} · ${s.className}` : s.name;
  }

  protected pickPerson(s: StudentOption | undefined): void {
    this.personal.set(s?.studentId ?? '');
    this.personalName.set(s?.name ?? '');
    this.personalQuery.set('');
    this.personalFound.set([]);
    this.status.set(null);
  }

  /**
   * Chooses `length` consecutive module windows of a day that contain the tapped window: it starts
   * there, or one earlier when the tapped one is the last of its run (UJ-14.S8). A fixed block is
   * never part of it; a day without such a pair takes no choice.
   */
  private place(weekday: number, tapped: number, length: 1 | 2): void {
    const module = (position: number) =>
      this.windows().some(
        (w) => w.weekday === weekday && w.position === position && w.kind === TimeWindowKind.TIME_WINDOW_KIND_MODULE,
      );
    const first = [tapped, tapped - 1].find(
      (start) => Array.from({ length }, (_, i) => start + i).every((p) => module(p) && p >= 1) && start <= tapped,
    );
    if (first === undefined) return;
    this.weekday.set(weekday);
    this.position.set(first);
    this.length.set(length);
    this.noFixedTime.set(false);
    this.changed();
  }

  /** A change of the form: the line under the actions and a held-back warning no longer apply. */
  protected changed(): void {
    this.status.set(null);
    this.unfit.set([]);
    this.busy.set([]);
    this.noLead.set(false);
    this.takenWarned.set([]);
    this.roomBusy.set([]);
    this.triedReason.set(false);
  }

  /** Another room: a held-back warning no longer applies (UJ-02.E7). */
  protected setRoom(id: string): void {
    this.roomId.set(id);
    this.changed();
  }

  protected pick(c: Cell): void {
    if (this.ownTime()) {
      this.weekday.set(c.weekday);
      this.changed();
    } else this.place(c.weekday, c.position, this.length());
  }

  /** *Zeitfenster* or *Eigene Zeit*: the form takes the other kind's fields. */
  protected setOwnTime(own: boolean): void {
    this.ownTime.set(own);
    if (own && this.weekday() < 1) this.weekday.set(1);
    this.changed();
  }

  protected setOwnWeekday(day: number): void {
    this.weekday.set(day);
    this.changed();
  }

  protected setLength(length: 1 | 2): void {
    if (this.hasSlot()) this.place(this.weekday(), this.position(), length);
    else this.length.set(length);
  }

  /** *Zeitraster*: another grid has other windows, so the chosen ones start over like after a change of day. */
  protected setGrid(id: string): void {
    this.gridPicked = true;
    this.useGrid(id);
    this.changed();
  }

  private useGrid(id: string): void {
    if (id === this.gridId()) return;
    this.gridId.set(id);
    this.typeId.set('');
    this.position.set(0);
    this.length.set(1);
  }

  protected setNoFixedTime(on: boolean): void {
    this.noFixedTime.set(on);
    this.changed();
  }

  private fields(): OfferingFields {
    const none = this.noFixedTime();
    const own = !none && this.ownTime();
    return {
      epochId: this.epochId(),
      kind: this.form(),
      gridId: this.manyGrids() ? this.gridId() : '',
      noFixedTime: none,
      weekday: none ? 0 : this.weekday(),
      firstWindow: none || own ? 0 : this.position(),
      lastWindow: none || own ? 0 : this.position() + this.length() - 1,
      ownStart: own ? this.ownStart() : '',
      ownEnd: own ? this.ownEnd() : '',
      roomId: this.roomId(),
      maxParticipants: this.max().trim() ? Number(this.max().trim()) : 0,
      minParticipants: this.min().trim() ? Number(this.min().trim()) : 0,
      // Without a maximum an unfinished choice is off with the field: the rule stays as it is.
      priority: complete(this.priority()) ? this.priority() : undefined,
      groupLabel: this.group().trim(),
      topic: this.topic().trim(),
      passPercent: this.pass().trim() ? Number(this.pass().trim()) : 0,
      workloadTenths: this.noHours() ? 0 : this.workload(),
      secondTeacherId: this.second(),
      personalForStudentId: this.personal(),
      // Only an Art that differs from the one taken over is saved.
      // Without the list of kinds nothing is known to be gone, so the Art the offering has stays.
      typeId: !this.typesLoaded() || this.typeOptions().some((t) => t.id === this.typeId()) ? this.typeId() : '',
    };
  }

  /** Another epoch for a draft: one of an ended epoch follows its module again, in the *Art*, the hours and the time it needs. */
  protected setEpoch(id: string): void {
    const o = this.offering();
    const kind = this.kind();
    if (o) this.typeId.set(movedArt(o, this.epochId(), id, this.typeId()));
    this.epochId.set(id);
    this.unfit.set([]);
    if (kind !== this.kind()) {
      this.workload.set(this.keepsPast() ? o!.workloadTenths : (this.module()?.workloadTenths ?? 0));
      if (this.needsTime()) this.noFixedTime.set(false);
    }
    this.status.set(null);
  }

  /** *Modulform*: the form of this offering; the module's own is no choice of its own. The hours, the time and the Arten follow it. */
  protected setForm(kind: ModuleKind): void {
    const module = this.module();
    this.form.set(kind === module?.kind ? ModuleKind.MODULE_KIND_UNSPECIFIED : kind);
    this.typeId.set('');
    this.proposePass();
    if (this.noHours()) this.workload.set(0);
    else if (this.workload() === 0) this.workload.set(module?.workloadTenths || WORKLOADS[0]!);
    if (this.needsTime()) this.noFixedTime.set(false);
    this.changed();
  }

  /** The one choice of a grid without an Art of the Modulform: its built-in label; the offering's own label while the kinds are unknown. */
  protected typeFallback(): string {
    return (!this.typesLoaded() && this.offering()?.typeLabel) || this.kindLabel();
  }

  /** The Modulform of the module, the template. */
  protected moduleForm(): string {
    return kindName(this.i18n, this.module()?.kind ?? ModuleKind.MODULE_KIND_GUIDED);
  }

  /** The built-in label of the offering's Modulform, for an Art without a label of its own. */
  protected kindLabel(): string {
    return kindName(this.i18n, this.kind() ?? ModuleKind.MODULE_KIND_GUIDED);
  }

  /** *Art*: the one taken over stands for no choice, so a later change of the module or the list reaches the offering. */
  protected setType(id: string): void {
    this.typeId.set(pickedArt(id, this.taken(), this.keepsPast()));
    this.changed();
  }

  /** The time and the teachers of the form, as the question before saving needs them; null without a fixed time. */
  private timeAsked(): GetOfferingTimeWarningsRequest | null {
    const f = this.fields();
    const first = this.chosen();
    const last = this.chosenLast() ?? first;
    const [startsAt, endsAt] = f.ownStart ? [f.ownStart, f.ownEnd] : [first?.startsAt, last?.endsAt];
    if (f.noFixedTime || !startsAt || !endsAt) return null;
    const lead = this.offering() ? this.handOver() : this.teacherId();
    return {
      offeringId: this.offering()?.id ?? '',
      epochId: f.epochId,
      weekday: f.weekday,
      startsAt,
      endsAt,
      gridId: f.gridId,
      roomId: f.roomId,
      teacherIds: [lead, f.secondTeacherId].filter((id) => id !== ''),
      keepsLead: lead === '',
    };
  }

  /** What the answer depends on, the same before and after the form is saved. */
  private timeKey(): string {
    const f = this.fields();
    const time = [f.weekday, f.firstWindow, f.lastWindow, f.ownStart, f.ownEnd];
    return JSON.stringify([f.epochId, time, f.gridId, f.roomId, f.secondTeacherId, this.teacherId(), this.handOver()]);
  }

  /**
   * Asks whether the time fits its teachers, once for each time and teachers: a saved offering whose time nobody touched asks nothing. What the release itself
   * names with a reason, another offering of the teacher (TEACHER_BUSY), is no second question, neither then nor for the draft while it stands on the page.
   */
  private async fits(then: 'save' | 'release'): Promise<boolean> {
    this.unfit.set([]);
    const request = this.timeAsked();
    if (!request || Object.keys(this.errors()).length > 0) return true;
    const key = this.timeKey();
    if (key === this.settled) return true;
    const found = await unfitTime(this.api, request, () => then === 'release' || this.busy().length > 0);
    // Another time chosen meanwhile is asked about itself.
    if (key !== this.timeKey()) return this.fits(then);
    if (found.length === 0) return true;
    this.asked = then;
    this.unfit.set(found);
    return false;
  }

  protected async saveAnyway(): Promise<void> {
    this.settled = this.timeKey();
    this.unfit.set([]);
    await (this.asked === 'release' ? this.release() : this.save());
  }

  /** Saves the form (creates the draft or changes the offering); false when it was not saved. */
  private async write(): Promise<Offering | null> {
    this.tried.set(true);
    this.status.set(null);
    this.failedSave.set(false);
    if (Object.keys(this.errors()).length > 0) return null;
    const current = this.offering();
    this.informed.set('');
    let saved: Offering | undefined;
    if (current) {
      const answer = await this.api.changeOffering(this.key, current.id, this.fields(), {
        message: this.released() ? this.message().trim() : '',
        overrideReason: this.needsReason() ? this.capacityReason().trim() : '',
        teacherId: this.handOver(),
      });
      this.key = crypto.randomUUID();
      if (answer.warnings.length > 0) {
        // Held back by the server: nothing was saved; the form asks for the reason.
        this.capacity.set(answer.warnings.includes('CAPACITY'));
        this.low.set(answer.warnings.includes('WORKLOAD_LOW'));
        this.effect.set(answer.effect);
        this.triedCapacity.set(true);
        return null;
      }
      saved = answer.offering;
      const told = answer.effect;
      if (told?.notifies)
        this.informed.set(
          told.enrolments > 0
            ? this.i18n.t('modules.offer.informed', { n: told.enrolments })
            : this.i18n.t('modules.offer.informed.teachers'),
        );
      this.message.set('');
      this.capacityReason.set('');
      this.triedCapacity.set(false);
      this.handOver.set('');
    } else {
      saved = await this.api.createOffering(this.key, this.module()?.id ?? '', this.fields(), this.teacherId());
      this.key = crypto.randomUUID();
    }
    if (!saved) return null;
    // The first group of a module that gets a second one is G1 from now on (UJ-14.S11).
    for (const first of this.relabel) {
      if (first.fields)
        await this.api.updateOffering(crypto.randomUUID(), first.id, { ...first.fields, groupLabel: 'G1' });
    }
    this.relabel = [];
    this.take(saved);
    // What was just saved was asked about, also with the new lead teacher.
    this.settled = this.timeKey();
    if (!current) {
      await this.loadWeeks(saved.id);
      const queryParams = { offering: saved.id };
      await this.go(() => ({ commands: [], extras: { queryParams, replaceUrl: true, relativeTo: this.activated } }));
    }
    return saved;
  }

  protected async save(): Promise<void> {
    // A maximum below the confirmed students saves only with a reason (CAPACITY, UJ-14.E13).
    if (this.released() && this.capacity() && !this.capacityReason().trim()) {
      this.triedCapacity.set(true);
      return;
    }
    await this.run(async () => {
      if (!(await this.fits('save'))) return;
      const saved = await this.write();
      if (saved)
        this.status.set(
          saved.status === OfferingStatus.OFFERING_STATUS_DRAFT
            ? 'modules.offer.savedDraft'
            : 'modules.offer.savedChange',
        );
    });
  }

  /**
   * Saves and releases. A warning (TEACHER_BUSY, ROOM_BUSY) holds the release back and names the
   * offerings; the next click needs a reason and releases with it (UJ-14.E2, UJ-02.E7).
   */
  protected async release(): Promise<void> {
    const warned = this.busyTexts().length > 0;
    if (warned && !this.reason().trim()) {
      this.triedReason.set(true);
      return;
    }
    await this.run(async () => {
      if (!(await this.fits('release'))) return;
      const saved = await this.write();
      if (!saved) return;
      const answer = await this.api.releaseOffering(this.key, saved.id, warned ? this.reason().trim() : '');
      this.key = crypto.randomUUID();
      if (answer.warnings.length > 0) {
        this.busy.set(answer.busy);
        this.roomBusy.set(answer.roomBusy);
        this.noLead.set(answer.warnings.includes('NO_LEAD'));
        this.busyRoom.set(answer.offering?.roomName ?? '');
        this.takenWarned.set(answer.takenAlong);
        return;
      }
      if (answer.offering) {
        this.take(answer.offering);
        this.takenWarned.set([]);
        this.enrolledLine.set(
          answer.enrolled + answer.notTaken > 0
            ? this.i18n.t('modules.offer.taken.enrolled', { n: answer.enrolled, out: answer.notTaken })
            : '',
        );
        this.busy.set([]);
        this.roomBusy.set([]);
        this.noLead.set(false);
        this.reason.set('');
        this.showReleased.set(true);
      }
    });
  }

  private async loadWeeks(offeringId: string): Promise<void> {
    this.setWeeks(await this.api.weekProgramme(offeringId));
  }

  private setWeeks(weeks: readonly ProgrammeWeek[]): void {
    this.weeks.set(
      weeks.map((week) => {
        const t = week.texts;
        return {
          week,
          values: {
            topic: t?.topic ?? '',
            input: t?.input ?? '',
            tasks: t?.tasks ?? '',
            handIn: t?.handIn ?? '',
            timeNeeded: t?.timeNeeded ?? '',
          },
          tooLong: {},
        };
      }),
    );
  }

  /** The cell's text as typed: the limit is shown only after a save was tried. */
  protected typeWeek(index: number, field: WeekField, text: string): void {
    this.weekStatus.set(null);
    this.weeks.update((rows) =>
      rows.map((r, i) =>
        i === index ? { ...r, values: { ...r.values, [field]: text }, tooLong: { ...r.tooLong, [field]: false } } : r,
      ),
    );
  }

  /**
   * *Wochenprogramm speichern*: a text over 200 characters is marked in its cell and nothing is saved
   * (UJ-14.E19); otherwise the whole programme is saved, in every state of the offering.
   */
  protected async saveWeeks(): Promise<void> {
    const current = this.offering();
    if (!current || this.saving()) return;
    this.weekStatus.set(null);
    this.weekFailed.set(false);
    const rows = this.weeks().map((r) => ({
      ...r,
      tooLong: Object.fromEntries(WEEK_FIELDS.map((f) => [f, [...r.values[f].trim()].length > WEEK_MAX])),
    }));
    this.weeks.set(rows);
    if (rows.some((r) => Object.values(r.tooLong).some(Boolean))) return;
    this.saving.set(true);
    try {
      const saved = await this.api.saveWeekProgramme(
        this.weekKey,
        current.id,
        rows.map((r) => ({ weekStart: r.week.weekStart, texts: { ...r.values } })),
      );
      this.weekKey = crypto.randomUUID();
      this.setWeeks(saved);
      this.weekStatus.set('modules.weeks.saved');
    } catch (error) {
      console.warn('saving the week programme failed', error);
      this.weekFailed.set(true);
    } finally {
      this.saving.set(false);
    }
  }

  /**
   * *Angebot absagen* of an offering nobody holds, confirmed: it is cancelled and the page goes back to the modules.
   * The server holds the cancel back when enrolments came in since the page opened (`onlyIfEmpty`): nothing is
   * written, and the page shows what a cancel with enrolments needs.
   */
  protected async cancelOffering(): Promise<void> {
    const current = this.offering();
    if (!current) return;
    await this.run(async () => {
      const answer = await this.api.cancelWith(this.key, current.id, { onlyIfEmpty: true });
      this.key = crypto.randomUUID();
      if (answer.warnings.length === 0 && answer.offering?.status === OfferingStatus.OFFERING_STATUS_CANCELLED) {
        await this.goBack();
        return;
      }
      this.confirmCancel.set(false);
      this.cancelHeld.set(answer.held);
    });
  }

  /** The school admin cancelled the offering with enrolments in the panel: back to where the page came from. */
  protected readonly cancelledWithEnrolments = (): Promise<void> => this.goBack();

  private goBack(): Promise<void> {
    return this.go(() => ({
      commands: [this.backLink().path],
      extras: { queryParams: this.backLink().query, replaceUrl: true },
    }));
  }

  private async run(action: () => Promise<void>): Promise<void> {
    if (this.saving()) return;
    this.saving.set(true);
    try {
      await action();
    } catch (error) {
      console.warn('saving the offering failed', error);
      this.failedText.set(
        error instanceof GrpcError &&
          error.code === GrpcStatus.FAILED_PRECONDITION &&
          error.message === 'teacher_locked'
          ? 'modules.offer.handOver.locked'
          : 'modules.form.saveFailed',
      );
      this.failedSave.set(true);
    } finally {
      this.saving.set(false);
    }
  }
}
