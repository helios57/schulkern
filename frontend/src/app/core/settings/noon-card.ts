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
 * *Mittag* (UJ-17.S24; REQ-CUST-GOV-024), a card beside the time windows (board TimeWindows): when the morning ends and the afternoon
 * begins, one time for every weekday. A half-day of absence begins or ends there. Lessons that go over it are named.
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
  protected readonly form = new EditState<{ at: string }>();
  protected readonly saved = signal('');
  private opened: SchoolSettings | null = null;

  protected readonly wrong = computed(() => {
    const d = this.form.draft();
    const at = d ? minutesOf(d.at) : 0;
    return !!d && this.form.tried() && (at === null || at < EARLIEST || at > LATEST);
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
    this.form.open({ at: this.settings()?.noon ?? '' });
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    if (this.wrong()) return;
    const sent = this.form.draft()?.at;
    const done = await this.form.run(async (d, keyOf) => {
      const section = { $case: 'noon' as const, noon: d.at };
      const answer = await this.api.save({ idempotencyKey: keyOf(section), section }, this.opened);
      this.saved.set(
        answer.savedAt ? this.i18n.t('settings.saved', { time: zurichTime(answer.savedAt.toISOString()) }) : '',
      );
    });
    if (!done) return;
    if (this.form.draft()?.at === sent) return this.form.close();
    // Another time was typed meanwhile: it stays, for the next save.
    this.opened = this.settings();
  }

  protected reload(): Promise<void> {
    return this.form.stale.reload(async () => {
      await this.api.load();
      this.open();
    });
  }
}
