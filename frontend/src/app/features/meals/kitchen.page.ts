import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  Allergen,
  GetKitchenDayResponse,
  KitchenGuest,
  KitchenGuestKind,
  KitchenTagState,
  KitchenTotal,
} from '../../../gen/schulkern/meals/v1/meals';
import { I18n } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { addDays, menuName, weekdayName, weekdayOf } from './labels';
import { allergenName, allergensText } from './menu-plan';
import { MealsApi } from './meals.api';

/** The kitchen list of a day (board Kitchen; UJ-03.S11): the totals and who eats, live. It shows names, menus,
 * *Personal* or *Gast* and the tags a consent covers, nothing else. */
@Component({
  selector: 'sk-kitchen-page',
  imports: [Button, Chip, Icon],
  templateUrl: './kitchen.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class KitchenPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MealsApi);

  protected readonly data = signal<GetKitchenDayResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  /** The day asked for; undefined for today, which the server knows. */
  private readonly day = signal<LocalDate | undefined>(undefined);
  /** The site the list is limited to; empty for all. */
  protected readonly site = signal('');
  protected readonly sites = computed(() => {
    const sites = this.data()?.sites ?? [];
    return sites.length > 1 ? [{ siteId: '', name: this.i18n.t('meals.kitchen.allSites') }, ...sites] : [];
  });
  private asked = 0;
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
  protected readonly groups = computed(() =>
    this.totals()
      .filter((t) => t.count > 0)
      .map((t) => ({ ...t, guests: (this.data()?.guests ?? []).filter((g: KitchenGuest) => g.menu === t.menu) })),
  );

  constructor() {
    effect(() => {
      this.api.changes();
      const day = this.day();
      const site = this.site();
      untracked(() => void this.load(day, site));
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
      this.data.set(d);
      this.failed.set(false);
    } catch {
      if (n === this.asked) this.failed.set(true);
    }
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
    return g.kind === KitchenGuestKind.KITCHEN_GUEST_KIND_GUEST ? this.i18n.t('meals.kind.guest') : '';
  }

  protected today(): void {
    this.day.set(undefined);
  }

  protected move(by: number): void {
    // From the day asked for last, so quick taps count although the list of the first one is not here yet.
    const day = this.day() ?? this.data()?.day;
    if (day) this.day.set(addDays(day, by));
  }
}
