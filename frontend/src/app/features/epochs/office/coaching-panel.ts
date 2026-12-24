import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { TimeWindow } from '../../../../gen/schulkern/core/v1/settings';
import { CoachingSettings, OwnCoachingWindow } from '../../../../gen/schulkern/epochs/v1/catalog';
import { zurichTime } from '../../../core/format/zurich-time';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { CoachingNotes } from '../../../core/settings/coaching-notes';
import { SaveNote } from '../../../core/settings/save-note';
import { StaleSave } from '../../../core/settings/stale';
import { PALETTE, PALETTE_NAMES } from '../../../core/settings/palette';
import { DAY_LONG, WEEKDAYS } from '../../../core/settings/time-windows';
import { Button } from '../../../ui/button';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { epochsDictionary } from '../epochs.i18n';
import { CoachingApi } from './coaching.api';
import {
  CoachingDraft,
  MAX_OWN,
  WindowRow,
  draftOf,
  isDirty,
  ownValid,
  parseMax,
  switched,
  toSettings,
  windowRows,
  windowsKey,
} from './coaching';

/**
 * The coaching settings of one time grid on the page *Zeitfenster* (board TimeWindows, slice 2F.9c; UJ-17.S90, E74;
 * REQ-CUST-ACAD-054): *Coaching-Termine* on or off, the windows that take offerings in which coaching may lie (*Coaching
 * wählbar*; a fixed block is listed without a choice), the coaching windows beside the grid's (*Eigene Coaching-Fenster*, UJ-17.S150),
 * *Höchstens pro Woche* (1 to 10 or empty), the colour of the cards, *Eltern benachrichtigen*, and the summary line of the saved settings. *Speichern* saves the grid. The settings page loads this component only when the
 * feature epochs is on.
 */
@Component({
  selector: 'sk-coaching-panel',
  imports: [Button, Field, Icon, Input, SaveNote],
  templateUrl: './coaching-panel.html',
  providers: [CoachingApi],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CoachingPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CoachingApi);
  private readonly notes = inject(CoachingNotes);

  /** The grid whose settings are edited and its saved windows. */
  readonly gridId = input.required<string>();
  readonly windows = input<readonly TimeWindow[]>([]);

  protected readonly value = value;
  protected readonly ready = signal(false);
  protected readonly failed = signal(false);
  protected readonly saved = signal<CoachingSettings | undefined>(undefined);
  protected readonly draft = signal<CoachingDraft>(draftOf(undefined));
  protected readonly saving = signal(false);
  protected readonly note = signal('');
  protected readonly error = signal('');
  protected readonly maxError = signal('');
  protected readonly ownError = signal('');
  protected readonly palette = PALETTE;
  protected readonly weekdays = WEEKDAYS;
  protected readonly maxOwn = MAX_OWN;
  /** What stands at the button when nothing was saved. */
  protected readonly unsaved = computed(() => {
    const stale = this.stale.text();
    if (stale) return this.i18n.t(stale);
    return this.maxError() || this.ownError() ? this.i18n.t('settings.error.entry') : this.error();
  });
  protected readonly stale = new StaleSave();
  /** The settings the draft was typed on: a live change replaces `saved`, never this while something is typed. */
  private opened: CoachingSettings | undefined;
  protected readonly dirty = computed(() => isDirty(this.draft(), draftOf(this.saved())));
  protected readonly rows = computed(() => windowRows(this.windows()));
  protected readonly days = computed(() =>
    WEEKDAYS.map((d) => ({ day: d, rows: this.rows().filter((r) => r.weekday === d) })).filter(
      (d) => d.rows.length > 0,
    ),
  );
  protected readonly summary = computed(() => this.summaryOf(this.saved()));
  private key = crypto.randomUUID();
  /** The grid whose settings are on the page: set only after a successful load, so nothing can be saved for another grid. */
  private readonly loadedGrid = signal('');
  protected readonly editable = computed(() => this.loadedGrid() === this.gridId());

  constructor() {
    void this.i18n.register('epochs', epochsDictionary).then(() => this.ready.set(true));
    effect(() => {
      const grid = this.gridId();
      this.api.changes();
      if (!this.ready()) return;
      untracked(() => {
        // Another grid: nothing of the one before stays on the page until the settings of this one arrive.
        if (this.loadedGrid() !== grid) {
          this.loadedGrid.set('');
          this.saved.set(undefined);
          this.open(undefined);
          this.note.set('');
          this.error.set('');
        }
        void this.load(grid);
      });
    });
  }

  private async load(grid: string): Promise<void> {
    try {
      const stored = await this.api.load(grid);
      if (grid !== this.gridId()) return;
      // A change somewhere else replaces the form only while it holds no unsaved change of this window.
      const keep = this.loadedGrid() === grid && this.dirty();
      this.saved.set(stored);
      this.share();
      if (!keep) this.open(stored);
      this.loadedGrid.set(grid);
      this.failed.set(false);
    } catch (error) {
      console.warn('the coaching settings did not load', error);
      this.failed.set(true);
    }
  }

  /** The form shows these settings, and a save is compared with them. */
  private open(stored: CoachingSettings | undefined): void {
    this.opened = stored;
    this.draft.set(draftOf(stored));
    this.maxError.set('');
    this.ownError.set('');
    this.stale.clear();
  }

  /** Drops what was typed and shows the settings as they are now. */
  protected reload(): Promise<void> {
    const grid = this.gridId();
    return this.stale.reload(async () => {
      const stored = await this.api.load(grid);
      if (grid !== this.gridId()) return;
      this.saved.set(stored);
      this.share();
      this.open(stored);
    });
  }

  /** What the rows and the preview of the page show: the saved marks. */
  private share(): void {
    const c = this.saved();
    this.notes.marks.set({
      gridId: this.gridId(),
      enabled: c?.enabled ?? false,
      windowIds: new Set(c?.enabled ? c.windowIds : []),
    });
  }

  /** "Coaching-Termine: 2 Fenster wählbar · höchstens 2 pro Woche · Eltern werden benachrichtigt", or "…: aus". */
  protected summaryOf(c: CoachingSettings | undefined): string {
    if (!c?.enabled) return this.i18n.t('epochs.coaching.summary.off');
    const n = c.windowIds.length + c.ownWindows.length;
    return this.i18n.t('epochs.coaching.summary', {
      windows: n === 0 ? this.i18n.t('epochs.coaching.allTimes') : this.i18n.t(windowsKey(n), { n }),
      max:
        c.maxPerWeek > 0
          ? this.i18n.t('epochs.coaching.maxN', { n: c.maxPerWeek })
          : this.i18n.t('epochs.coaching.noMax'),
      parents: this.i18n.t(c.notifyGuardians ? 'epochs.coaching.parentsTold' : 'epochs.coaching.childOnly'),
    });
  }

  /** Whether the checkbox of an event is ticked. */
  protected checked(event: Event): boolean {
    return (event.target as HTMLInputElement).checked;
  }

  protected dayName(day: number): string {
    return this.i18n.t(DAY_LONG[day]!);
  }

  /** "Zeitfenster 3 · 11:00–12:00" or "Fester Block «Coaching» · 11:00–11:45". */
  protected rowText(r: WindowRow): string {
    const what =
      r.n === null
        ? this.i18n.t('settings.tw.row.block', { label: r.label })
        : this.i18n.t('settings.tw.row.window', { n: r.n });
    return `${what} · ${r.start}–${r.end}`;
  }

  private change(patch: Partial<CoachingDraft>): void {
    if (!this.editable()) return;
    this.draft.update((d) => ({ ...d, ...patch }));
    this.note.set('');
    this.error.set('');
  }

  protected setEnabled(enabled: boolean): void {
    this.change(switched(this.draft(), enabled, draftOf(this.saved())));
    this.maxError.set('');
    this.ownError.set('');
  }

  protected paletteName(n: number): string {
    return this.i18n.t(PALETTE_NAMES[n]!);
  }

  protected setColour(colour: number): void {
    this.change({ colour });
  }

  protected addOwn(): void {
    this.changeOwn([...this.draft().own, { weekday: 1, startsAt: '', endsAt: '' }]);
  }

  protected removeOwn(i: number): void {
    this.changeOwn(this.draft().own.filter((_, x) => x !== i));
  }

  protected patchOwn(i: number, patch: Partial<OwnCoachingWindow>): void {
    this.changeOwn(this.draft().own.map((w, x) => (x === i ? { ...w, ...patch } : w)));
  }

  private changeOwn(own: readonly OwnCoachingWindow[]): void {
    this.change({ own });
    this.ownError.set('');
  }

  protected setNotify(notify: boolean): void {
    this.change({ notify });
  }

  protected setMax(max: string): void {
    this.change({ max });
    this.maxError.set('');
  }

  protected toggle(id: string): void {
    const marks = new Set(this.draft().windowIds);
    if (!marks.delete(id)) marks.add(id);
    this.change({ windowIds: marks });
  }

  protected async save(): Promise<void> {
    if (this.saving() || !this.dirty() || !this.editable()) return;
    const settings = toSettings(this.gridId(), this.draft());
    if (!settings) {
      this.maxError.set(parseMax(this.draft().max) === null ? this.i18n.t('epochs.coaching.max.error') : '');
      this.ownError.set(ownValid(this.draft().own) ? '' : this.i18n.t('epochs.coaching.own.error'));
      return;
    }
    this.saving.set(true);
    this.note.set('');
    this.error.set('');
    this.stale.clear();
    try {
      const { stored, savedAt } = await this.api.save(this.key, settings, this.opened);
      this.saved.set(stored);
      this.open(stored);
      this.share();
      this.key = crypto.randomUUID();
      this.note.set(this.i18n.t('settings.saved', { time: savedAt ? zurichTime(savedAt.toISOString()) : '' }));
    } catch (error) {
      console.warn('saving the coaching settings failed', error);
      this.key = crypto.randomUUID();
      if (this.stale.refused(error)) return;
      const code = error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT ? error.message : '';
      this.error.set(
        this.i18n.t(
          code === 'coaching_fixed_block'
            ? 'epochs.coaching.error.fixed'
            : code === 'max_per_week'
              ? 'epochs.coaching.max.error'
              : 'epochs.coaching.error.failed',
        ),
      );
    } finally {
      this.saving.set(false);
    }
  }
}
