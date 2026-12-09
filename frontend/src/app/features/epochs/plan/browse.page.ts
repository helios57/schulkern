import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { OfferingStatus } from '../../../../gen/schulkern/epochs/v1/offerings';
import { EnrolmentStatus, SearchHit, SearchOfferingsResponse } from '../../../../gen/schulkern/epochs/v1/plans';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { kindName } from '../teacher/labels';
import { DAYS, epochLabel, slotText, windowText } from '../teacher/offering-labels';
import { PlanApi } from './plan.api';
import {
  DAY_VALUES,
  DEFAULT_FILTERS,
  Day,
  Filters,
  KINDS_FILTER,
  enrolmentOf,
  filterParams,
  isFiltered,
  parseFilters,
  setParams,
  toRequest,
} from './search';
import { tenths } from './plan';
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
  clash: string;
  /** The action's label, empty when the card has none (enrolled, or choosing is closed). */
  act: string;
  enrolled: { key: I18nKey; tone: 'ok' | 'accent' | 'warn' } | undefined;
  enrolmentId: string;
  /** The enrolment the action replaces: the choice that holds the first window. */
  replaces: string;
}

/**
 * The search list (board Browse, slice 2B.2; UJ-15.S5, S6, S7, S8, E8, UJ-14.S7, E23): every released
 * offering of the epoch that matches the text and the filters, on one page without paging, each with
 * exactly one action: *Einschreiben* or *Platz anfragen* (the choice of its window is replaced), or the
 * state with *Entfernen*. The text and the filters live in the address, so a reload and the way back
 * from the planner (which keeps them in PlanApi) show the same list. The list loads again with every
 * live change of the offerings.
 */
@Component({
  selector: 'sk-browse-page',
  imports: [Chip, Icon, RouterLink, UndoToast],
  templateUrl: './browse.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BrowsePage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PlanApi);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly params = toSignal(this.route.queryParamMap, { requireSync: true });

  protected readonly filters = computed<Filters>(() => parseFilters((k) => this.params().get(k)));
  protected readonly answer = signal<SearchOfferingsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly notStudent = signal(false);
  protected readonly error = signal(false);
  protected readonly busy = signal(false);
  /** The choice just removed, which the toast offers to bring back (UJ-15.S25). */
  protected readonly removed = signal<{ id: string; title: string } | undefined>(undefined);
  /** The filter whose options are open. */
  protected readonly open = signal<Drop | ''>('');
  /** The text as typed; the address follows with every keystroke. */
  protected readonly text = signal(parseFilters((k) => this.params().get(k)).q);
  private asked = 0;

  protected readonly epoch = computed(() => this.answer()?.epoch);
  protected readonly canPick = computed(() => this.epoch()?.state === EpochState.EPOCH_STATE_ENROLMENT_OPEN);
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
          n: p.enrolments.length,
        })
      : '';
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
      this.i18n.t('plan.search.count.some', { n: a.hits.length, total: a.total }) +
      (f.free ? this.i18n.t('plan.search.count.fit') : '')
    );
  });
  protected readonly canShowAll = computed(() => isFiltered(this.filters()));
  protected readonly cards = computed(() => this.answer()?.hits.map((h) => this.card(h)) ?? []);

  /** The filters that open a list of options, with the label each chip shows. */
  protected readonly drops = computed(() => {
    const f = this.filters();
    return [
      { drop: 'subject' as const, name: this.i18n.t('plan.search.f.subject'), value: f.subject },
      { drop: 'day' as const, name: this.i18n.t('plan.search.f.day'), value: this.dayName(f.day) },
      {
        drop: 'kind' as const,
        name: this.i18n.t('plan.search.f.kind'),
        value: f.kind ? kindName(this.i18n, f.kind) : '',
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
      case 'kind':
        return [
          { ...all, on: !f.kind },
          ...KINDS_FILTER.map((k) => ({ label: kindName(this.i18n, k), on: f.kind === k, value: String(k) })),
        ];
      default:
        return [];
    }
  });
  protected readonly panelLabel = computed(() => {
    const d = this.drops().find((x) => x.drop === this.open());
    return d ? this.i18n.t('plan.search.f.pick', { name: d.name }) : '';
  });

  constructor() {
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
    } catch (e) {
      if (mine !== this.asked) return;
      if (e instanceof GrpcError && e.code === GrpcStatus.PERMISSION_DENIED) this.notStudent.set(true);
      else this.failed.set(true);
    }
  }

  private card(hit: SearchHit): Card {
    const o = hit.offering!;
    const f = o.fields;
    const max = f?.maxParticipants ?? 0;
    const n = o.enrolled + o.requested;
    const en = enrolmentOf(this.answer()?.plan, o.id);
    const study = o.moduleKind === ModuleKind.MODULE_KIND_STUDY_TIME;
    const first = hit.clashWith[0];
    const ask = max > 0;
    let act = '';
    if (!en && this.canPick() && o.status === OfferingStatus.OFFERING_STATUS_RELEASED) {
      act = first
        ? this.i18n.t(ask ? 'plan.search.act.replaceAsk' : 'plan.search.act.replace', { title: first.title })
        : this.i18n.t(ask ? 'plan.search.act.ask' : 'plan.search.act.enrol');
    }
    return {
      hit,
      title: f?.groupLabel ? `${o.moduleTitle} · ${f.groupLabel}` : o.moduleTitle,
      topic: f?.topic ?? '',
      kind: study ? this.i18n.t('plan.kind.studyTime') : kindName(this.i18n, o.moduleKind),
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
      clash: hit.clashWith.map((c) => c.title).join(', '),
      act,
      enrolled: en
        ? en.status === EnrolmentStatus.ENROLMENT_STATUS_REQUESTED
          ? { key: 'plan.asked', tone: 'accent' }
          : en.status === EnrolmentStatus.ENROLMENT_STATUS_PENDING
            ? { key: 'plan.waiting', tone: 'warn' }
            : { key: 'plan.search.state.in', tone: 'ok' }
        : undefined,
      enrolmentId: en?.id ?? '',
      replaces: first?.enrolmentId ?? '',
    };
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

  protected toggleDrop(drop: Drop): void {
    this.open.set(this.open() === drop ? '' : drop);
  }

  protected pick(value: string): void {
    const drop = this.open();
    if (!drop) return;
    this.open.set('');
    if (drop === 'subject') this.show({ subject: value });
    else if (drop === 'day') this.show({ day: value as Day });
    else this.show({ kind: Number(value) as ModuleKind });
  }

  protected toggle(key: 'free' | 'places'): void {
    this.open.set('');
    this.show({ [key]: !this.filters()[key] });
  }

  /** *Filter zurücksetzen*: the default (free time windows on, nothing else). */
  protected reset(): void {
    this.open.set('');
    this.text.set('');
    this.show(DEFAULT_FILTERS);
  }

  /** *Alle zeigen*: no filter at all, also not the free time windows. */
  protected showAll(): void {
    this.open.set('');
    this.text.set('');
    this.show({ ...DEFAULT_FILTERS, free: false });
  }

  protected async act(c: Card): Promise<void> {
    if (this.busy()) return;
    await this.change(async () => {
      await this.api.enrol(crypto.randomUUID(), c.hit.offering!.id, c.replaces);
      this.removed.set(undefined);
    });
  }

  protected async remove(c: Card): Promise<void> {
    if (this.busy() || !this.canPick()) return;
    await this.change(async () => {
      await this.api.withdraw(crypto.randomUUID(), c.enrolmentId);
      this.removed.set({ id: c.hit.offering!.id, title: c.title });
    });
  }

  /** *Rückgängig*: picks the removed offering again. */
  protected async undo(): Promise<void> {
    const gone = this.removed();
    if (!gone || this.busy() || !this.canPick()) return;
    await this.change(async () => {
      await this.api.enrol(crypto.randomUUID(), gone.id, '');
      this.removed.set(undefined);
    });
  }

  private async change(call: () => Promise<unknown>): Promise<void> {
    this.busy.set(true);
    try {
      await call();
      this.error.set(false);
    } catch {
      this.error.set(true);
    } finally {
      this.busy.set(false);
    }
    await this.load(toRequest(this.filters()));
  }
}
