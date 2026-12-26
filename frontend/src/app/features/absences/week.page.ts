import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { AbsenceWeekDay, GetAbsenceWeekResponse } from '../../../gen/schulkern/absences/v1/absences';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { I18n } from '../../core/i18n/i18n';
import { KeptChoice } from '../../core/lists/kept-choice';
import { PeopleSearch } from '../../core/lists/people-search';
import { PlaceChoice, PlaceFilter } from '../../core/lists/place-filter';
import { ListSearch } from '../../core/lists/search';
import { numericDate } from '../../core/people/labels';
import { injectLive } from '../../core/rpc/connects';
import { newestOf } from '../../core/rpc/live-api';
import { SessionStore } from '../../core/rpc/session.store';
import { DailyTabs } from '../../core/shell/daily-tabs';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { dayNumber, isoOfDay, plusDays, shortDay } from './absence-text';
import { AbsencesApi } from './absences.api';

const count = (days: readonly Pick<AbsenceWeekDay, 'absent' | 'visits'>[]) =>
  days.reduce((n, d) => n + d.absent.length + d.visits.length, 0);

/**
 * The absences of a week at a glance (board AbsencesWeek; UJ-09.S101): Monday to Friday with who is reported absent when and the announced visits, for the site
 * and the level that she chose last, at first her own. Why somebody is absent stands on the page of the day.
 */
@Component({
  selector: 'sk-absence-week',
  imports: [Button, Chip, DailyTabs, Icon, PeopleSearch, PlaceFilter, RouterLink],
  templateUrl: './week.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AbsenceWeekPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(AbsencesApi);
  private readonly session = inject(SessionStore);
  protected readonly search = new ListSearch();

  /** The Monday that was asked for; undefined for the week of today. */
  private readonly asked = signal<LocalDate | undefined>(undefined);
  protected readonly elsewhere = computed(() => this.asked() !== undefined);
  protected readonly kept = new KeptChoice((c) => this.api.choose(c));
  /** The first answer has said what she chose last. */
  private known = false;
  protected readonly answer = signal<GetAbsenceWeekResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly live = injectLive(this.failed);
  protected readonly head = computed(() => this.answer()?.head);
  /** Every level is offered at every site: the week is empty where nobody is. */
  protected readonly pairs = computed<PlaceChoice[]>(() =>
    (this.head()?.sites ?? []).flatMap((s) =>
      (this.head()?.levels ?? []).map((l) => ({ siteId: s.id, levelId: l.id })),
    ),
  );
  protected readonly title = computed(() => {
    const days = this.answer()?.days ?? [];
    return days.length === 0 ? '' : `${numericDate(days[0]!.day!)} – ${numericDate(days.at(-1)!.day!)}`;
  });
  protected readonly days = computed(() => {
    const today = this.session.me()?.today;
    return (this.answer()?.days ?? []).map((d) => ({
      ...d,
      id: isoOfDay(d.day!),
      title: shortDay(d.day, this.i18n.locale()),
      today: !!today && dayNumber(d.day!) === dayNumber(today),
      absent: this.search.find(d.absent, (a) => [a.name, a.className]),
      visits: this.search.find(d.visits, (v) => [v.name, v.remark]),
    }));
  });
  protected readonly shown = computed(() =>
    count(this.days().map((d) => ({ absent: [...d.absent], visits: [...d.visits] }))),
  );
  protected readonly of = computed(() => count(this.answer()?.days ?? []));
  private readonly loads = newestOf();

  constructor() {
    effect(() => {
      this.api.changes();
      this.asked();
      untracked(() => void this.load());
    });
  }

  protected async load(): Promise<void> {
    const newest = this.loads();
    try {
      const week = await this.api.week(this.asked(), this.known ? this.kept.picked() : undefined);
      if (!newest()) return;
      this.answer.set(week);
      this.failed.set(false);
      if (!this.known) {
        this.known = true;
        this.kept.open(week.head?.scope);
      }
    } catch (error) {
      console.warn('the week of the absences did not load', error);
      if (newest()) this.failed.set(true);
    }
  }

  protected pick(choice: PlaceChoice): void {
    this.known = true;
    void this.kept.pick(choice);
    void this.load();
  }

  protected step(weeks: number): void {
    const monday = this.asked() ?? this.answer()?.monday;
    if (monday) this.asked.set(plusDays(monday, 7 * weeks));
  }
  protected now(): void {
    this.asked.set(undefined);
  }

  /** "08:00–12:00, Schnuppern": when somebody visits, and the remark. */
  protected visit(v: { from: string; until: string; remark: string }): string {
    return [`${v.from}–${v.until}`, v.remark].filter(Boolean).join(', ');
  }

  protected half(a: { morning: boolean; afternoon: boolean }): string {
    if (a.morning && a.afternoon) return this.i18n.t('absences.week.day');
    return this.i18n.t(a.morning ? 'absences.week.am' : 'absences.week.pm');
  }
}
