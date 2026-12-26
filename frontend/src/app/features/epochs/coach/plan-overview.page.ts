import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { RouterLink } from '@angular/router';
import { EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { EpochChoice } from '../../../../gen/schulkern/epochs/v1/coach';
import { EnrolmentStatus } from '../../../../gen/schulkern/epochs/v1/plans';
import {
  PlanOverviewChild,
  PlanOverviewChoice,
  PlanOverviewEntry,
  PlanOverviewWeek,
} from '../../../../gen/schulkern/epochs/v1/plan_overview';
import { SelfModuleState } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { oneAtATime } from '../../../core/lists/kept-choice';
import { PlaceChoice, PlaceFilter } from '../../../core/lists/place-filter';
import { numericDate, value } from '../../../core/people/labels';
import { officeView } from '../../../core/people/office';
import { SessionStore } from '../../../core/rpc/session.store';
import { WayBack } from '../../../core/way-back';
import { Icon } from '../../../ui/icon';
import { PrintButton } from '../exports/print-button';
import { DAYS } from '../teacher/offering-labels';
import { PlanOverview, PlanOverviewApi } from './plan-overview.api';
import { yearLabel } from './coach';

const EVERYTHING: PlanOverviewChoice = { siteId: '', levelId: '', coachUserId: '', classId: '' };

const sameChoice = (a: PlanOverviewChoice, b: PlanOverviewChoice): boolean =>
  a.siteId === b.siteId && a.levelId === b.levelId && a.coachUserId === b.coachUserId && a.classId === b.classId;

const STATES: Partial<Record<EnrolmentStatus, I18nKey>> = {
  [EnrolmentStatus.ENROLMENT_STATUS_PENDING]: 'epochs.planOverview.pending',
  [EnrolmentStatus.ENROLMENT_STATUS_REQUESTED]: 'epochs.planOverview.requested',
  [EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED]: 'epochs.planOverview.waitlisted',
};

/** A self module that waits, in the words of the week planner. */
const SELF_STATES: Partial<Record<SelfModuleState, I18nKey>> = {
  [SelfModuleState.SELF_MODULE_STATE_PROPOSED]: 'plan.self.chip.proposed',
  [SelfModuleState.SELF_MODULE_STATE_REVISION_REQUESTED]: 'plan.self.chip.revision',
};

/**
 * *Epochenpläne* (issue 457; REQ-CUST-ACAD-091; board PlanOverview; UJ-16.S81 to S84, E81): a block for each child, a line for each day and a
 * column for each window of her own time grid. The server places everything; the page only draws. It opens with what was chosen last, and always
 * with the current epoch.
 */
@Component({
  selector: 'sk-plan-overview-page',
  imports: [Icon, NgTemplateOutlet, PeopleSearch, PlaceFilter, PrintButton, RouterLink],
  templateUrl: './plan-overview.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PlanOverviewPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PlanOverviewApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly days = DAYS;

  protected readonly overview = signal<PlanOverview | null>(null);
  protected readonly failed = signal(false);
  protected readonly loading = signal(false);
  /** The epoch chosen on this page, '' for the current one; only the arrow back brings a choice again. */
  protected readonly epochId = signal('');
  /** The choice made on this page; without one the server says what was chosen last. */
  private readonly picked = signal<PlanOverviewChoice | undefined>(undefined);
  /** The last of these choices the server has answered. */
  private answered: PlanOverviewChoice | undefined;
  /** The children who are not to be in the file. */
  protected readonly off = signal<ReadonlySet<string>>(new Set());
  /** The choice the server has kept last ('' before the first), and whether the last one was not kept. */
  protected readonly kept = signal('');
  protected readonly notKept = signal(false);
  private keeping: Promise<void> = Promise.resolve();
  private last: PlanOverviewChoice | undefined;

  protected readonly office = computed(() => officeView(this.session.view()));
  protected readonly head = computed(() => this.overview()?.head);
  protected readonly search = new ListSearch();
  /** Those with a week first: the others, of a level without the overview, are only there for the file. */
  protected readonly all = computed(() => {
    const all = this.overview()?.children ?? [];
    return [...all.filter((c) => c.week), ...all.filter((c) => !c.week)];
  });
  /** Whom the search leaves; the file holds those of them that are ticked. */
  protected readonly children = computed(() => this.search.find(this.all(), (c) => [c.name, c.className, c.coachName]));
  protected readonly choice = computed(() => this.head()?.choice ?? EVERYTHING);
  /** The levels are those of the chosen site already. */
  protected readonly pairs = computed<PlaceChoice[]>(() =>
    (this.head()?.levels ?? []).map((l) => ({ siteId: this.choice().siteId, levelId: l.id })),
  );
  protected readonly mine = computed(() => {
    const [own, c] = [this.head()?.ownCoachId, this.choice()];
    return !!own && c.coachUserId === own && !c.siteId && !c.levelId && !c.classId;
  });
  protected readonly printed = computed(() => this.children().filter((c) => !this.off().has(c.studentId)));
  protected readonly printLabel = computed(() => {
    const [n, of] = [this.printed().length, this.children().length];
    return n === of ? this.i18n.t('epochs.planOverview.pdf') : this.i18n.t('epochs.planOverview.pdf.some', { n, of });
  });
  protected readonly without = computed(() => (this.head()?.withoutOverview ?? []).join(', '));
  protected readonly makePdf = () =>
    this.api.pdf(
      this.head()?.epoch?.id ?? '',
      this.printed().map((c) => c.studentId),
    );

  /** The whole page has to be read, or only the children whose plan or offering changed. */
  private whole = true;
  private readonly touched = { children: new Set<string>(), offerings: new Set<string>() };

  private readonly load = oneAtATime(async () => {
    const [epochId, picked, shown] = [this.epochId(), this.picked(), this.overview()];
    const whole = this.whole || !shown;
    const ids = whole ? [] : this.changedOf(shown);
    this.whole = false;
    this.touched.children.clear();
    this.touched.offerings.clear();
    if (!whole && ids.length === 0) return;
    this.loading.set(true);
    try {
      const got = whole
        ? await this.api.read(epochId, picked)
        : await this.api.read(shown.head.epoch?.id ?? '', shown.head.choice, ids);
      // Something else was chosen meanwhile: the next load follows.
      if (epochId !== this.epochId() || picked !== this.picked()) return;
      if (whole) this.overview.set(got);
      else {
        const news = new Map(got.children.map((c) => [c.studentId, c]));
        // One who is not there any more changes the choices too: the whole page follows.
        if (news.size < ids.length) this.reload();
        else this.overview.set({ ...shown, children: shown.children.map((c) => news.get(c.studentId) ?? c) });
      }
      this.answered = picked;
      // A part that fits nobody (any more) is all: it is not to come back with another choice later.
      const applies = got.head.choice;
      if (whole && picked && applies && !sameChoice(picked, applies)) this.keep(applies);
      this.failed.set(false);
    } catch (error) {
      console.warn('the week plans did not load', error);
      // What was asked for is still missing: the next event reads everything.
      this.whole = true;
      this.failed.set(true);
    } finally {
      this.loading.set(false);
    }
  });

  constructor() {
    const back = inject(WayBack);
    back.keep('planOverview.epoch', this.epochId);
    back.keep('planOverview.off', this.off);
    effect(() => {
      this.api.changes();
      this.epochId();
      this.picked();
      untracked(() => this.reload());
    });
    this.api.plans.pipe(takeUntilDestroyed()).subscribe((id) => {
      this.touched.children.add(id);
      void this.load();
    });
    this.api.offerings.pipe(takeUntilDestroyed()).subscribe((id) => {
      this.touched.offerings.add(id);
      void this.load();
    });
  }

  private reload(): void {
    this.whole = true;
    void this.load();
  }

  /** The children with a week whose plan changed, or who hold an offering that changed. */
  private changedOf(shown: PlanOverview): string[] {
    const { children, offerings } = this.touched;
    const holds = (e: PlanOverviewEntry) => offerings.has(e.offeringId);
    return shown.children
      .filter(
        ({ studentId, week }) =>
          week &&
          (children.has(studentId) ||
            week.unplaced.some(holds) ||
            week.days.some((d) => d.cells.some((c) => c.entries.some(holds)))),
      )
      .map((c) => c.studentId);
  }

  /** What was chosen counts at once, and is kept for the next time as the server understood it: each after the one before. */
  protected pick(part: Partial<PlanOverviewChoice>): void {
    // Two choices in a row: the second one goes on from the first, although its answer is still on the way.
    const picked = this.picked();
    const choice = { ...(picked && picked !== this.answered ? picked : this.choice()), ...part };
    this.picked.set(choice);
    this.keep(choice);
  }

  private keep(choice: PlanOverviewChoice): void {
    this.last = choice;
    this.notKept.set(false);
    this.keeping = this.keeping.then(async () => {
      try {
        await this.api.keep(choice);
        this.kept.set(Object.values(choice).join(' '));
      } catch (error) {
        console.warn('the choice was not kept', error);
        if (this.last === choice) this.notKept.set(true);
      }
    });
  }

  /** Another site keeps the level; the server drops one that nobody has there. */
  protected pickPlace(place: PlaceChoice): void {
    this.pick(place.siteId === this.choice().siteId ? place : { siteId: place.siteId });
  }

  protected pickMine(): void {
    this.pick({ ...EVERYTHING, coachUserId: this.head()?.ownCoachId ?? '' });
  }

  protected toggle(id: string): void {
    this.off.update((off) => {
      const next = new Set(off);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  }

  protected toggleAll(): void {
    // Only whom the page shows: what is unticked in a hidden block stays unticked.
    const untick = this.printed().length > 0;
    this.off.update((off) => {
      const next = new Set(off);
      for (const c of this.children())
        if (untick) next.add(c.studentId);
        else next.delete(c.studentId);
      return next;
    });
  }

  protected epochOption(c: EpochChoice): string {
    const params = { n: c.epoch?.number ?? 0, year: yearLabel(c) };
    return this.i18n.t(
      c.epoch?.state === EpochState.EPOCH_STATE_DONE ? 'epochs.coach.epoch.over' : 'epochs.coach.epoch.option',
      params,
    );
  }

  /** The child's week plan: the coach's page; for the secretary, who has none, the planner in her name. */
  protected readonly link = computed(() => (this.session.view() === Role.ROLE_SECRETARY ? '/plan' : '/coachees'));
  protected query(c: PlanOverviewChild) {
    return { student: c.studentId, epoch: this.head()?.epoch?.id ?? '' };
  }

  /** "Lukas Meier · OS 7/8". */
  protected about(c: PlanOverviewChild): string {
    return [c.coachName || this.i18n.t('epochs.planOverview.noCoach'), c.className].filter(Boolean).join(' · ');
  }

  /** The line of the noon stands before this column. */
  protected noon(week: PlanOverviewWeek, column: number): boolean {
    return column === week.morning && column > 0;
  }

  /** "wartet", "Schnuppern · Warteliste", "einmal am 18.01.2027"; '' for what simply holds. */
  protected state(e: PlanOverviewEntry): string {
    const key = STATES[e.status] ?? SELF_STATES[e.selfState];
    return [
      e.trial && this.i18n.t('epochs.planOverview.trial'),
      key && this.i18n.t(key),
      e.onceOn && this.i18n.t('epochs.planOverview.once', { date: numericDate(e.onceOn) }),
    ]
      .filter(Boolean)
      .join(' · ');
  }
}
