import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { GrpcError } from 'nggorpc';
import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../../../core/rpc/session.store';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { CatalogScope, Module, ModuleKind, OfferingLink } from '../../../../gen/schulkern/epochs/v1/modules';
import { Offering, OfferingStatus } from '../../../../gen/schulkern/epochs/v1/offerings';
import type { TeamWarning } from '../../../../gen/schulkern/epochs/v1/teamday';
import { I18n } from '../../../core/i18n/i18n';
import { WayBack } from '../../../core/way-back';
import { value } from '../../../core/people/labels';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { KINDS, kindName, meta, subjectName } from './labels';
import { ALL_EPOCHS, EpochGroup, byModule, byline, epochGroups, firstEpoch, teachersOf } from './module-catalog';
import { ModulesApi } from './modules.api';
import { SaveAnyway } from '../office/team-warnings';
import { CatalogScopeBar } from './scope';
import { unfitTime } from './time-question';
import { TeacherApi } from './teacher.api';
import { ruleCount, rulesLine } from './rules';
import { DAYS, colourOf, droppedWeeks, nextEpoch, roomText, seatsText, slotText, summaryText } from './offering-labels';

type View = 'mine' | 'all';

/** The filter value of *ohne Fach*: no subject ID is empty. */
const NO_SUBJECT = '-';

/**
 * The teacher's modules (board Modules; slice 2A.2, UJ-14.S1, S14, E21): *Meine Module* as cards with
 * the offerings by epoch, only the running one open (issue 540), and one block per offering in the next epoch (slice 2A.4: draft or released, with time, room and
 * places and the action to offer or change it; slice 2A.6: group, topic, *Freigeben* on a draft, a
 * cancelled one, and *Aus Epoche n übernehmen* or *Mit anderer Zeit anbieten* from the latest
 * earlier epoch, UJ-14.S10), and *Alle Module der Schule* to look
 * up, one row per module with who offers it: first those of the running epoch, then of the epoch one picks or the
 * whole catalog (wish 357, UJ-14.S36), searched by title or code and filtered by subject and *Modulform*. Only the author (and the school
 * admin) has the edit action. A released offering shows its requests against its places and how many
 * enrolments wait for the caller's decision, live (slice 2C.10, UJ-14.S19), and leads to its participants.
 */
@Component({
  selector: 'sk-modules-page',
  imports: [CatalogScopeBar, RouterLink, Button, Chip, Field, Input, Icon, SaveAnyway],
  templateUrl: './modules.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ModulesPage {
  /** The colour an offering carries: its Art's (slice 2D.11). */
  protected readonly colourOf = colourOf;
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ModulesApi);
  private readonly teacher = inject(TeacherApi);
  private readonly router = inject(Router);
  /** The participants page is the teacher's (the office reads an offering on its own pages): no link for the secretary. */
  private readonly session = inject(SessionStore);
  protected readonly teaches = computed(() => this.session.view() === Role.ROLE_TEACHER);

  protected readonly kinds = KINDS;
  protected readonly value = value;
  protected readonly noSubject = NO_SUBJECT;
  protected readonly meta = (m: Module) => meta(this.i18n, m);
  protected readonly kindName = (k: ModuleKind) => kindName(this.i18n, k);
  protected readonly subjectName = (m: Module) => subjectName(this.i18n, m);
  /** "keine", "1 Regel", "2 Regeln". */
  protected readonly rulesCount = (m: Module) =>
    m.rules.length === 0 ? this.i18n.t('modules.rules.none') : ruleCount(this.i18n, m.rules.length);
  protected readonly rulesText = (m: Module) => rulesLine(this.i18n, m.rules);

  /** ?view=all opens *Alle Module der Schule* (the office's *Modulkatalog*, slice 2A.7). */
  protected readonly view = signal<View>(
    inject(ActivatedRoute).snapshot.queryParamMap.get('view') === 'all' ? 'all' : 'mine',
  );
  protected readonly mine = signal<readonly Module[] | null>(null);
  protected readonly all = signal<readonly Module[] | null>(null);
  /** The released offerings of the school year, by module: the way to a colleague's participants. */
  protected readonly released = signal<readonly OfferingLink[]>([]);
  /** The level and site the list is narrowed to (slice 2E.8); unset for the secretary. */
  protected readonly scope = signal<CatalogScope | undefined>(undefined);
  protected readonly offeringsFailed = signal(false);
  protected readonly schoolFailed = signal(false);
  /** The filter *Archiviert* (slice 2A.9, UJ-14.E14): the archived modules instead of those in use. */
  protected readonly archived = signal(false);

  protected readonly query = signal('');
  protected readonly subject = signal('');
  protected readonly kind = signal('');
  /** The epoch one picked: its number, *all*, or empty for the first one shown. ?epoch= opens the page on it. */
  protected readonly epochChoice = signal(inject(ActivatedRoute).snapshot.queryParamMap.get('epoch') ?? '');
  protected readonly allEpochs = ALL_EPOCHS;
  protected readonly running = EpochState.EPOCH_STATE_RUNNING;
  /** The number of the shown epoch; 0 for *Alle Epochen* and for a year without epochs. */
  protected readonly epochShown = computed(() => {
    const choice = this.epochChoice();
    if (choice === ALL_EPOCHS) return 0;
    return (this.epochs().find((e) => String(e.number) === choice) ?? firstEpoch(this.epochs()))?.number ?? 0;
  });
  /** The released offerings of the shown epoch, by module. */
  private readonly inEpoch = computed(() => byModule(this.released(), this.epochShown()));
  /** The modules of the shown epoch, or all of them. */
  protected readonly ofEpoch = computed(() => {
    const all = this.all() ?? [];
    return this.epochShown() === 0 ? all : all.filter((m) => this.inEpoch().has(m.id));
  });
  /** Who teaches a module in the shown epoch; with *Alle Epochen* in the whole school year. */
  private readonly teachers = (m: Module) =>
    teachersOf(
      this.epochShown() === 0 ? this.released().filter((o) => o.moduleId === m.id) : (this.inEpoch().get(m.id) ?? []),
    );
  protected readonly offeredBy = (m: Module) => byline(this.i18n, m, this.teachers(m));
  /** The same on a card of *Meine Module*: in the whole school year, her drafts too. */
  protected readonly cardBy = (m: Module) =>
    byline(
      this.i18n,
      m,
      teachersOf([
        ...this.released().filter((o) => o.moduleId === m.id),
        ...this.groupsOf(m).flatMap((g) => g.own.filter((o) => o.status !== OfferingStatus.OFFERING_STATUS_CANCELLED)),
      ]),
    );

  /** The school's subjects (the settings' list), then *ohne Fach*. */
  protected readonly schoolSubjects = signal<readonly { id: string; name: string }[]>([]);
  protected readonly subjects = computed(() => [
    ...this.schoolSubjects(),
    { id: NO_SUBJECT, name: this.i18n.t('modules.noSubject') },
  ]);

  protected readonly filtered = computed(() => {
    const q = this.query().trim().toLowerCase();
    const subject = this.subject();
    const kind = this.kind();
    return this.ofEpoch().filter(
      (m) =>
        (!q || [m.title, m.code, m.ownerName, ...this.teachers(m)].some((t) => t.toLowerCase().includes(q))) &&
        (!subject || (subject === NO_SUBJECT ? !m.subjectId : m.subjectId === subject)) &&
        (!kind || String(m.kind) === kind),
    );
  });

  protected readonly hasFilter = computed(() => !!(this.query() || this.subject() || this.kind()));

  /** The caller's offerings and the epochs of the year (slice 2A.4). */
  protected readonly offerings = signal<readonly Offering[]>([]);
  protected readonly epochs = signal<readonly Epoch[]>([]);
  /** The epoch the cards show and offer in next. */
  protected readonly next = computed(() => nextEpoch(this.epochs()));
  protected readonly slotText = (o: Offering) => slotText(this.i18n, o);
  protected readonly roomText = (o: Offering) => roomText(this.i18n, o);
  protected readonly seatsText = (o: Offering) => seatsText(this.i18n, o);
  /** The school has two grids or more: an offering's time line names its grid. */
  protected readonly manyGrids = signal(false);
  protected readonly summaryText = (o: Offering) => summaryText(this.i18n, o, this.manyGrids());
  protected readonly draft = OfferingStatus.OFFERING_STATUS_DRAFT;
  protected readonly cancelled = OfferingStatus.OFFERING_STATUS_CANCELLED;

  /** The released offerings' requests and the enrolments waiting for a decision, by offering (UJ-14.S19). */
  private countsSeq = 0;
  private readonly counts = signal<ReadonlyMap<string, { places: string; waiting: string }>>(new Map());
  protected readonly countsOf = (o: Offering) => this.counts().get(o.id);

  /** Why the last action failed, when there is more to say than that it was not saved. */
  protected readonly failedText = signal('');
  /** The line after a copy or a release on a card (slice 2A.6). */
  protected readonly toast = signal('');
  /** Under the toast of a copy: the weeks of the week programme the target epoch has no room for (UJ-14.E16). */
  protected readonly hint = signal('');
  protected readonly busy = signal(false);
  protected readonly failedAction = signal(false);

  /** A module's offerings in the next epoch that the caller teaches: one block each, by group. */
  protected blocksOf(m: Module): Offering[] {
    const epoch = this.next()?.id;
    return this.offerings()
      .filter((o) => o.moduleId === m.id && o.fields?.epochId === epoch)
      .sort((a, b) => (a.fields?.groupLabel ?? '').localeCompare(b.fields?.groupLabel ?? '', 'de'));
  }

  /** *Modul angeboten in*: its offerings by epoch (issue 540). */
  protected groupsOf(m: Module): EpochGroup[] {
    return epochGroups(m.id, this.epochs(), this.offerings(), this.teaches() ? this.released() : [], this.next()?.id);
  }

  /** The epochs a person opened or folded, by module and epoch: she finds them so when she comes back. */
  private readonly folds = signal<Readonly<Record<string, boolean>>>({});

  protected isOpen(m: Module, g: EpochGroup): boolean {
    return this.folds()[`${m.id}:${g.epoch.id}`] ?? g.open;
  }

  protected fold(m: Module, epochId: string, open: boolean): void {
    this.folds.update((all) => ({ ...all, [`${m.id}:${epochId}`]: open }));
  }

  protected toggled(m: Module, g: EpochGroup, event: Event): void {
    const open = (event.target as HTMLDetailsElement).open;
    if (open !== this.isOpen(m, g)) this.fold(m, g.epoch.id, open);
  }

  /** "Epoche 1: 12 Angebote, vorbei". */
  protected groupText(g: EpochGroup): string {
    const text = this.i18n.t(g.count === 1 ? 'modules.epochGroup.one' : 'modules.epochGroup.many', {
      n: g.epoch.number,
      count: g.count,
    });
    if (g.over) return `${text}, ${this.i18n.t('modules.epochGroup.over')}`;
    return g.running ? `${text}, ${this.i18n.t('modules.epochGroup.running')}` : text;
  }

  /** Who gives an offering: said where somebody else does, alone or with her. */
  protected givenBy(names: readonly string[]): string {
    return this.i18n.t('modules.by.teachers', { names: names.join(', ') });
  }

  /** "Mo 13:30–14:30 · Entwurf". */
  protected otherText(o: Offering): string {
    return [
      slotText(this.i18n, o),
      o.fields?.groupLabel ?? '',
      o.status === OfferingStatus.OFFERING_STATUS_DRAFT ? this.i18n.t('modules.state.draft') : '',
    ]
      .filter(Boolean)
      .join(' · ');
  }

  private activeOf(m: Module): Offering[] {
    return this.blocksOf(m).filter((o) => o.status !== OfferingStatus.OFFERING_STATUS_CANCELLED);
  }

  /** An offering of an epoch that is over is held as it was: the card offers no change of it. */
  protected changeable(o: Offering): boolean {
    const e = this.epochs().find((x) => x.id === o.fields?.epochId);
    return o.editable && e?.state !== EpochState.EPOCH_STATE_DONE;
  }

  /** The label of the next parallel group of the module in the next epoch: G2 after one offering (UJ-14.S11). */
  protected nextGroup(m: Module): string {
    return `G${this.blocksOf(m).filter((o) => o.status !== OfferingStatus.OFFERING_STATUS_CANCELLED).length + 1}`;
  }

  /** The module has a draft or a released offering in the next epoch. */
  protected hasActive(m: Module): boolean {
    return this.activeOf(m).length > 0;
  }

  /** The module's released offering of the latest epoch before the next one, to copy (UJ-14.S10). */
  protected previousOf(m: Module): Offering | undefined {
    const next = this.next()?.number ?? 0;
    return this.offerings()
      .filter(
        (o) => o.moduleId === m.id && o.status === OfferingStatus.OFFERING_STATUS_RELEASED && o.epochNumber < next,
      )
      .sort((a, b) => b.epochNumber - a.epochNumber)[0];
  }

  /** *Aus Epoche n übernehmen*: a draft for the next epoch with the same values but the topic. */
  protected async copy(m: Module, from: Offering, into: Epoch, withEnrolments: boolean): Promise<void> {
    await this.act(async () => {
      const answer = await this.api
        .copyOffering(crypto.randomUUID(), from.id, into.id, withEnrolments)
        .catch((error: unknown) => {
          // The module has become an *Angebot* since, which needs a time (UJ-14.E38).
          if (error instanceof GrpcError && error.message === 'offer_needs_time')
            this.failedText.set(this.i18n.t('modules.offer.copy.needsTime', { title: m.title, n: from.epochNumber }));
          if (error instanceof GrpcError && error.message === 'other_year')
            this.failedText.set(this.i18n.t('epochs.copy.otherYear'));
          throw error;
        });
      const copied = answer.offering;
      if (copied) {
        this.offerings.update((list) => [...list, copied]);
        this.toast.set(this.i18n.t('modules.offer.copied', { title: m.title, n: from.epochNumber }));
        this.fold(m, into.id, true);
        this.hint.set(
          [
            withEnrolments ? this.i18n.t('modules.offer.copy.taken', { n: answer.taken, out: answer.notTaken }) : '',
            droppedWeeks(this.i18n, into.number, answer.targetWeeks, answer.droppedWeeks),
          ]
            .filter(Boolean)
            .join(' '),
        );
      }
    });
  }

  /** The modules whose offering is taken over with its enrolments (issue 559). */
  protected readonly taking = signal<ReadonlySet<string>>(new Set());

  protected take(moduleId: string): void {
    this.taking.update((all) => {
      const next = new Set(all);
      if (!next.delete(moduleId)) next.add(moduleId);
      return next;
    });
  }

  /** The draft whose time does not fit its teachers: nothing is released before *Trotzdem speichern* (issue 565). */
  protected readonly unfit = signal<{ readonly id: string; readonly warnings: readonly TeamWarning[] } | undefined>(
    undefined,
  );

  /** *Freigeben* on a draft's block; a warning opens the form, where a reason can be given. */
  protected async release(m: Module, o: Offering, anyway = false): Promise<void> {
    await this.act(async () => {
      this.unfit.set(undefined);
      const f = o.fields;
      if (!anyway && f && !f.noFixedTime) {
        const request = {
          offeringId: o.id,
          epochId: f.epochId,
          weekday: f.weekday,
          startsAt: o.startsAt,
          endsAt: o.endsAt,
          gridId: f.gridId,
          roomId: f.roomId,
          teacherIds: f.secondTeacherId ? [f.secondTeacherId] : [],
          keepsLead: true,
        };
        const warnings = await unfitTime(this.api, request, () => true);
        if (warnings.length > 0) {
          this.unfit.set({ id: o.id, warnings });
          return;
        }
      }
      const answer = await this.api.releaseOffering(crypto.randomUUID(), o.id);
      if (answer.warnings.length > 0) {
        await this.router.navigate(['/modules', m.id, 'offer'], { queryParams: { offering: o.id } });
        return;
      }
      const released = answer.offering;
      if (released) this.offerings.update((list) => list.map((x) => (x.id === released.id ? released : x)));
      this.toast.set(this.i18n.t('modules.offer.releasedToast', { title: m.title }));
      if (answer.enrolled + answer.notTaken > 0)
        this.hint.set(this.i18n.t('modules.offer.taken.enrolled', { n: answer.enrolled, out: answer.notTaken }));
    });
  }

  private async act(action: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.toast.set('');
    this.hint.set('');
    this.failedAction.set(false);
    this.failedText.set('');
    try {
      await action();
    } catch (error) {
      console.warn('the offering was not changed', error);
      this.failedAction.set(true);
    } finally {
      this.busy.set(false);
    }
  }

  constructor() {
    const wayBack = inject(WayBack);
    wayBack.keep('modules.view', this.view);
    wayBack.keep('modules.archived', this.archived);
    wayBack.keep('modules.query', this.query);
    wayBack.keep('modules.subject', this.subject);
    wayBack.keep('modules.kind', this.kind);
    wayBack.keep('modules.epoch', this.epochChoice);
    wayBack.keep('modules.folds', this.folds);
    void this.load();
    // The offerings load again with every OfferingChanged event (live).
    // The subjects with their colours and the school's modules too (slice 2A.11: a colour restyles live).
    effect(() => {
      const changed = this.api.changes();
      void this.loadOfferings();
      if (changed > 0) untracked(() => void this.reloadSchool());
    });
    // The requests and the waiting enrolments of the next epoch's offerings, again with every plan event.
    effect(() => {
      this.teacher.changes();
      const epoch = this.next()?.id;
      if (epoch) untracked(() => void this.loadCounts(epoch));
    });
  }

  private async loadCounts(epochId: string): Promise<void> {
    const seq = ++this.countsSeq;
    try {
      const week = await this.teacher.week(epochId);
      if (seq !== this.countsSeq) return;
      const counts = new Map<string, { places: string; waiting: string }>();
      for (const o of week.offerings) {
        const max = o.fields?.maxParticipants ?? 0;
        const n = o.enrolled + o.requested;
        const waiting = week.pending.filter((p) => p.offeringId === o.id).length;
        counts.set(o.id, {
          places:
            max === 0
              ? this.i18n.t('plan.search.places.none', { n: o.enrolled })
              : n > max
                ? this.i18n.t('plan.search.places.over', { n, max })
                : this.i18n.t('plan.search.places.some', { n, max }),
          waiting:
            waiting === 0
              ? ''
              : this.i18n.t(waiting === 1 ? 'modules.offer.waiting.one' : 'modules.offer.waiting.many', { n: waiting }),
        });
      }
      this.counts.set(counts);
    } catch (error) {
      console.warn('the requests did not load', error);
    }
  }

  /**
   * One load at a time, plus one follow-up, for the offerings and for the modules: an older answer never lands
   * after a newer one, and a burst of events (an import of many drafts) costs two loads, not one each (issue 181).
   */
  private readonly offeringLoads = new SingleFlight(() => this.fetchOfferings());
  private readonly schoolLoads = new SingleFlight(() => this.fetchSchool());

  private loadOfferings(): Promise<void> {
    return this.offeringLoads.run();
  }

  private async fetchOfferings(): Promise<void> {
    try {
      const answer = await this.api.myOfferings();
      this.offerings.set(answer.offerings);
      this.epochs.set(answer.epochs);
      this.offeringsFailed.set(false);
    } catch (error) {
      console.warn('the offerings did not load', error);
      this.offeringsFailed.set(true);
    }
  }

  /** The modules and the subjects (again, in place: nothing blinks and the filters stay). */
  private load(): Promise<void> {
    return this.schoolLoads.run();
  }

  private reloadSchool(): Promise<void> {
    return this.schoolLoads.run();
  }

  private async fetchSchool(): Promise<void> {
    try {
      const archived = this.archived();
      const [mine, all, settings] = await Promise.all([
        this.api.mine(archived),
        this.api.school(archived),
        this.api.schoolSettings(),
      ]);
      this.schoolSubjects.set(settings?.subjects ?? []);
      this.manyGrids.set((settings?.timeGrids.length ?? 0) > 1);
      this.mine.set(mine);
      this.all.set(all.modules);
      this.released.set(all.offerings);
      this.scope.set(all.scope);
      this.schoolFailed.set(false);
    } catch (error) {
      console.warn('the modules did not load', error);
      // The page says so; a list read earlier stays on the screen (it may belong to the archive switched away from).
      this.schoolFailed.set(true);
    }
  }

  /** The server saved another level or site: the list follows. */
  protected async scopeSaved(scope: CatalogScope): Promise<void> {
    this.scope.set(scope);
    await this.reloadSchool();
  }

  protected toggleArchived(): void {
    this.archived.update((on) => !on);
    // An archived module is rarely offered now: the archive shows the whole catalog.
    this.epochChoice.set(this.archived() ? ALL_EPOCHS : '');
    this.mine.set(null);
    this.all.set(null);
    void this.load();
  }

  protected clearFilter(): void {
    this.query.set('');
    this.subject.set('');
    this.kind.set('');
  }

  /** The released offerings of a module in the shown epoch: the way to their participants. */
  protected linksOf(m: Module): readonly OfferingLink[] {
    return this.teaches() ? (this.inEpoch().get(m.id) ?? []) : [];
  }

  /** "Mo 08:25 · Gruppe S1": which offering of the epoch the link means (the time only with a fixed time). */
  protected linkText(o: OfferingLink): string {
    const day = o.weekday >= 1 && o.weekday <= DAYS.length && o.startsAt ? this.i18n.t(DAYS[o.weekday - 1]) : '';
    return [
      day ? `${day} ${o.startsAt}` : '',
      o.groupLabel ? this.i18n.t('modules.link.group', { label: o.groupLabel }) : '',
    ]
      .filter((p) => p)
      .join(' · ');
  }

  /** "Teilnehmende · Mo 08:25", without a fixed time and a group only "Teilnehmende". */
  protected linkName(o: OfferingLink): string {
    return [this.i18n.t('epochs.tm.participants'), this.linkText(o)].filter((p) => p).join(' · ');
  }

  /** The accessible name keeps the visible text first: "Teilnehmende · Mo 08:25: Chor". */
  protected linkLabel(m: Module, o: OfferingLink): string {
    return `${this.linkName(o)}: ${m.title}`;
  }

  protected offered(m: Module): string {
    return m.timesOffered === 0
      ? this.i18n.t('modules.offered.never')
      : this.i18n.t(m.timesOffered === 1 ? 'modules.offered.one' : 'modules.offered.other', { n: m.timesOffered });
  }
}
