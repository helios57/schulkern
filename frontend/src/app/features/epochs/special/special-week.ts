import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { SpecialOffering, SpecialWeek } from '../../../../gen/schulkern/epochs/v1/special_days';
import specialCss from '../../../../styles/special.css' with { loader: 'file' };
import { longDate } from '../../../core/format/local-date';
import { I18n } from '../../../core/i18n/i18n';
import { cardTexts } from '../../../core/lazy-card';
import { SessionStore } from '../../../core/rpc/session.store';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { loadStyles } from '../../../core/styles';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import {
  STATE,
  daysOf,
  errorText,
  hours,
  iso,
  momentText,
  offeringDays,
  placeText,
  spanText,
  weekday,
} from './special';
import { specialDictionary } from './special.i18n';
import { SpecialDaysApi } from './special-days.api';
import { SpecialChoice } from './special-slot';

/**
 * The special days in a week (issue 562; board SpecialWeek; REQ-CUST-ACAD-113): the switch between the usual week and each released special day of the epoch,
 * and in its place the special timetable by day with the offerings to choose from. A teacher sees the offerings she holds.
 */
@Component({
  selector: 'sk-special-week',
  imports: [Button, Chip, Icon, RouterLink],
  templateUrl: './special-week.html',
  host: { class: 'sk-vstack', '[hidden]': '!ready() || weeks().length === 0' },
  providers: [SpecialDaysApi],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SpecialWeekCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SpecialDaysApi);
  private readonly session = inject(SessionStore);
  protected readonly choice = inject(SpecialChoice);
  protected readonly ready = cardTexts(['special', specialDictionary]);
  readonly epochId = input.required<string>();
  readonly studentId = input('');

  protected readonly weeks = signal<readonly SpecialWeek[]>([]);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly said = signal('');
  private of = '';

  protected readonly shown = computed(() => this.weeks().find((w) => w.id === this.choice.shown()));
  /** A teacher's own week: her offerings lead to their page. */
  protected readonly own = computed(() => this.shown()?.offerings.some((o) => o.canEdit) ?? false);
  protected readonly days = computed(() => {
    const w = this.shown();
    if (!w) return [];
    const mine = w.offerings.filter((o) => this.own() || o.state);
    return daysOf(w.firstDay, w.lastDay)
      .map((day) => ({
        key: iso(day),
        name: longDate(day, this.i18n.locale()),
        weekend: weekday(day) > 5,
        offerings: mine
          .filter((o) => o.fields?.days.some((d) => iso(d) === iso(day)))
          .sort((a, b) => (a.fields?.startsAt ?? '').localeCompare(b.fields?.startsAt ?? '')),
      }))
      .filter((d) => !d.weekend || d.offerings.length > 0);
  });
  protected readonly window = computed(() => {
    const w = this.shown();
    return w
      ? this.i18n.t('special.window', { from: momentText(w.windowOpens), until: momentText(w.windowCloses) })
      : '';
  });
  protected readonly look = (o: SpecialOffering) => STATE[o.state];
  protected readonly span = (w: SpecialWeek) => spanText(w.firstDay, w.lastDay);
  protected readonly when = (o: SpecialOffering) =>
    `${offeringDays(o.fields, this.i18n.locale())} · ${hours(o.fields)}`;
  protected readonly hours = hours;
  protected readonly place = placeText;

  constructor() {
    loadStyles(specialCss).catch((error) => console.warn('the sheet of the special days did not load', error));
    effect(() => {
      this.api.changes();
      this.epochId();
      this.studentId();
      untracked(() => void this.loads.run());
    });
  }

  private readonly loads = new SingleFlight(() => this.read());

  private async read(): Promise<void> {
    const [epochId, studentId] = [this.epochId(), this.studentId()];
    const of = `${epochId}/${studentId}`;
    if (this.of !== of) {
      this.weeks.set([]);
      this.said.set('');
    }
    try {
      const weeks = await this.api.weeks(epochId, studentId);
      if (epochId !== this.epochId() || studentId !== this.studentId()) return;
      this.weeks.set(weeks);
      const today = iso(this.session.me()?.today);
      const now = weeks.find((w) => iso(w.firstDay) <= today && today <= iso(w.lastDay));
      this.choice.today.set(!!now);
      // The first look opens on the special day that holds today; one that is gone leaves the usual week.
      if (this.of !== of) this.choice.shown.set(now?.id ?? '');
      else if (!weeks.some((w) => w.id === this.choice.shown())) this.choice.shown.set('');
      this.of = of;
      this.failed.set(false);
    } catch (error) {
      console.warn('the special days did not load', error);
      this.failed.set(true);
    }
  }

  protected pick(id: string): void {
    this.said.set('');
    this.choice.shown.set(id);
  }

  protected async enrol(o: SpecialOffering, enrolled: boolean): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.said.set('');
    try {
      await this.api.enrol(o.id, this.studentId(), enrolled);
    } catch (error) {
      this.said.set(errorText(this.i18n, error));
    } finally {
      await this.loads.run();
      this.busy.set(false);
    }
  }
}
