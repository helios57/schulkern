import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { LevelBand, LevelBands } from '../../../../gen/schulkern/epochs/v1/catalog';
import { zurichTime } from '../../../core/format/zurich-time';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { BandDraft, bandDrafts, checkBands, formatWs } from '../../../core/settings/bands';
import { SaveNote } from '../../../core/settings/save-note';
import { StaleSave } from '../../../core/settings/stale';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { epochsDictionary } from '../epochs.i18n';
import { lowest, rangesText } from './level-bands';
import { LevelBandsApi } from './level-bands.api';
import { ExcludedModulesPanel } from './excluded-modules';
import { EvaluationApi } from '../evaluation/evaluation.api';
import { LevelEvaluationPanel } from './level-evaluation';
import { LevelEvaluations } from './level-evaluations';

/** The most bands a level has. */
const MAX_BANDS = 3;

/**
 * *Wochenstunden* in the school settings, per level (board SettingsSchool, slice 2D.25; UJ-17.S83, E64; REQ-CUST-ACAD-048):
 * every level of the school with its up to three target ranges (from–to WS) and the minimum (the lowest value), *Bearbeiten*
 * per level; a level without ranges of its own reads the defaults 16–18 · 22–24 · 28. *Speichern* saves the whole list of one
 * level, an empty list returns it to the defaults. The settings page loads this component only when the feature epochs is on.
 */
@Component({
  selector: 'sk-level-bands-panel',
  imports: [Button, Chip, Field, Icon, Input, SaveNote, LevelEvaluationPanel, ExcludedModulesPanel],
  templateUrl: './level-bands-panel.html',
  providers: [LevelBandsApi, EvaluationApi, LevelEvaluations],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LevelBandsPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LevelBandsApi);
  private readonly evaluationApi = inject(EvaluationApi);
  private readonly evaluations = inject(LevelEvaluations);
  /** `changes` of the bands at their last load. */
  private bandsLoaded = -1;

  protected readonly value = value;
  protected readonly maxBands = MAX_BANDS;
  protected readonly ready = signal(false);
  protected readonly failed = signal(false);
  protected readonly levels = signal<readonly LevelBands[]>([]);
  /** The level whose form is open ("" for none) and its bands as typed. */
  protected readonly editing = signal('');
  protected readonly drafts = signal<readonly BandDraft[]>([]);
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly saveFailed = signal(false);
  /** What the last save did: the level, whether it returned to the defaults, and the time. */
  protected readonly saved = signal<{ levelId: string; defaults: boolean; time: string } | undefined>(undefined);
  protected readonly check = computed(() => checkBands(this.drafts()));
  protected readonly editingLevel = computed(() => this.levels().find((l) => l.levelId === this.editing()));
  /** The defaults the server returned for a level without bands of its own, kept when every level has its own. */
  private readonly savedDefaults = signal<readonly LevelBand[]>([]);
  /** The bands a level has without its own: those of any level that has none, as the server returns them. */
  protected readonly defaults = computed(() => this.levels().find((l) => !l.own)?.bands ?? this.savedDefaults());
  protected readonly savedText = computed(() => {
    const s = this.saved();
    return s ? this.i18n.t('settings.saved', { time: s.time }) : '';
  });
  /** *Speichern* was clicked while a band is wrong. */
  protected readonly wrong = computed(() => this.editing() !== '' && this.tried() && !this.check().bands);
  /** What stands at the button when nothing was saved. */
  protected readonly unsaved = computed(() => {
    const stale = this.stale.text();
    if (stale) return this.i18n.t(stale);
    if (this.wrong()) return this.i18n.t('settings.error.entry');
    return this.editing() !== '' && this.saveFailed() ? this.i18n.t('epochs.bands.failed.save') : '';
  });
  protected readonly stale = new StaleSave();
  /** The level as its form was opened with it; the server compares its bands (issue 364). */
  private opened: LevelBands | undefined;
  private key = crypto.randomUUID();

  constructor() {
    void this.i18n.register('epochs', epochsDictionary).then(() => this.ready.set(true));
    // The levels, their bands or their evaluation changed somewhere (another window, the levels card): the lists follow, first the
    // bands, then the evaluations of the two cards below.
    effect(() => {
      const bands = this.api.changes();
      this.evaluationApi.changes();
      if (this.ready()) untracked(() => void this.loadBoth(bands));
    });
  }

  private async loadBoth(bands: number): Promise<void> {
    if (bands !== this.bandsLoaded) {
      this.bandsLoaded = bands;
      await this.load();
    }
    await this.evaluations.refresh();
  }

  private async load(): Promise<void> {
    try {
      const levels = await this.api.list();
      this.levels.set(levels);
      this.failed.set(false);
      if (this.editing() && !levels.some((l) => l.levelId === this.editing())) this.cancel();
    } catch (error) {
      console.warn('the bands did not load', error);
      this.failed.set(true);
    }
  }

  private locale(): string {
    return this.i18n.locale();
  }

  /** "16–18 · 22–24 · 28". */
  protected ranges(l: LevelBands): string {
    return rangesText(l.bands, this.locale());
  }

  /** "Minimum 16 WS". */
  protected minimum(l: LevelBands): string {
    return this.i18n.t('epochs.bands.min', { value: formatWs(lowest(l.bands), this.locale()) });
  }

  /** "Ohne eigene Bereiche gelten die Vorgaben 16–18 · 22–24 · 28." */
  protected defaultsNote(): string {
    return this.i18n.t('epochs.bands.defaults', { defaults: rangesText(this.defaults(), this.locale()) });
  }

  /** "Ohne Bereiche gelten die Vorgaben 16–18 · 22–24 · 28." */
  protected emptyNote(): string {
    return this.i18n.t('epochs.bands.empty', { defaults: rangesText(this.defaults(), this.locale()) });
  }

  protected open(level: LevelBands): void {
    this.editing.set(level.levelId);
    this.opened = level;
    this.stale.clear();
    this.drafts.set(bandDrafts(level.bands, this.locale()));
    this.tried.set(false);
    this.saveFailed.set(false);
    this.saved.set(undefined);
    this.key = crypto.randomUUID();
  }

  /** Drops what was typed and opens the level as it is now; a level that is gone closes the form. */
  protected reload(): Promise<void> {
    const id = this.editing();
    return this.stale.reload(async () => {
      const levels = await this.api.list();
      this.levels.set(levels);
      const now = levels.find((l) => l.levelId === id);
      if (now) this.open(now);
      else this.cancel();
    });
  }

  protected cancel(): void {
    this.stale.clear();
    this.editing.set('');
    this.tried.set(false);
    this.saveFailed.set(false);
  }

  protected setBand(index: number, patch: Partial<BandDraft>): void {
    this.drafts.update((rows) => rows.map((b, i) => (i === index ? { ...b, ...patch } : b)));
  }

  protected add(): void {
    if (this.drafts().length < MAX_BANDS) this.drafts.update((rows) => [...rows, { from: '', to: '' }]);
  }

  protected remove(index: number): void {
    this.drafts.update((rows) => rows.filter((_, i) => i !== index));
  }

  protected async save(): Promise<void> {
    this.tried.set(true);
    const bands = this.check().bands;
    const levelId = this.editing();
    if (!bands || !levelId || this.saving()) return;
    this.saving.set(true);
    this.stale.clear();
    try {
      const { level, savedAt } = await this.api.save(this.key, levelId, bands, this.opened);
      if (level && !level.own) this.savedDefaults.set(level.bands);
      if (level) this.levels.update((all) => all.map((l) => (l.levelId === level.levelId ? level : l)));
      this.saved.set({
        levelId,
        defaults: bands.length === 0,
        time: savedAt ? zurichTime(savedAt.toISOString()) : '',
      });
      this.editing.set('');
      this.saveFailed.set(false);
    } catch (error) {
      console.warn('the bands were not saved', error);
      this.saveFailed.set(!this.stale.refused(error));
    } finally {
      this.saving.set(false);
    }
  }
}
