import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { BackLink } from '../back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { WeekBlock, WeekGrid } from '../../ui/week-grid';
import { zurichTime } from '../format/zurich-time';
import { I18n } from '../i18n/i18n';
import { gradeNames, value } from '../people/labels';
import { CoachingNotes } from './coaching-notes';
import { GridRuleNotes } from './grid-rule-notes';
import { lazyCard } from '../lazy-card';
import { SessionStore } from '../rpc/session.store';
import { NoonCard } from './noon-card';
import { SaveNote } from './save-note';
import { SettingsApi } from './settings.api';
import {
  GridDraft,
  GridRefusal,
  RowProblem,
  WEEKDAYS,
  WindowDraft,
  DAY_LONG,
  DAY_SHORT,
  appended,
  changedWindows,
  copied,
  defaultGridId,
  gridRefusal,
  windowsOfGrid,
  dayRange,
  draftOf,
  invalidDays,
  minutesOf,
  numbers,
  problems,
  signature,
  total,
  windowsOf,
} from './time-windows';

/** The longest label of a fixed block the server takes. */
export const MAX_LABEL = 40;

/**
 * The weekly grid of time windows (board TimeWindows, slice 1B.2; UJ-17.S24, E10): per weekday the
 * windows with start and end, new ones marked *Neu*; a fixed block (Coaching) has a label instead of a
 * number and takes no offerings. A day can be copied onto others. The week preview follows every edit.
 * *Speichern* saves the whole grid at once, *Änderungen verwerfen* restores the saved one; a day with
 * a row to correct saves nothing. Slice 2A.8 (UJ-17.E13): each window says how many offerings take it;
 * one in use is not removed, its bin says why and leads to the offerings of that day; its start and
 * end stay editable.
 */
@Component({
  selector: 'sk-time-windows-page',
  imports: [NoonCard, SaveNote, NgComponentOutlet, RouterLink, Button, Chip, Field, Icon, Input, WeekGrid, BackLink],
  templateUrl: './time-windows.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TimeWindowsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SettingsApi);
  private readonly session = inject(SessionStore);
  /** The kinds (*Arten*) of the grid, a part of the feature epochs: loaded only when it is on (slice 2D.11; ADR-24). */
  protected readonly kindsPanel = lazyCard(
    async () => (await import('../../features/epochs/office/kinds-panel')).KindsPanel,
    () => this.session.features().includes('epochs'),
  );
  /** *Auch sichtbar für* of the grid, also a part of the feature epochs (slice 2D.17). */
  protected readonly rulesPanel = lazyCard(
    async () => (await import('../../features/epochs/office/grid-rules-panel')).GridRulesPanel,
    () => this.session.features().includes('epochs'),
  );
  private readonly ruleNotes = inject(GridRuleNotes);
  /** The coaching settings of the grid, also a part of the feature epochs (slice 2F.9c). */
  protected readonly coachingPanel = lazyCard(
    async () => (await import('../../features/epochs/office/coaching-panel')).CoachingPanel,
    () => this.session.features().includes('epochs'),
  );
  private readonly coachingNotes = inject(CoachingNotes);

  protected readonly value = value;
  protected readonly weekdays = WEEKDAYS;
  protected readonly maxLabel = MAX_LABEL;

  protected readonly settings = this.api.settings;
  protected readonly failed = signal(false);
  /** The grid the draft started from (the saved one) and the draft. */
  private readonly base = signal<GridDraft>({});
  protected readonly draft = signal<GridDraft>({});
  protected readonly day = signal(1);
  protected readonly copyTo = signal<ReadonlySet<number>>(new Set());
  protected readonly copyNote = signal('');
  protected readonly saveNote = signal('');
  /** "Gespeichert um 10:04" after a new grid was saved. */
  protected readonly gridNote = signal('');
  protected readonly saveError = signal('');
  /** Somebody else changed the windows of this grid meanwhile: the draft stays until *Neuen Stand laden*. */
  protected readonly stale = signal(false);
  protected readonly saving = signal(false);
  /** The window in use whose bin was clicked: it stays, and the row says why (slice 2A.8, UJ-17.E13). */
  protected readonly blocked = signal<number | null>(null);
  /** The reason for a new time of a windows in use, and whether *Trotzdem ändern* was clicked without one (slice 2C.4). */
  protected readonly reason = signal('');
  protected readonly reasonMissing = signal(false);
  private key = crypto.randomUUID();
  private opened: SchoolSettings | null = null;

  /** The grid being edited (its id; the default grid until another is chosen; slice 2D.10). */
  protected readonly gridId = signal('');
  protected readonly grids = computed(() => this.settings()?.timeGrids ?? []);
  /** The switcher, the scope line and the reached classes show from two grids on. */
  protected readonly multiple = computed(() => this.grids().length > 1);
  protected readonly grid = computed(() => this.grids().find((g) => g.id === this.gridId()) ?? null);
  protected readonly levels = computed(() => this.settings()?.levels ?? []);
  protected readonly sites = computed(() => this.settings()?.sites ?? []);
  protected readonly scope = computed(() => {
    const g = this.grid();
    if (!g) return '';
    const site = this.sites().find((x) => x.id === g.siteId)?.name;
    const level = this.levels().find((x) => x.id === g.levelId)?.name;
    const base = this.i18n.t('settings.tw.grid.scope', {
      site: site ?? this.i18n.t('settings.tw.grid.allSites'),
      level: level ?? this.i18n.t('settings.tw.grid.allLevels'),
    });
    // The grades that also see the grid (slice 2D.17): "Spielhausen · Oberstufe · auch 4. Klasse".
    const noted = this.ruleNotes.rules();
    if (g.isDefault || noted.gridId !== g.id || noted.grades.length === 0) return base;
    return `${base} · ${this.i18n.t('settings.tw.grid.also', { grades: gradeNames(this.i18n, noted.grades).join(', ') })}`;
  });
  /** What the panel of *Auch sichtbar für* needs of the grid. */
  protected readonly rulesInputs = computed(() => ({
    gridId: this.gridId(),
    gridSite: this.grid()?.siteId ?? '',
    isDefault: this.grid()?.isDefault ?? false,
    sites: this.sites(),
  }));
  /** What the panel of the coaching settings needs of the grid: its saved windows. */
  protected readonly coachingInputs = computed(() => {
    const s = this.settings();
    return { gridId: this.gridId(), windows: s ? windowsOfGrid(s, this.gridId()) : [] };
  });
  /** Whether a window carries the mark *Coaching wählbar* of the saved settings of this grid. */
  protected marked(w: WindowDraft): boolean {
    const m = this.coachingNotes.marks();
    return m.enabled && m.gridId === this.gridId() && w.id !== '' && m.windowIds.has(w.id);
  }
  protected readonly reached = computed(() => {
    const classes = this.grid()?.classes ?? [];
    return this.i18n.t('settings.tw.grid.classes', {
      classes: classes.length ? classes.join(', ') : this.i18n.t('settings.tw.grid.none'),
    });
  });
  /** The form for a new grid. */
  protected readonly formOpen = signal(false);
  protected readonly gName = signal('');
  protected readonly gSite = signal('');
  protected readonly gLevel = signal('');
  protected readonly gridSaving = signal(false);
  protected readonly gridRefused = signal<GridRefusal | null>(null);
  /** Why the new grid was not saved when no field of its form is the reason. */
  protected readonly gridFailed = signal('');
  /** What stands at the button of the form of a new grid. */
  protected readonly gridProblem = computed(() => {
    if (!this.formOpen()) return '';
    return this.gridRefused() ? this.i18n.t('settings.error.entry') : this.gridFailed();
  });
  protected readonly removeError = signal('');
  private gridKey = crypto.randomUUID();
  protected readonly nameError = computed(() => {
    const r = this.gridRefused();
    if (r?.kind === 'duplicate') return this.i18n.t('settings.tw.grid.error.duplicate', { name: r.name });
    return r?.kind === 'name' ? this.i18n.t('settings.tw.grid.error.name') : '';
  });
  protected readonly levelError = computed(() => {
    const r = this.gridRefused();
    if (r?.kind !== 'overlap') return '';
    const site = this.sites().find((x) => x.id === this.gSite())?.name;
    const level = this.gLevel() !== '';
    const key = site
      ? level
        ? 'settings.tw.grid.error.overlapSiteLevel'
        : 'settings.tw.grid.error.overlapSite'
      : level
        ? 'settings.tw.grid.error.overlapLevel'
        : 'settings.tw.grid.error.overlapAll';
    return this.i18n.t(key, { site: site ?? '', name: r.name });
  });
  protected readonly scopeError = computed(() => {
    const k = this.gridRefused()?.kind;
    return k === 'scope' || k === 'unknown' || k === 'default' ? this.i18n.t('settings.tw.grid.error.scope') : '';
  });

  protected readonly dirty = computed(() => signature(this.draft()) !== signature(this.base()));
  protected readonly total = computed(() => total(this.draft()));
  /** The windows in use whose time the draft changes: the banner lists them (UJ-17.S27). */
  protected readonly inUse = computed(() => changedWindows(this.base(), this.draft()));
  protected readonly changedKeys = computed(() => new Set(this.inUse().map((c) => c.key)));
  protected readonly inUseTitle = computed(() =>
    this.inUse().length === 1
      ? this.i18n.t('settings.tw.inuse.one')
      : this.i18n.t('settings.tw.inuse.many', { n: this.inUse().length }),
  );
  protected readonly inUseRows = computed(() =>
    this.inUse().map((c) => ({
      change: this.i18n.t('settings.tw.inuse.change', { day: this.dayLong(c.day), n: c.n, old: c.old, new: c.now }),
      uses: this.i18n.t(c.enrolments === 1 ? 'settings.tw.inuse.usesOne' : 'settings.tw.inuse.uses', {
        uses: this.i18n.t(c.uses === 1 ? 'settings.tw.usedOne' : 'settings.tw.used', { n: c.uses }),
        n: c.enrolments,
      }),
    })),
  );
  protected readonly rows = computed(() => {
    const list = this.draft()[this.day()] ?? [];
    const nums = numbers(list);
    const found = problems(list);
    return list.map((w, i) => ({ w, n: nums[i] ?? null, problem: found[i] ?? null }));
  });
  protected readonly dayTitle = computed(() => this.i18n.t(DAY_LONG[this.day()]!));
  protected readonly daySummary = computed(() => this.summary(this.day()));
  protected readonly dayNames = computed(() => WEEKDAYS.map((d) => this.i18n.t(DAY_SHORT[d]!)));
  protected readonly blocks = computed<WeekBlock[]>(() => {
    const out: WeekBlock[] = [];
    for (const d of WEEKDAYS) {
      for (const w of this.draft()[d] ?? []) {
        const start = minutesOf(w.start);
        const end = minutesOf(w.end);
        if (start === null || end === null || end <= start) continue;
        out.push({
          column: d - 1,
          start,
          end,
          label: w.fixed ? w.label.trim() : this.marked(w) ? this.i18n.t('settings.tw.coaching.mark') : '',
          tone: w.fixed ? 'fixed' : !w.id ? 'added' : d === this.day() ? 'selected' : 'neutral',
        });
      }
    }
    return out;
  });
  protected readonly previewLabel = computed(() =>
    this.i18n.t('settings.tw.preview.alt', {
      days: WEEKDAYS.map((d) => `${this.i18n.t(DAY_LONG[d]!)}: ${this.summary(d)}`).join('. '),
    }),
  );

  constructor() {
    this.api.load().catch((error: unknown) => {
      console.warn('the settings did not load', error);
      this.failed.set(true);
    });
    // The saved grid, also a live change of another admin, replaces a draft without changes.
    effect(() => {
      const s = this.settings();
      if (!s) return;
      untracked(() => {
        if (this.dirty() && this.opened) return;
        this.reset();
      });
    });
  }

  private reset(): void {
    const s = this.settings();
    if (!s) return;
    this.stale.set(false);
    if (!s.timeGrids.some((g) => g.id === this.gridId())) this.gridId.set(defaultGridId(s.timeGrids));
    const grid = draftOf(windowsOfGrid(s, this.gridId()), this.draft());
    this.base.set(grid);
    this.draft.set(grid);
    this.opened = s;
    this.key = crypto.randomUUID();
    this.reason.set('');
    this.reasonMissing.set(false);
    // The live change of a save can come after a click on a bin: its message stays while the window is in use.
    const blocked = (grid[this.day()] ?? []).find((w) => w.key === this.blocked());
    if (!blocked?.inUse) this.blocked.set(null);
  }

  private summary(day: number): string {
    const list = this.draft()[day] ?? [];
    const range = dayRange(list);
    return range
      ? this.i18n.t('settings.tw.day.summary', { n: list.length, first: range.first, last: range.last })
      : this.i18n.t('settings.tw.day.count', { n: list.length });
  }

  /** Another grid: unsaved changes of this one are dropped (the page keeps one draft). */
  protected chooseGrid(id: string): void {
    if (id === this.gridId()) return;
    this.gridId.set(id);
    this.gridNote.set('');
    this.reset();
    this.day.set(1);
    this.pick(1);
    this.saveError.set('');
    this.removeError.set('');
    this.saveNote.set('');
  }

  protected openForm(): void {
    this.gridNote.set('');
    this.gridFailed.set('');
    this.formOpen.set(true);
    this.gName.set('');
    this.gSite.set('');
    this.gLevel.set('');
    this.gridRefused.set(null);
    this.gridKey = crypto.randomUUID();
  }

  protected closeForm(): void {
    this.gridFailed.set('');
    this.formOpen.set(false);
    this.gridRefused.set(null);
  }

  protected async saveGrid(): Promise<void> {
    if (this.gridSaving()) return;
    this.gridRefused.set(null);
    this.gridFailed.set('');
    this.removeError.set('');
    const name = this.gName().trim();
    if (!name) {
      this.gridRefused.set({ kind: 'name' });
      return;
    }
    this.gridSaving.set(true);
    try {
      const answer = await this.api.saveTimeGrid({
        idempotencyKey: this.gridKey,
        gridId: '',
        name,
        siteId: this.gSite(),
        levelId: this.gLevel(),
      });
      this.formOpen.set(false);
      this.gridNote.set(
        this.i18n.t('settings.saved', { time: answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '' }),
      );
      this.gridId.set(answer.gridId);
      this.reset();
      this.pick(1);
      this.saveNote.set('');
      this.saveError.set('');
    } catch (error) {
      console.warn('saving the time grid failed', error);
      const refusal =
        error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT ? gridRefusal(error.message) : null;
      this.gridRefused.set(refusal);
      if (!refusal) {
        this.gridFailed.set(this.i18n.t(isAborted(error) ? 'settings.error.busy' : 'settings.error.save'));
        this.gridKey = crypto.randomUUID();
      }
    } finally {
      this.gridSaving.set(false);
    }
  }

  protected async removeGrid(): Promise<void> {
    const g = this.grid();
    if (!g || g.isDefault || this.saving()) return;
    this.gridNote.set('');
    this.removeError.set('');
    try {
      await this.api.deleteTimeGrid(g.id);
      this.gridId.set(defaultGridId(this.grids()));
      this.reset();
      this.pick(1);
      this.saveNote.set('');
    } catch (error) {
      console.warn('removing the time grid failed', error);
      const refusal =
        error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION ? gridRefusal(error.message) : null;
      if (refusal?.kind === 'inUse') {
        this.removeError.set(
          this.i18n.t(refusal.n === 1 ? 'settings.tw.grid.error.inUseOne' : 'settings.tw.grid.error.inUse', {
            name: g.name,
            n: refusal.n,
          }),
        );
      } else if (someoneElse(error)) {
        this.removeError.set(this.i18n.t('settings.error.someoneElse'));
      } else if (isAborted(error)) {
        await this.api.load().catch(() => undefined);
        this.removeError.set(this.i18n.t('settings.error.busy'));
      } else {
        this.removeError.set(this.i18n.t('settings.error.save'));
      }
    }
  }

  protected dayLong(day: number): string {
    return this.i18n.t(DAY_LONG[day]!);
  }

  protected dayShort(day: number): string {
    return this.i18n.t(DAY_SHORT[day]!);
  }

  protected pick(day: number): void {
    this.day.set(day);
    this.blocked.set(null);
    this.copyTo.set(new Set());
    this.copyNote.set('');
  }

  private edit(change: (list: readonly WindowDraft[]) => readonly WindowDraft[]): void {
    const day = this.day();
    this.draft.update((g) => ({ ...g, [day]: change(g[day] ?? []) }));
    this.copyNote.set('');
    this.saveNote.set('');
    this.blocked.set(null);
  }

  protected set(key: number, patch: Partial<WindowDraft>): void {
    this.edit((list) => list.map((w) => (w.key === key ? { ...w, ...patch } : w)));
  }

  protected add(fixed: boolean): void {
    this.edit((list) => [...list, appended(list, fixed)]);
  }

  /** The bin: an unused window goes at once; one in use stays (integrity) and its row says why. */
  protected remove(key: number): void {
    if ((this.draft()[this.day()] ?? []).some((w) => w.key === key && w.inUse)) {
      this.blocked.set(key);
      return;
    }
    this.edit((list) => list.filter((w) => w.key !== key));
  }

  /** "3 Angebote", "1 Angebot", "Noch nicht genutzt" or the fixed block's line. */
  protected useText(w: WindowDraft, n: number | null): string {
    const uses = w.uses ?? 0;
    if (w.inUse) return uses === 1 ? this.i18n.t('settings.tw.usedOne') : this.i18n.t('settings.tw.used', { n: uses });
    return this.i18n.t(n === null ? 'settings.tw.fixedUse' : 'settings.tw.unused');
  }

  /** "Zeitfenster 4 wird von 3 Angeboten genutzt." */
  protected blockedText(w: WindowDraft, n: number | null): string {
    const uses = w.uses ?? 0;
    const what = this.rowLabel(n, w);
    return uses === 1
      ? this.i18n.t('settings.tw.blockedOne', { what })
      : this.i18n.t('settings.tw.blocked', { what, n: uses });
  }

  protected toggleCopy(day: number): void {
    this.copyTo.update((set) => {
      const next = new Set(set);
      if (next.has(day)) next.delete(day);
      else next.add(day);
      return next;
    });
    this.copyNote.set('');
  }

  protected copy(): void {
    const targets = WEEKDAYS.filter((d) => d !== this.day() && this.copyTo().has(d));
    if (!targets.length) {
      this.copyNote.set(this.i18n.t('settings.tw.copy.none'));
      return;
    }
    this.draft.update((g) => copied(g, this.day(), targets));
    this.copyTo.set(new Set());
    this.copyNote.set(
      this.i18n.t('settings.tw.copy.done', {
        from: this.dayLong(this.day()),
        to: targets.map((d) => this.dayLong(d)).join(', '),
      }),
    );
  }

  protected problemText(problem: RowProblem): string {
    switch (problem.kind) {
      case 'order':
        return this.i18n.t('settings.tw.error.order');
      case 'label':
        return this.i18n.t('settings.tw.error.label');
      case 'overlapWindow':
        return this.i18n.t('settings.tw.error.overlap', { n: problem.n });
      case 'overlapBlock':
        return this.i18n.t('settings.tw.error.overlapBlock', { label: problem.label });
    }
  }

  protected rowLabel(n: number | null, w: WindowDraft): string {
    return n === null
      ? this.i18n.t('settings.tw.row.block', { label: w.label.trim() || this.i18n.t('settings.tw.row.blockNew') })
      : this.i18n.t('settings.tw.row.window', { n });
  }

  /** Back to the saved grid as the page knows it now, also after a refused save. */
  protected discard(): void {
    this.reset();
    this.copyTo.set(new Set());
    this.copyNote.set('');
    this.saveError.set('');
    this.saveNote.set(this.i18n.t('settings.tw.discarded'));
  }

  /** Drops the draft and shows the saved grid as it is now; without an answer the draft stays. */
  protected async reload(): Promise<void> {
    try {
      await this.api.load();
    } catch (error) {
      console.warn('the new settings did not load', error);
      this.saveError.set(this.i18n.t('settings.error.reload'));
      return;
    }
    this.reset();
    this.saveError.set('');
  }

  protected async save(): Promise<void> {
    this.saveNote.set('');
    this.saveError.set('');
    this.stale.set(false);
    const bad = invalidDays(this.draft());
    if (bad.length) {
      this.saveError.set(this.i18n.t('settings.tw.error.days', { days: bad.map((d) => this.dayShort(d)).join(', ') }));
      return;
    }
    const why = this.inUse().length > 0 ? this.reason().trim() : '';
    if (this.inUse().length > 0 && !why) {
      this.reasonMissing.set(true);
      return;
    }
    if (this.saving()) return;
    this.saving.set(true);
    try {
      const answer = await this.api.saveTimeWindows(
        {
          idempotencyKey: this.key,
          timeWindows: windowsOf(this.draft(), this.gridId()),
          gridId: this.gridId(),
          overrideReason: why,
        },
        this.opened,
      );
      if (answer.warnings.length > 0) {
        // Another admin made a window in use meanwhile: the draft stays until she loads the new state; the page reads it
        // now, so *Änderungen verwerfen* shows which windows are in use.
        await this.api.load().catch(() => undefined);
        this.stale.set(true);
        this.saveError.set(this.i18n.t('settings.error.stale'));
        return;
      }
      const time = answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '';
      this.reset();
      this.saveNote.set(this.i18n.t(why ? 'settings.tw.savedWhy' : 'settings.tw.saved', { time }));
    } catch (error) {
      console.warn('saving the time windows failed', error);
      if (isAborted(error)) {
        // Someone changed the windows of this grid meanwhile: the draft stays until she loads the new state.
        this.stale.set(true);
        this.saveError.set(this.i18n.t('settings.error.stale'));
      } else if (someoneElse(error)) {
        this.saveError.set(this.i18n.t('settings.error.someoneElse'));
      } else if (
        error instanceof GrpcError &&
        error.code === GrpcStatus.INVALID_ARGUMENT &&
        error.message.startsWith('time_windows:')
      ) {
        const days = error.message
          .slice('time_windows:'.length)
          .split(',')
          .map((d) => this.dayShort(Number(d)));
        this.saveError.set(this.i18n.t('settings.tw.error.days', { days: days.join(', ') }));
      } else {
        this.saveError.set(this.i18n.t('settings.error.save'));
      }
    } finally {
      this.saving.set(false);
    }
  }
}

/** Somebody else of the office has to do it (REQ-CUST-SAFE-012). */
function someoneElse(error: unknown): boolean {
  return error instanceof GrpcError && error.message === 'someone_else';
}

/** The settings changed under the save, also after it was sent once more. */
function isAborted(error: unknown): boolean {
  return error instanceof GrpcError && error.code === GrpcStatus.ABORTED;
}
