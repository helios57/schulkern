import { WhoEnrols } from './who-enrols';
import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  afterNextRender,
  computed,
  effect,
  inject,
  Injector,
  linkedSignal,
  signal,
  viewChild,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { OfferingStatus } from '../../../../gen/schulkern/epochs/v1/offerings';
import { EnrolmentStatus, SearchHit, SearchOfferingsResponse } from '../../../../gen/schulkern/epochs/v1/plans';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { WayBack } from '../../../core/way-back';
import { SessionStore } from '../../../core/rpc/session.store';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { kindName } from '../teacher/labels';
import { DAYS, artLabel, colourOf, date, epochLabel, slotText, windowText } from '../teacher/offering-labels';
import { TimetableApi } from '../timetable/timetable.api';
import { TimetableView } from '../timetable/timetable-view';
import { offeringPriority } from '../priority';
import { PlanApi } from './plan.api';
import {
  DAY_VALUES,
  DEFAULT_FILTERS,
  Day,
  Filters,
  KINDS_FILTER,
  artMatches,
  enrolmentOf,
  filterParams,
  isFiltered,
  parseFilters,
  setParams,
  toRequest,
} from './search';
import { EnrolSheet } from './enrol-sheet';
import { RequestSheet } from './request-sheet';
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
  waitsToOpen,
} from './plan';
import { PrintButton } from '../exports/print-button';
import { EpochChoice } from './epoch-choice';
import { goesLine, warningLines } from './warnings';
import { ruleText } from '../teacher/rules';
import { UndoToast } from './undo-toast';

type Drop = 'subject' | 'day' | 'kind';

/** One option of an opened filter. */
interface Pick {
  label: string;
  on: boolean;
  value: string;
}

/** A card of the list as the screen shows it. */
interface Card {
  hit: SearchHit;
  title: string;
  topic: string;
  kind: string;
  ws: string;
  ownTime: boolean;
  when: string;
  teacher: string;
  places: string;
  /** "Vortritt: 11H", or nothing. */
  priority: string;
  clash: string;
  /** The rules of the module with whether the student meets each. */
  rules: { met: boolean; text: string }[];
  /** What a pick would be saved with, before the tap. */
  warns: string[];
  /** All warnings, as the sheet lists them. */
  sheetLines: string[];
  /** The choices the pick takes out of the plan; "" for none. */
  sheetGoes: string;
  /** *Einschreibung ab 30.11.2026*: the window has not opened yet. */
  opensOn: string;
  /** The action's label, empty when the card has none (enrolled, or choosing is closed). */
  act: string;
  enrolled: { key: I18nKey; tone: 'ok' | 'accent' | 'warn' } | undefined;
  enrolmentId: string;
  /** A request to remove the enrolment after the window is open (slice 2D.4; UJ-15.E2). */
  removalRequested: boolean;
  /** The offering is full: the coach cannot enrol over the maximum herself, she sends a request (slice 2D.4; UJ-16.S24). */
  full: boolean;
  /** The coach's request for a place over the maximum was sent. */
  asked: boolean;
  /** The enrolment was rejected (slice 2C.2): who decided and the comment, "Lukas Meier: «nächstes Jahr»". */
  rejected: string | undefined;
}

/**
 * The search list (board Browse, slice 2B.2; UJ-15.S5, S6, S7, S8, E8, UJ-14.S7, E23): every released
 * offering of the epoch that matches the text and the filters, on one page without paging, each with
 * exactly one action: *Einschreiben* or *Platz anfragen* (the choice of its window is replaced), or the
 * state with *Entfernen*. The text and the filters live in the address, so a reload and the way back
 * from the planner (which keeps them in PlanApi) show the same list. The list loads again with every
 * live change of the offerings. *Nach Zeitfenstern* (?view=timetable; wish 356, UJ-15.S58) shows every offering of a time grid the
 * student sees by weekday and window, without participants, while the school shows it to families (UJ-17.S98).
 */
@Component({
  selector: 'sk-browse-page',
  imports: [
    EpochChoice,
    Chip,
    EnrolSheet,
    Icon,
    PrintButton,
    RequestSheet,
    RouterLink,
    TimetableView,
    UndoToast,
    WhoEnrols,
  ],
  providers: [TimetableApi],
  templateUrl: './browse.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BrowsePage {
  protected readonly i18n = inject(I18n);
  protected readonly api = inject(PlanApi);
  private readonly host = inject(ElementRef<HTMLElement>);
  private readonly injector = inject(Injector);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly params = toSignal(this.route.queryParamMap, { requireSync: true });

  /** The colour a card carries: its Art's, else its subject's (slice 2D.11). */
  protected readonly colourOf = colourOf;
  protected readonly filters = computed<Filters>(() => parseFilters((k) => this.params().get(k)));
  protected readonly answer = signal<SearchOfferingsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly notStudent = signal(false);
  protected readonly error = signal(false);
  protected readonly busy = signal(false);
  /** The card whose *Trotzdem einschreiben* sheet is open. */
  protected readonly sheet = signal<Card | undefined>(undefined);
  /** The choice just removed, which the toast offers to bring back (UJ-15.S25). */
  protected readonly removed = signal<Undo | undefined>(undefined);
  /** The filter whose options are open. */
  protected readonly open = signal<Drop | ''>('');
  /** The text as typed; the address follows with every keystroke. */
  protected readonly text = signal(parseFilters((k) => this.params().get(k)).q);
  private asked = 0;

  protected readonly epoch = computed(() => this.answer()?.epoch);
  private readonly timetables = inject(TimetableApi);
  /** The school shows the timetable to families; without it there is only the list. */
  protected readonly families = signal(false);
  protected readonly timetable = computed(() => this.families() && this.params().get('view') === 'timetable');
  /** The timetable while it is on the screen: its PDF button stands in the head, where the one of the list does. */
  protected readonly table = viewChild(TimetableView);
  /** The time grid picked in the timetable; it starts over with another child. */
  protected readonly gridId = linkedSignal({ source: this.api.child, computation: () => '' });
  /** *Katalog als PDF* of the epoch on the screen (slice 2E.5; UJ-15.S34, E23). */
  protected readonly makeCatalogue = () => this.api.cataloguePdf(this.epoch()?.id ?? '');
  /** The coach confirmed the plan: the student and her guardians only read the list (slice 2D.6; UJ-15.S37). */
  protected readonly binding = computed(() => bound(this.answer()?.plan, this.api.behalf()));
  /** The hint shows only to someone who could otherwise change the plan (as on the planner). */
  protected readonly boundHint = computed(() => {
    return this.binding() && this.canAct() && !epochOver(this.epoch()) ? confirmedHint(this.i18n, this.child()) : '';
  });
  /** The child a guardian looks at. */
  protected readonly child = computed(() => this.api.children().find((c) => c.studentId === this.api.child()));
  /** The caller may change the plan (the rule of the student's level, issue 423); until the answer is there nothing says otherwise. */
  protected readonly canAct = computed(() => this.answer()?.canAct ?? true);
  protected readonly canPick = computed(() => this.canAct() && takesEnrolments(this.epoch()) && !this.binding());
  /** The epochs of the school year for the epoch choice (slice 2D.21). */
  protected readonly epochs = computed(() => this.answer()?.epochs ?? []);
  /**
   * The window is closed and the coach has not confirmed the plan: *Entfernen* shows the warning, and the removal is a
   * request to the coach (slice 2D.4; UJ-15.E2). A confirmed plan stays as it is (UJ-15.E27).
   */
  protected readonly afterWindow = computed(() => {
    const e = this.epoch();
    return (
      !!e &&
      this.canAct() &&
      !this.binding() &&
      (e.state === EpochState.EPOCH_STATE_RUNNING || (e.state === EpochState.EPOCH_STATE_PLANNED && e.enrolmentClosed))
    );
  });
  protected readonly canRemove = computed(() => this.canPick() || this.afterWindow());
  /** The card whose removal after the window waits for the request, and the coach's request for a full offering. */
  protected readonly closing = signal<Card | undefined>(undefined);
  protected readonly overFull = signal<Card | undefined>(undefined);
  protected readonly sheetError = signal(false);
  /** The offerings the coach sent a request for a place over the maximum for, in this visit. */
  protected readonly sentOver = signal<ReadonlySet<string>>(new Set());
  /** The school admin owns the rule of a place over the maximum herself: the sheet enrols at once. */
  private readonly session = inject(SessionStore);
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  /** Staff who own the rule of a removal after the window (the coach, the school admin) remove it with a reason; the secretary asks. */
  protected readonly staffOwns = computed(
    () => this.api.behalf() !== '' && this.session.view() !== Role.ROLE_SECRETARY,
  );
  private readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));
  protected readonly over = computed(() => {
    const e = this.epoch();
    return e ? `${epochLabel(this.i18n, e)} · ${windowText(this.i18n, e)}` : '';
  });

  protected readonly ws = computed(() => tenths(this.answer()?.plan?.totalTenths ?? 0, this.decimal()));
  protected readonly percent = computed(() => {
    const p = this.answer()?.plan;
    return p && p.targetMaxTenths > 0 ? Math.min(100, Math.round((100 * p.totalTenths) / p.targetMaxTenths)) : 0;
  });
  protected readonly target = computed(() => {
    const p = this.answer()?.plan;
    return p
      ? this.i18n.t('plan.target', {
          min: tenths(p.targetMinTenths, this.decimal()),
          max: tenths(p.targetMaxTenths, this.decimal()),
          n: p.moduleCount,
        })
      : '';
  });
  /** *+ 1 WS Schnuppern* next to the total, as in the planner (REQ-CUST-ACAD-021); empty without a trial. */
  protected readonly trialWs = computed(() => {
    const n = this.answer()?.plan?.trialTenths ?? 0;
    return n > 0 ? this.i18n.t('plan.trialWs', { n: tenths(n, this.decimal()) }) : '';
  });
  protected readonly hint = computed(() => {
    const p = this.answer()?.plan;
    if (!p) return '';
    const missing = Math.max(0, p.targetMinTenths - p.totalTenths);
    return missing > 0
      ? this.i18n.t('plan.hint.missing', { n: tenths(missing, this.decimal()) })
      : this.i18n.t('plan.hint.reached');
  });

  protected readonly count = computed(() => {
    const a = this.answer();
    if (!a) return '';
    const f = this.filters();
    if (!isFiltered(f)) return this.i18n.t('plan.search.count.all', { n: a.total });
    return (
      this.i18n.t('plan.search.count.some', { n: this.hits().length, total: a.total }) +
      (f.free ? this.i18n.t('plan.search.count.fit') : '')
    );
  });
  protected readonly canShowAll = computed(() => isFiltered(this.filters()));
  /** The hits that meet the filter *Art* of the student's grid (the server filters the text, the day and the kind). */
  private readonly hits = computed(() => {
    const a = this.answer();
    const art = a?.types.find((t) => t.id === this.filters().type);
    return !a ? [] : art ? a.hits.filter((h) => artMatches(h.offering!, art, a.types)) : a.hits;
  });
  protected readonly cards = computed(() => this.hits().map((h) => this.card(h)));

  /** The filters that open a list of options, with the label each chip shows. */
  protected readonly drops = computed(() => {
    const f = this.filters();
    return [
      { drop: 'subject' as const, name: this.i18n.t('plan.search.f.subject'), value: f.subject },
      { drop: 'day' as const, name: this.i18n.t('plan.search.f.day'), value: this.dayName(f.day) },
      {
        drop: 'kind' as const,
        name: this.i18n.t('plan.search.f.kind'),
        value: this.typeName(f.type) ?? (f.kind ? kindName(this.i18n, f.kind) : ''),
      },
    ];
  });

  /** The options of the opened filter, "Alle" first. */
  protected readonly picks = computed<Pick[]>(() => {
    const f = this.filters();
    const all: Pick = { label: this.i18n.t('plan.search.f.all'), on: false, value: '' };
    switch (this.open()) {
      case 'subject':
        return [
          { ...all, on: !f.subject },
          ...(this.answer()?.subjects ?? []).map((s) => ({ label: s, on: f.subject === s, value: s })),
        ];
      case 'day':
        return [
          { ...all, on: !f.day },
          ...DAY_VALUES.map((d) => ({ label: this.dayName(d), on: f.day === d, value: d })),
        ];
      case 'kind': {
        // The Arten of her grid (slice 2D.11), then the built-in label of each kind that has none there.
        const types = this.answer()?.types ?? [];
        const stored = new Set(types.map((t) => t.kind));
        return [
          { ...all, on: !f.kind && !f.type },
          ...types.map((t) => ({
            label: t.label || kindName(this.i18n, t.kind),
            on: f.type === t.id,
            value: `t:${t.id}`,
          })),
          ...KINDS_FILTER.filter((k) => !stored.has(k)).map((k) => ({
            label: kindName(this.i18n, k),
            on: f.kind === k,
            value: String(k),
          })),
        ];
      }
      default:
        return [];
    }
  });
  protected readonly panelLabel = computed(() => {
    const d = this.drops().find((x) => x.drop === this.open());
    return d ? this.i18n.t('plan.search.f.pick', { name: d.name }) : '';
  });

  constructor() {
    inject(WayBack).call(() => (this.timetable() ? this.i18n.t('plan.timetable.view.timetable') : ''));
    effect(() => {
      this.timetables.changes();
      void this.timetables.families().then(
        (on) => this.families.set(on),
        (error: unknown) => console.warn('the timetable setting did not load', error),
      );
    });
    // The toast of a removal goes for good once the plan is bound or the window closed: a plan sent back or a
    // window opened again later shows no old *Rückgängig* (slice 2D.8).
    effect(() => {
      if (!this.canPick()) untracked(() => this.removed.set(undefined));
    });
    effect(() => {
      const request = toRequest(this.filters());
      this.api.changes();
      untracked(() => void this.load(request));
    });
    effect(() => {
      const f = this.filters();
      untracked(() => (this.api.lastSearch = setParams(f)));
    });
  }

  /** Another child of the family: her own offerings and plan, and nothing that was open for the one before. */
  protected selectChild(studentId: string): void {
    if (studentId === this.api.child()) return;
    this.api.child.set(studentId);
    this.answer.set(undefined);
    this.notStudent.set(false);
    this.sheet.set(undefined);
    this.closing.set(undefined);
    this.overFull.set(undefined);
    this.removed.set(undefined);
    void this.load(toRequest(this.filters()));
  }

  /** The label of an Art of her grid; an Art without one shows the built-in label of its kind. */
  private typeName(id: string): string | undefined {
    const t = this.answer()?.types.find((x) => x.id === id);
    return t ? t.label || kindName(this.i18n, t.kind) : undefined;
  }

  private dayName(day: Day): string {
    if (!day) return '';
    return day === 'none' ? this.i18n.t('modules.offer.noFixedTime') : this.i18n.t(DAYS[Number(day) - 1]);
  }

  private async load(request: ReturnType<typeof toRequest>): Promise<void> {
    const mine = ++this.asked;
    try {
      const answer = await this.api.search(request);
      if (mine !== this.asked) return;
      this.answer.set(answer);
      this.failed.set(false);
      this.scrollBack();
    } catch (e) {
      if (mine !== this.asked) return;
      if (e instanceof GrpcError && e.code === GrpcStatus.PERMISSION_DENIED) this.notStudent.set(true);
      else this.failed.set(true);
    }
  }

  /** The way back from an offering page: the card she opened is in view again (UJ-15.S26). */
  private scrollBack(): void {
    const id = this.api.lastCard;
    if (!id) return;
    this.api.lastCard = '';
    afterNextRender(
      () => {
        const el = (this.host.nativeElement as HTMLElement).querySelector(`[data-offering="${id}"]`);
        el?.scrollIntoView({ block: 'center' });
      },
      { injector: this.injector },
    );
  }

  /** The card's link opens the offering page: the list remembers the card for the way back. */
  protected opened(c: Card): void {
    this.api.lastCard = c.hit.offering!.id;
  }

  private card(hit: SearchHit): Card {
    const o = hit.offering!;
    const f = o.fields;
    const max = f?.maxParticipants ?? 0;
    const n = o.enrolled + o.requested;
    const en = enrolmentOf(this.answer()?.plan, o.id);
    const no = this.answer()?.plan?.rejected.find((r) => r.offeringId === o.id);
    const study = o.moduleKind === ModuleKind.MODULE_KIND_STUDY_TIME;
    const ask = max > 0;
    const warned = hit.warnings.length > 0;
    let act = '';
    const full = max > 0 && o.enrolled >= max;
    if (!en && !no && this.canPick() && o.status === OfferingStatus.OFFERING_STATUS_RELEASED) {
      act = this.i18n.t(warned ? 'plan.search.act.warn' : ask ? 'plan.search.act.ask' : 'plan.search.act.enrol');
    } else if (
      !en &&
      !no &&
      full &&
      this.api.behalf() &&
      !this.binding() &&
      o.status === OfferingStatus.OFFERING_STATUS_RELEASED
    ) {
      // Staff who act for a student can ask for a place in a full offering, also after the draw (slice 2D.4; UJ-16.S24).
      act = this.i18n.t('plan.search.act.over');
    }
    const e = this.epoch();
    const opens = waitsToOpen(e) ? (e?.enrolmentFrom ?? e?.dates?.enrolmentFirstDay) : undefined;
    return {
      hit,
      title: f?.groupLabel ? `${o.moduleTitle} · ${f.groupLabel}` : o.moduleTitle,
      topic: f?.topic ?? '',
      kind: artLabel(o, kindName(this.i18n, o.moduleKind)),
      ws:
        study || o.workloadTenths === 0
          ? this.i18n.t('plan.search.noWs')
          : this.i18n.t('plan.ws', { n: tenths(o.workloadTenths, this.decimal()) }),
      ownTime: !!f?.ownStart,
      when: slotText(this.i18n, o),
      teacher: o.teacherNames.join(', '),
      places:
        max === 0
          ? this.i18n.t('plan.search.places.none', { n: o.enrolled })
          : n > max
            ? this.i18n.t('plan.search.places.over', { n, max })
            : this.i18n.t('plan.search.places.some', { n, max }),
      priority: offeringPriority(this.i18n, o),
      clash: hit.clashWith.map((c) => c.title).join(', '),
      rules: hit.rules.map((r) => ({ met: r.met, text: ruleText(this.i18n, r.rule!) })),
      warns: warningLines(
        this.i18n,
        hit.warnings.filter((w) => w === 'RULE_AGREEMENT' || w === 'WINDOW_CLOSED'),
        [],
        [],
      ),
      sheetLines: warningLines(this.i18n, hit.warnings, hit.rules, hit.clashWith),
      sheetGoes: goesLine(
        this.i18n,
        hit.clashWith.filter((w) => w.goes).map((w) => w.title),
      ),
      opensOn: opens ? this.i18n.t('plan.search.opensOn', { date: date(opens, true) }) : '',
      act,
      enrolled: en
        ? (trialChip(en) ??
          (en.status === EnrolmentStatus.ENROLMENT_STATUS_REQUESTED
            ? { key: 'plan.asked', tone: 'accent' }
            : en.status === EnrolmentStatus.ENROLMENT_STATUS_PENDING
              ? { key: 'plan.waiting', tone: 'warn' }
              : en.status === EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED
                ? { key: 'plan.waitlisted', tone: 'warn' }
                : { key: 'plan.search.state.in', tone: 'ok' }))
        : undefined,
      enrolmentId: en?.id ?? '',
      removalRequested: en?.removalRequested ?? false,
      full,
      asked: this.sentOver().has(o.id),
      rejected: no ? rejectedBy(this.i18n, no) : undefined,
    };
  }

  /** The epoch choice (slice 2D.21): the list of another epoch of the school year. */
  protected chooseEpoch(id: string): void {
    if (id === this.epoch()?.id) return;
    this.show({ epoch: id });
  }

  /** Shows the filters as the address says, with the changes: a new address, no new history entry. */
  private show(change: Partial<Filters>): void {
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams: filterParams({ ...this.filters(), ...change }),
      replaceUrl: true,
    });
  }

  protected typed(event: Event): void {
    const value = (event.target as HTMLInputElement).value;
    this.text.set(value);
    this.show({ q: value });
  }

  /** *Liste* or *Nach Zeitfenstern*; the address keeps it. */
  protected async view(timetable: boolean): Promise<void> {
    await this.router.navigate([], {
      queryParams: { view: timetable ? 'timetable' : null },
      queryParamsHandling: 'merge',
      replaceUrl: true,
      relativeTo: this.route,
    });
  }

  protected toggleDrop(drop: Drop): void {
    this.open.set(this.open() === drop ? '' : drop);
  }

  protected pick(value: string): void {
    const drop = this.open();
    if (!drop) return;
    this.open.set('');
    if (drop === 'subject') this.show({ subject: value });
    else if (drop === 'day') this.show({ day: value as Day });
    else if (value.startsWith('t:')) this.show({ kind: ModuleKind.MODULE_KIND_UNSPECIFIED, type: value.slice(2) });
    else this.show({ kind: Number(value) as ModuleKind, type: '' });
  }

  protected toggle(key: 'free' | 'places'): void {
    this.open.set('');
    this.show({ [key]: !this.filters()[key] });
  }

  /** *Filter zurücksetzen*: the default (free time windows on, nothing else). */
  protected reset(): void {
    this.open.set('');
    this.text.set('');
    this.show({ ...DEFAULT_FILTERS, epoch: this.filters().epoch });
  }

  /** *Alle zeigen*: no filter at all, also not the free time windows. */
  protected showAll(): void {
    this.open.set('');
    this.text.set('');
    this.show({ ...DEFAULT_FILTERS, free: false, epoch: this.filters().epoch });
  }

  /** The action of a card: a pick without a warning is saved; one with a warning opens the sheet. */
  protected async act(c: Card): Promise<void> {
    if (this.busy()) return;
    // Staff who act for a student cannot override a full offering: they ask its teachers (slice 2D.4; UJ-16.S24).
    if (this.api.behalf() && c.full) {
      this.sheetError.set(false);
      this.overFull.set(c);
      return;
    }
    if (c.hit.warnings.length > 0 || c.sheetGoes) {
      this.sheet.set(c);
      return;
    }
    await this.enrol(c, '');
  }

  /** *Trotzdem einschreiben* in the sheet: saved as waiting, with the note. */
  protected async confirm(note: string): Promise<void> {
    const c = this.sheet();
    if (!c || this.busy()) return;
    await this.enrol(c, note);
    this.sheet.set(undefined);
  }

  private async enrol(c: Card, note: string): Promise<void> {
    await this.change(async () => {
      const student = this.api.child();
      const got = await this.api.enrol(crypto.randomUUID(), c.hit.offering!.id, '', note);
      const went = c.hit.clashWith.filter((w) => got.removedEnrolmentIds.includes(w.enrolmentId)).map((w) => w.title);
      this.removed.set(undoOf(student, got.removalId, went));
    });
  }

  protected async remove(c: Card): Promise<void> {
    if (this.busy() || !this.canRemove()) return;
    const student = this.api.child();
    await this.change(async () => {
      const got = await this.api.withdraw(crypto.randomUUID(), c.enrolmentId);
      // After the window nothing is removed: the warning and the way to the owner of the rule (slice 2D.4).
      if (got.warnings.length > 0) {
        this.sheetError.set(false);
        this.closing.set(c);
        return;
      }
      this.removed.set(undoOf(student, got.removalId, [c.title]));
    });
  }

  /** *Anfrage senden* after the window: the student's removal goes to the coach; the coach removes it with her reason. */
  protected async sendRemoval(reason: string): Promise<void> {
    const c = this.closing();
    if (!c || this.busy()) return;
    await this.ask(async () => {
      await this.api.withdraw(
        crypto.randomUUID(),
        c.enrolmentId,
        this.staffOwns() ? { overrideReason: reason } : { sendRequest: true, requestReason: reason },
      );
      this.closing.set(undefined);
    });
  }

  /** *An die Lehrperson senden*: the coach's request for a place in a full offering. */
  protected async sendOver(reason: string): Promise<void> {
    const c = this.overFull();
    if (!c || this.busy()) return;
    await this.ask(async () => {
      await this.api.enrolOverMaximum(crypto.randomUUID(), c.hit.offering!.id, reason);
      this.sentOver.update((set) => new Set(set).add(c.hit.offering!.id));
      this.overFull.set(undefined);
    });
  }

  private async ask(call: () => Promise<void>): Promise<void> {
    this.busy.set(true);
    try {
      await call();
      this.sheetError.set(false);
    } catch {
      this.sheetError.set(true);
    } finally {
      this.busy.set(false);
    }
    await this.load(toRequest(this.filters()));
  }

  /** The lines of the sheet of a removal after the window and the words of what it does. */
  protected closedLines(): string[] {
    return [this.i18n.t('plan.request.line.window')];
  }

  protected closedIntro(c: Card): string {
    return this.i18n.t(this.staffOwns() ? 'plan.request.intro.override' : 'plan.request.intro.window', {
      title: c.title,
    });
  }

  /** The school admin and a teacher of the offering own the rule of the maximum: the server enrols at once (UJ-17.S45). */
  protected ownsOver(c: Card): boolean {
    return this.admin() || c.hit.offering?.editable === true;
  }

  protected overLines(c: Card): string[] {
    const o = c.hit.offering!;
    return [this.i18n.t('plan.request.line.over', { n: o.enrolled, max: o.fields?.maxParticipants ?? 0 })];
  }

  /** *Rückgängig*: the server brings back what went, as it was. */
  protected async undo(): Promise<void> {
    const gone = this.removed();
    if (!gone || this.busy() || !this.canPick()) return;
    await this.change(async () => {
      this.removed.set((await this.api.undo(gone)).left);
    });
  }

  private async change(call: () => Promise<unknown>): Promise<void> {
    this.busy.set(true);
    try {
      await call();
      this.error.set(false);
    } catch (e) {
      // The coach confirmed the plan meanwhile: the reload shows the hint, which is the answer.
      this.error.set(!planConfirmed(e));
    } finally {
      this.busy.set(false);
    }
    await this.load(toRequest(this.filters()));
  }
}
