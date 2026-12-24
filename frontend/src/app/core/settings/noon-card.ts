import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { zurichTime } from '../format/zurich-time';
import { I18n } from '../i18n/i18n';
import { value } from '../people/labels';
import { EditState } from './edit-state';
import { SaveNote } from './save-note';
import { SettingsApi } from './settings.api';
import { DAY_SHORT, minutesOf } from './time-windows';

/** From when to when the server takes the time. */
const EARLIEST = 9 * 60;
const LATEST = 16 * 60;

/** The midday the form offers to a school that has none. */
const DEFAULT_MIDDAY = ['12:00', '13:30'] as const;

/** The card's form: noon, whether the school has a midday, and its times. */
export interface PartsDraft {
  at: string;
  has: boolean;
  from: string;
  until: string;
  begins: string;
  ends: string;
  overlap: string;
}

/** The longest *Übergang*, in minutes. */
const MAX_OVERLAP = 60;

/** What the server would refuse: noon outside its hours, a midday without two times in order, or one that leaves out noon, a day that does not hold its midday. */
export function partsFaults(d: PartsDraft): {
  at: boolean;
  midday: '' | 'settings.midday.error' | 'settings.midday.noon';
  day: boolean;
  overlap: boolean;
} {
  const at = minutesOf(d.at);
  const wrongAt = at === null || at < EARLIEST || at > LATEST;
  const [from, until] = d.has ? [minutesOf(d.from), minutesOf(d.until)] : [at, at];
  const [begins, ends] = [minutesOf(d.begins), minutesOf(d.ends)];
  const wrongMidday = d.has && (from === null || until === null || from >= until);
  return {
    at: wrongAt,
    midday: wrongMidday
      ? 'settings.midday.error'
      : d.has && !wrongAt && (at < from! || at > until!)
        ? 'settings.midday.noon'
        : '',
    day: begins === null || ends === null || (!wrongAt && !wrongMidday && (begins >= from! || ends <= until!)),
    overlap: !/^\d{1,2}$/.test(d.overlap.trim()) || Number(d.overlap) > MAX_OVERLAP,
  };
}

/** The windows that begin before the time and end after it, by grid: "Standardraster: Mo 11:20–12:10". */
export function crossing(s: SchoolSettings, noon: string, day: (weekday: number) => string): string[] {
  const at = minutesOf(noon);
  if (at === null) return [];
  const grids = new Map(s.timeGrids.map((g) => [g.id, g.name]));
  const lines = new Map<string, string[]>();
  for (const w of s.timeWindows) {
    const start = minutesOf(w.startsAt);
    const end = minutesOf(w.endsAt);
    if (start === null || end === null || start >= at || end <= at) continue;
    const name = s.timeGrids.length > 1 ? (grids.get(w.gridId) ?? '') : '';
    lines.set(name, [...(lines.get(name) ?? []), `${day(w.weekday)} ${w.startsAt}–${w.endsAt}`]);
  }
  return [...lines].map(([name, list]) => (name ? `${name}: ${list.join(', ')}` : list.join(', ')));
}

/**
 * *Mittag* (UJ-17.S24, UJ-03.S86; REQ-CUST-GOV-024, REQ-CUST-GOV-054), a card beside the time windows (board TimeWindows), one time for every
 * weekday: when the morning ends and the afternoon begins, where a half-day of absence begins or ends, and from when to when the midday lasts, or
 * that the school has none. Lessons that go over noon are named.
 */
@Component({
  selector: 'sk-noon-card',
  imports: [Button, Field, Icon, Input, SaveNote],
  templateUrl: './noon-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NoonCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SettingsApi);
  protected readonly value = value;
  protected readonly settings = this.api.settings;
  protected readonly form = new EditState<PartsDraft>();
  protected readonly saved = signal('');
  private opened: SchoolSettings | null = null;

  /** What is wrong with the entry, after the first try to save it. */
  private readonly faults = computed(() => {
    const d = this.form.draft();
    return d && this.form.tried() ? partsFaults(d) : { at: false, midday: '' as const, day: false, overlap: false };
  });
  protected readonly wrongAt = computed(() => this.faults().at);
  protected readonly wrongMidday = computed(() => {
    const fault = this.faults().midday;
    return fault ? this.i18n.t(fault) : '';
  });
  protected readonly wrongDay = computed(() => this.faults().day);
  protected readonly wrongOverlap = computed(() => this.faults().overlap);
  protected readonly wrong = computed(
    () => this.wrongAt() || !!this.wrongMidday() || this.wrongDay() || this.wrongOverlap(),
  );
  /** "11:45–13:30" as saved; empty in a school without a midday. */
  protected readonly midday = computed(() => {
    const p = this.settings()?.dayParts;
    return p?.middayFrom ? `${p.middayFrom}–${p.middayUntil}` : '';
  });
  /** "07:30–16:00, Übergang 30 Minuten" as saved. */
  protected readonly day = computed(() => {
    const p = this.settings()?.dayParts;
    return p
      ? this.i18n.t('settings.schoolDay.value', { from: p.dayFrom, until: p.dayUntil, n: p.overlapMinutes })
      : '';
  });
  /** The lessons over the time as typed, else as saved. */
  protected readonly over = computed(() => {
    const s = this.settings();
    if (!s) return [];
    return crossing(s, this.form.draft()?.at ?? s.noon, (d) => this.i18n.t(DAY_SHORT[d]!));
  });
  protected readonly note = computed(() => {
    const stale = this.form.stale.text();
    if (stale) return this.i18n.t(stale);
    if (this.wrong()) return this.i18n.t('settings.error.entry');
    return this.form.refusal() ? this.i18n.t('settings.error.save') : '';
  });

  protected open(): void {
    this.opened = this.settings();
    this.saved.set('');
    const p = this.opened?.dayParts;
    this.form.open({
      at: p?.noon ?? '',
      has: !!p?.middayFrom,
      from: p?.middayFrom || DEFAULT_MIDDAY[0],
      until: p?.middayUntil || DEFAULT_MIDDAY[1],
      begins: p?.dayFrom ?? '',
      ends: p?.dayUntil ?? '',
      overlap: String(p?.overlapMinutes ?? 0),
    });
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    if (this.wrong()) return;
    const sent = JSON.stringify(this.form.draft());
    const done = await this.form.run(async (d, keyOf) => {
      const dayParts = {
        noon: d.at,
        middayFrom: d.has ? d.from : '',
        middayUntil: d.has ? d.until : '',
        dayFrom: d.begins,
        dayUntil: d.ends,
        overlapMinutes: Number(d.overlap),
      };
      const section = { $case: 'dayParts' as const, dayParts };
      const answer = await this.api.save({ idempotencyKey: keyOf(section), section }, this.opened);
      this.saved.set(
        answer.savedAt ? this.i18n.t('settings.saved', { time: zurichTime(answer.savedAt.toISOString()) }) : '',
      );
    });
    if (!done) return;
    if (JSON.stringify(this.form.draft()) === sent) return this.form.close();
    // Something else was typed meanwhile: it stays, for the next save.
    this.opened = this.settings();
  }

  protected reload(): Promise<void> {
    return this.form.stale.reload(async () => {
      await this.api.load();
      this.open();
    });
  }
}
