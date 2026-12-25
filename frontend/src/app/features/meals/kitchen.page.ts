import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  Allergen,
  GetKitchenDayResponse,
  KitchenGuest,
  KitchenGuestKind,
  KitchenTagState,
  KitchenTotal,
} from '../../../gen/schulkern/meals/v1/meals';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { I18n } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { injectLive } from '../../core/rpc/connects';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { KeptLists } from './kept-lists';
import { addDays, menuName, weekdayName, weekdayOf } from './labels';
import { allergenName, allergensText } from './menu-plan';
import { MealsApi } from './meals.api';

/** The kitchen list of a day (board Kitchen; UJ-03.S11): the totals and who eats, live. It shows names, menus,
 * *Personal* or *Gast* and the tags a consent covers, nothing else. */
@Component({
  selector: 'sk-kitchen-page',
  imports: [Button, Chip, Icon, PeopleSearch],
  templateUrl: './kitchen.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class KitchenPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MealsApi);

  protected readonly data = signal<GetKitchenDayResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly live = injectLive(this.failed);
  /** The day asked for; undefined for today, which the server knows. */
  private readonly day = signal<LocalDate | undefined>(undefined);
  /** The site the list is limited to; empty for all. */
  protected readonly site = signal('');
  protected readonly sites = computed(() => {
    const sites = this.data()?.sites ?? [];
    return sites.length > 1 ? [{ siteId: '', name: this.i18n.t('meals.kitchen.allSites') }, ...sites] : [];
  });
  protected readonly connected = inject(SessionStore).connected;
  private readonly lists = inject(KeptLists);
  /** When the list on the screen was read; it stands there while there is no connection. */
  protected readonly asOf = signal('');
  /** The list she asked for was never read on this device, and there is no connection. */
  protected readonly notKept = signal(false);
  /** What the list on the screen was asked with. */
  private shown: { day: LocalDate | undefined; site: string } = { day: undefined, site: '' };
  private asked = 0;
  private readonly tapped = signal(0);
  /** Today as the server said it last. */
  private current = '';

  protected readonly heading = computed(() => {
    const day = this.data()?.day;
    return day ? `${weekdayName(this.i18n, weekdayOf(day))}, ${numericDate(day)}` : '';
  });
  protected readonly totals = computed(() =>
    (this.data()?.totals ?? []).map((t) => ({ ...t, name: menuName(this.i18n, t.menu) })),
  );
  protected readonly total = computed(() => this.totals().reduce((sum, t) => sum + t.count, 0));
  /** The numbers to cook stay whole, whatever is searched for (REQ-CUST-GOV-078). */
  protected readonly search = new ListSearch();
  protected readonly found = computed(() => this.search.find(this.data()?.guests ?? [], (g) => [g.name]));
  protected readonly groups = computed(() =>
    this.totals()
      .filter((t) => t.count > 0)
      .map((t) => ({ ...t, guests: this.found().filter((g: KitchenGuest) => g.menu === t.menu) }))
      .filter((t) => t.guests.length > 0 || !this.search.on()),
  );

  constructor() {
    this.lists.open = true;
    inject(DestroyRef).onDestroy(() => (this.lists.open = false));
    effect(() => {
      this.api.changes();
      // Asked again when the connection is back; while it is gone the lists on the device stand in.
      const connected = this.connected();
      const day = this.day();
      const site = this.site();
      this.tapped();
      untracked(() => void (connected ? this.load(day, site) : this.loadKept(day, site)));
    });
    // Midnight without a connection: the list of the day before is no list any more.
    effect(() => {
      if (this.connected() || !this.asOf() || this.lists.held()) return;
      untracked(() => this.data.set(undefined));
      this.notKept.set(true);
    });
  }

  private async load(day: LocalDate | undefined, site: string): Promise<void> {
    const n = ++this.asked;
    try {
      const d = await this.api.kitchen(day, site);
      if (n !== this.asked) return;
      const before = this.current;
      this.current = numericDate(d.currentDay);
      if (day && before && before !== this.current) {
        // A new day: a list that was left on another one goes back to today.
        this.day.set(undefined);
        return;
      }
      this.show(d, day, site);
      this.failed.set(false);
      this.notKept.set(false);
      const at = await this.lists.keep(d, site);
      if (n === this.asked) this.asOf.set(at);
    } catch {
      // Without a connection the page says that, and asks again when it is back.
      if (n === this.asked && this.connected()) this.failed.set(true);
    }
  }

  /** The list as it was read last; one that was never read leaves the one on the screen. */
  private async loadKept(day: LocalDate | undefined, site: string): Promise<void> {
    const n = ++this.asked;
    const kept = await this.lists.find(day, site);
    if (n !== this.asked) return;
    if (kept) {
      this.show(kept.list, day, site);
      this.asOf.set(kept.at);
      return;
    }
    this.notKept.set(true);
    if (!this.data()) return;
    this.day.set(this.shown.day);
    this.site.set(this.shown.site);
  }

  private show(list: GetKitchenDayResponse, day: LocalDate | undefined, site: string): void {
    this.data.set(list);
    this.shown = { day, site };
  }

  protected readonly states = KitchenTagState;

  protected contents(t: KitchenTotal): string {
    return allergensText(this.i18n, t);
  }

  protected tag(a: Allergen): string {
    return allergenName(this.i18n, a);
  }

  /** *Personal* or *Gast*; empty for a pupil. */
  protected kind(g: KitchenGuest): string {
    if (g.kind === KitchenGuestKind.KITCHEN_GUEST_KIND_STAFF) return this.i18n.t('meals.kind.staff');
    if (g.kind === KitchenGuestKind.KITCHEN_GUEST_KIND_VISITOR) return this.i18n.t('meals.kind.visit');
    return g.kind === KitchenGuestKind.KITCHEN_GUEST_KIND_GUEST ? this.i18n.t('meals.kind.guest') : '';
  }

  protected choose(site: string): void {
    this.notKept.set(false);
    this.site.set(site);
  }

  protected today(): void {
    this.notKept.set(false);
    this.day.set(undefined);
    // Also when it stands on today already: without a connection the page says again that there is no list.
    this.tapped.update((n) => n + 1);
  }

  protected move(by: number): void {
    this.notKept.set(false);
    // From the day asked for last, so quick taps count although the list of the first one is not here yet.
    const day = this.day() ?? this.data()?.day;
    if (day) this.day.set(addDays(day, by));
  }
}
