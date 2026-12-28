import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';
import { GrpcError } from 'nggorpc';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  ChoreClass,
  ChorePeriod,
  GetChorePlanResponse,
  GetClassChoresResponse,
} from '../../../gen/schulkern/core/v1/chores';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { KeptChoice, oneAtATime } from '../lists/kept-choice';
import type { PlaceChoice } from '../lists/place-filter';
import { value } from '../people/labels';
import { LastChoice } from '../rpc/last-choice';
import { Turns } from '../rpc/turns';
import { DailyTabs } from '../shell/daily-tabs';
import { ChoreItems } from './chore-items';
import { ChorePeople } from './chore-people';
import { ChorePlan } from './chore-plan';
import { ChorePrint } from './chore-print';
import { ChoreWeeks } from './chore-weeks';
import { ChoresApi } from './chores.api';
import { chosenList, dayOf, isoOf, refusalOf } from './words';

export type ChoresView = 'day' | 'people' | 'week' | 'items' | 'print';

/** The views of a list by how its chores are given, the first one opens. */
const VIEWS: Readonly<Record<number, readonly ChoresView[]>> = {
  [ChorePeriod.CHORE_PERIOD_WEEKS]: ['people', 'items', 'print'],
  [ChorePeriod.CHORE_PERIOD_EPOCH]: ['day', 'people', 'items', 'print'],
  [ChorePeriod.CHORE_PERIOD_DAY]: ['day', 'week', 'items', 'print'],
};

/**
 * *Ämtli* (board ChoreList; UJ-19.S1, S2, S60 to S65): one list at a time, chosen by site, level and class, with the views that fit how its level gives the
 * chores: by school weeks, by the epoch or by the day (REQ-CUST-OPS-040). The parts of the page show and ask; every change runs here, one after the other,
 * and the page then shows what the server holds.
 */
@Component({
  selector: 'sk-chores-page',
  imports: [
    Button,
    ChoreItems,
    ChorePeople,
    ChorePlan,
    ChorePrint,
    ChoreWeeks,
    DailyTabs,
    Field,
    Icon,
    Input,
    LeaveQuestion,
  ],
  providers: [Leave],
  templateUrl: './chores.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChoresPage {
  protected readonly leave = inject(Leave);
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ChoresApi);
  protected readonly value = value;

  protected readonly lists = signal<readonly ChoreClass[] | undefined>(undefined);
  protected readonly failed = signal(false);
  /** Why the last change was not saved. */
  protected readonly refused = signal<I18nKey | ''>('');
  protected readonly kept = new KeptChoice((c) => this.api.choose(c));
  /** What the page shows stands in its address, so it opens the same after a reload and on the way back; the site and the level are kept with the account. */
  private readonly address = inject(ActivatedRoute).snapshot.queryParamMap;
  private shown: Readonly<Record<string, string | null>> = Object.fromEntries(
    this.address.keys.map((k) => [k, this.address.get(k)]),
  );
  private readonly classId = signal(this.address.get('class') ?? '');
  private readonly picked = signal(this.address.get('view') ?? '');
  protected readonly day = signal(dayOf(this.address.get('day')));
  protected readonly termId = signal(this.address.get('epoch') ?? '');
  protected readonly choreId = signal(this.address.get('chore') ?? '');

  protected readonly chosen = computed(() => chosenList(this.lists() ?? [], this.kept.picked(), this.classId()));
  protected readonly list = computed(() => this.chosen().list);
  protected readonly views = computed(() => VIEWS[this.list()?.rules?.period ?? 0] ?? []);
  protected readonly view = computed(() => {
    const all = this.views();
    return all.find((v) => v === this.picked()) ?? all[0];
  });
  protected readonly byWeeks = computed(() => this.list()?.rules?.period === ChorePeriod.CHORE_PERIOD_WEEKS);

  /** What is shown, with the list it belongs to: the answer of another list is never drawn. */
  private readonly answer = signal<
    { of: string; plan?: GetChorePlanResponse; weeks?: GetClassChoresResponse } | undefined
  >(undefined);
  private readonly keyOfList = computed(() => this.key(this.list()));
  protected readonly plan = computed(() => (this.answer()?.of === this.keyOfList() ? this.answer()?.plan : undefined));
  protected readonly weeks = computed(() =>
    this.answer()?.of === this.keyOfList() ? this.answer()?.weeks : undefined,
  );
  protected readonly chores = computed(() => this.plan()?.chores ?? this.weeks()?.chores ?? []);

  private readonly items = viewChild(ChoreItems);
  private readonly table = viewChild(ChoreWeeks);
  private readonly turns = new Turns();
  private readonly choices = new LastChoice();
  private readonly reload = oneAtATime(() => this.read());

  constructor() {
    const router = inject(Router);
    effect(() => {
      const queryParams = {
        class: this.classId() || null,
        view: this.picked() || null,
        day: isoOf(this.day()),
        epoch: this.termId() || null,
        chore: this.choreId() || null,
      };
      if (Object.entries(queryParams).some(([k, v]) => v !== (this.shown[k] ?? null))) {
        this.shown = queryParams;
        void router.navigate([], { queryParams, replaceUrl: true });
      }
    });
    inject(DestroyRef).onDestroy(
      this.leave.watch({
        dirty: () => (this.items()?.form.dirty() || this.table()?.form.dirty()) ?? false,
        settles: () => this.items()?.form.settles() ?? this.table()?.form.settles(),
        discard: () => {
          this.items()?.form.discard();
          this.table()?.form.discard();
        },
      }),
    );
    effect(() => {
      this.api.changes();
      untracked(() => void this.reload());
    });
  }

  /** The guard of the route. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  /** What of the address was no epoch of this list, or no day, is left out; the list then opens as it does without. */
  private async readPlan(list: ChoreClass): Promise<GetChorePlanResponse> {
    try {
      return await this.api.plan(list, this.day(), this.termId());
    } catch (error) {
      if (!(error instanceof GrpcError) || !['term_id', 'day'].includes(error.message)) throw error;
      this.day.set(undefined);
      this.termId.set('');
      return this.api.plan(list, undefined, '');
    }
  }

  private key(l: ChoreClass | undefined): string {
    return l ? `${l.classId} ${l.siteId} ${l.rules?.levelId} ${l.rules?.period}` : '';
  }

  protected load(): Promise<void> {
    return this.reload();
  }

  private async read(): Promise<void> {
    try {
      const all = await this.api.lists();
      this.kept.open(all.scope);
      this.lists.set(all.classes);
      const list = this.list();
      if (list) {
        const of = this.key(list);
        this.answer.set(
          this.byWeeks() ? { of, weeks: await this.api.weeks(list) } : { of, plan: await this.readPlan(list) },
        );
      }
      this.failed.set(false);
    } catch (error) {
      console.warn('the chores did not load', error);
      this.failed.set(true);
    }
  }

  protected async pick(choice: Partial<PlaceChoice>, control: HTMLSelectElement): Promise<void> {
    const place = { ...this.chosen().place, ...choice };
    if (!(await this.leave.mayLeave())) {
      control.value = choice.siteId === undefined ? this.chosen().place.levelId : this.chosen().place.siteId;
      return;
    }
    this.other();
    void this.kept.pick(place);
    await this.reload();
  }

  protected async pickClass(classId: string, control: HTMLSelectElement): Promise<void> {
    if (!(await this.leave.mayLeave())) {
      control.value = this.list()?.classId ?? '';
      return;
    }
    this.other();
    this.classId.set(classId);
    await this.reload();
  }

  /** Another list: its epochs and chores are others. */
  private other(): void {
    this.termId.set('');
    this.choreId.set('');
    this.refused.set('');
  }

  protected async show(view: ChoresView): Promise<void> {
    if (view === this.view() || !(await this.leave.mayLeave())) return;
    this.refused.set('');
    this.picked.set(view);
  }

  protected showDay(day: LocalDate | undefined): void {
    this.day.set(day);
    this.refused.set('');
    void this.reload();
  }

  protected openDay(day: LocalDate): void {
    this.picked.set('day');
    this.showDay(day);
  }

  protected showTerm(termId: string): void {
    this.termId.set(termId);
    void this.reload();
  }

  /** Runs a change after the ones before it and shows what holds then; the page says why the last choice of a control was refused. */
  protected readonly act = async (control: string, change: (api: ChoresApi) => Promise<unknown>): Promise<boolean> => {
    this.refused.set('');
    const done = await this.choices.save(
      control,
      () => this.turns.run(() => change(this.api)),
      (error) => this.refused.set(refusalOf(error)),
    );
    await this.reload();
    return done;
  };
}
