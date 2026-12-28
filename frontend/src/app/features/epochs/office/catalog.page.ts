import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { TimeGrid } from '../../../../gen/schulkern/core/v1/settings';
import { Epoch } from '../../../../gen/schulkern/epochs/v1/catalog';
import { CatalogScope } from '../../../../gen/schulkern/epochs/v1/modules';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { I18n } from '../../../core/i18n/i18n';
import { WayBack } from '../../../core/way-back';
import { numericDate, value } from '../../../core/people/labels';
import { SessionStore } from '../../../core/rpc/session.store';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { EpochsApi } from '../epochs.api';
import { PrintButton } from '../exports/print-button';
import { KINDS } from '../teacher/labels';
import { ModulesApi } from '../teacher/modules.api';
import { CatalogScopeBar } from '../teacher/scope';
import { DAYS, slotText } from '../teacher/offering-labels';
import { TimetableView } from '../timetable/timetable-view';
import {
  CatalogFilter,
  DayFilter,
  NO_FILTER,
  PAGE,
  canEdit,
  enrolledText,
  dayOf,
  filterOfferings,
  filtered,
  hintLook,
  inGrid,
  openingGrid,
  placesText,
  stateLook,
  subjectsOf,
  workloadText,
} from './catalog';
import { rulesText as rulesOf } from './enrolments';
import { STATE_LOOK, rangeText } from './epochs';

/**
 * The offerings of an epoch for the office (board Catalog; slice 2A.7, UJ-17.S31, S28, UJ-14.S6,
 * S17): the epochs of the year to pick from, the chosen epoch's card with its state and key dates, and
 * every offering of it by weekday and time window with subject, kind, weekly hours, teachers, places,
 * enrolments, state and hints. *Suchen* (module, topic, teacher) and the filters (weekday or *Ohne feste
 * Zeit*, subject, *Modulform*) set the count; every offering the person may change has *Bearbeiten*, which opens
 * its form (wish 354, UJ-14.S35); *Weitere … laden* pages the list. The school admin creates offerings for teachers and manages
 * the epochs; the secretary only reads. *Nach Zeitfenstern* (?view=timetable; wish 356, UJ-16.S67) is the second view: the released
 * offerings of the epoch on one time grid by weekday and window; the search, the filters and *Stufe und Standort* belong to the list. An epoch without offerings offers the copy and the form.
 */
@Component({
  selector: 'sk-catalog-page',
  imports: [RouterLink, Button, Chip, Icon, CatalogScopeBar, PrintButton, TimetableView],
  templateUrl: './catalog.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CatalogPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EpochsApi);
  private readonly modules = inject(ModulesApi);
  private readonly session = inject(SessionStore);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);

  protected readonly value = value;
  protected readonly rangeText = rangeText;
  protected readonly look = STATE_LOOK;
  protected readonly days = DAYS;
  protected readonly kinds = KINDS;
  protected readonly slotText = (o: Offering) => slotText(this.i18n, o);
  protected readonly placesText = (o: Offering) => placesText(this.i18n, o);
  protected readonly enrolledText = (o: Offering) => enrolledText(this.i18n, o);
  protected readonly workloadText = (o: Offering) => workloadText(this.i18n, o);
  protected readonly stateLook = stateLook;
  protected readonly rulesText = (o: Offering) => rulesOf(this.i18n, o.ruleCount);
  protected readonly hintLook = hintLook;
  protected readonly canEdit = canEdit;

  /** The school admin authors; the secretary reads (PROFILES §3). */
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);

  /** A teacher reads the catalog and opens an offering on the teacher's page (slice 2E.8). */
  protected readonly teacher = computed(() => this.session.view() === Role.ROLE_TEACHER);
  /** The level and site the offerings are narrowed to; unset for the secretary. */
  protected readonly scope = signal<CatalogScope | undefined>(undefined);

  protected readonly narrowed = computed(
    () => !!this.scope() && (this.scope()!.levelId !== '' || this.scope()!.siteId !== ''),
  );
  protected readonly epochs = signal<readonly Epoch[]>([]);
  protected readonly epochId = signal('');
  protected readonly offerings = signal<readonly Offering[]>([]);
  protected readonly loaded = signal(false);
  /** One of the persons who prepare epochs beside the school admin (issue 559). */
  protected readonly prepares = signal(false);
  protected readonly failed = signal(false);

  /** ?day=1 … 5 opens the catalog on one weekday (*Zu den Angeboten* of a time window, slice 2A.8). */
  protected readonly filter = signal<CatalogFilter>({
    ...NO_FILTER,
    day: dayOf(this.route.snapshot.queryParamMap.get('day')),
  });
  protected readonly limit = signal(PAGE);

  /** The timetable while it is on the screen: its PDF button stands in the head of the page. */
  protected readonly table = viewChild(TimetableView);
  /** *Nach Zeitfenstern* instead of the list. */
  protected readonly timetable = signal(this.route.snapshot.queryParamMap.get('view') === 'timetable');
  /** Moves with every live change of an offering or a plan. */
  protected readonly live = this.modules.changes;

  /** The school's time grids; the select shows from two on (slice 2D.10). */
  protected readonly grids = signal<readonly TimeGrid[]>([]);
  protected readonly manyGrids = computed(() => this.grids().length > 1);
  /** The grid the user picked, in the list or in the timetable: both show the same one. Empty until then. */
  private readonly pickedGrid = signal('');
  /** The grids the chosen level and site stand for; empty for all. */
  private readonly scopeGrids = signal<readonly string[]>([]);
  /** Opens on the grid that most offerings of the chosen level and site use. */
  protected readonly gridId = computed(() =>
    this.manyGrids() ? this.pickedGrid() || openingGrid(this.offerings(), this.grids(), this.scopeGrids()) : '',
  );
  /** A text looks through every grid of the epoch, whatever is chosen: what the timetable shows is found (issue 428). */
  protected readonly everywhere = computed(() => this.manyGrids() && this.filter().query.trim() !== '');
  /** The epoch's offerings of the drawn grid, or of every grid while a text is searched. */
  protected readonly inGrid = computed(() => inGrid(this.offerings(), this.everywhere() ? '' : this.gridId()));

  protected readonly epoch = computed(() => this.epochs().find((e) => e.id === this.epochId()));
  /** "2026/27": the year of the first epoch's start and the last one's end. */
  protected readonly year = computed(() => {
    const list = this.epochs();
    const a = list[0]?.dates?.firstDay;
    const b = list[list.length - 1]?.dates?.lastDay;
    return a && b ? `${a.year}/${String(b.year % 100).padStart(2, '0')}` : '';
  });
  protected readonly subjects = computed(() => subjectsOf(this.inGrid()));
  protected readonly rows = computed(() => filterOfferings(this.inGrid(), this.filter()));
  protected readonly shown = computed(() => this.rows().slice(0, this.limit()));
  protected readonly more = computed(() => this.rows().length - this.shown().length);
  /** The column *Aktion* shows when the person may change an offering of the list. */
  protected readonly anyEdit = computed(() => this.rows().some(canEdit));
  protected readonly isFiltered = computed(() => filtered(this.filter()));
  protected readonly countText = computed(() => {
    const name = this.i18n.t('epochs.name', { n: this.epoch()?.number ?? 0 });
    const total = this.inGrid().length;
    return this.isFiltered()
      ? this.i18n.t('epochs.catalog.count.filtered', { n: this.rows().length, total, epoch: name })
      : this.i18n.t('epochs.catalog.count', { total, epoch: name, n: this.shown().length });
  });
  /** "Einschreibung 28.09.–09.10.2026 · Ziehung 09.10.2026, 18:00 · Abschlusswoche 14.–18.12.2026". */
  protected readonly info = computed(() => {
    const d = this.epoch()?.dates;
    if (!d) return '';
    return this.i18n.t('epochs.catalog.info', {
      enrolment: rangeText(d.enrolmentFirstDay, d.enrolmentLastDay),
      draw: numericDate(d.enrolmentLastDay),
      time: d.enrolmentClosesAt,
      closing: rangeText(d.closingFirstDay, d.closingLastDay),
    });
  });

  constructor() {
    const wayBack = inject(WayBack);
    wayBack.call(() => (this.timetable() ? this.i18n.t('plan.timetable.view.timetable') : ''));
    wayBack.keep('catalog.filter', this.filter);
    wayBack.keep('catalog.limit', this.limit);
    wayBack.keep('catalog.grid', this.pickedGrid);
    // An offering changed somewhere (live): the list follows.
    effect(() => {
      this.modules.changes();
      void untracked(() => this.load(this.route.snapshot.queryParamMap.get('epoch') ?? this.epochId()));
    });
  }

  /** Counts the loads: only the answer of the last one is shown, so never the offerings of another epoch or choice. */
  private loads = 0;

  private async load(epochId: string): Promise<void> {
    const mine = ++this.loads;
    try {
      this.grids.set((await this.modules.schoolSettings().catch(() => undefined))?.timeGrids ?? []);
      const answer = await this.api.listEpochOfferings(epochId);
      if (mine !== this.loads) return;
      this.epochs.set(answer.epochs);
      this.epochId.set(answer.epochId);
      this.offerings.set(answer.offerings);
      this.scope.set(answer.scope);
      this.scopeGrids.set(answer.scopeGridIds);
      this.prepares.set(answer.preparesEpochs);
      this.failed.set(false);
    } catch (error) {
      if (mine !== this.loads) return;
      console.warn('the catalog did not load', error);
      this.failed.set(true);
    } finally {
      this.loaded.set(true);
    }
  }

  /** The server saved another level or site: the offerings follow, the filters stay. */
  protected async scopeSaved(scope: CatalogScope): Promise<void> {
    this.scope.set(scope);
    await this.load(this.epochId());
  }

  /** Shows another epoch; the filters start over. */
  protected async pick(e: Epoch): Promise<void> {
    this.filter.set(NO_FILTER);
    this.limit.set(PAGE);
    await this.router.navigate([], {
      queryParams: { epoch: e.id, view: this.timetable() ? 'timetable' : null },
      replaceUrl: true,
      relativeTo: this.route,
    });
    await this.load(e.id);
  }

  /** *Liste* or *Nach Zeitfenstern*; the address keeps it, so the way back from an offering leads to it. */
  protected async show(timetable: boolean): Promise<void> {
    this.timetable.set(timetable);
    await this.router.navigate([], {
      queryParams: { view: timetable ? 'timetable' : null },
      queryParamsHandling: 'merge',
      replaceUrl: true,
      relativeTo: this.route,
    });
  }

  protected setDay(day: DayFilter): void {
    this.filter.update((f) => ({ ...f, day: f.day === day && day === 'none' ? 'all' : day }));
    this.limit.set(PAGE);
  }

  /** A weekday's button: 1 Monday … 5 Friday. */
  protected pickDay(weekday: number): void {
    this.setDay(weekday as DayFilter);
  }

  protected pickGrid(id: string): void {
    this.pickedGrid.set(id);
    this.limit.set(PAGE);
  }

  protected setQuery(query: string): void {
    this.filter.update((f) => ({ ...f, query }));
    this.limit.set(PAGE);
  }

  protected setSubject(subject: string): void {
    this.filter.update((f) => ({ ...f, subject }));
    this.limit.set(PAGE);
  }

  protected setKind(kind: string): void {
    this.filter.update((f) => ({ ...f, kind }));
    this.limit.set(PAGE);
  }

  protected clear(): void {
    this.filter.set(NO_FILTER);
    this.limit.set(PAGE);
  }

  protected loadMore(): void {
    this.limit.update((n) => n + PAGE);
  }

  /** "Robotik-Labor · G1". */
  protected title(o: Offering): string {
    const group = o.fields?.groupLabel ?? '';
    return group ? `${o.moduleTitle} · ${group}` : o.moduleTitle;
  }

  protected subjectText(o: Offering): string {
    return o.subjectName || this.i18n.t('modules.noSubject');
  }

  protected kindText(o: Offering): string {
    const k = KINDS.find((x) => x.kind === o.moduleKind);
    return o.typeLabel || (k ? this.i18n.t(k.name) : '');
  }
}
