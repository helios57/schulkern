import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { LevelEvaluation, LevelEvaluationMode } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { zurichTime } from '../../../core/format/zurich-time';
import { I18n } from '../../../core/i18n/i18n';
import { SaveNote } from '../../../core/settings/save-note';
import { StaleSave } from '../../../core/settings/stale';
import { Button } from '../../../ui/button';
import { LevelEvaluations } from './level-evaluations';

const SHEET = LevelEvaluationMode.LEVEL_EVALUATION_MODE_COMPLETION_SHEET;

/**
 * *Module, die nicht zählen* (board SettingsSchool, slice 2G.6; REQ-CUST-ACAD-019; UJ-17.S108): per level with completion sheets, whether its
 * reports list the modules marked *Zählt nicht in der Auswertung*. Only the levels that were changed are sent. A level
 * somebody else changed since it was ticked here is not overwritten (issue 364; UJ-17.E118).
 */
@Component({
  selector: 'sk-excluded-modules',
  imports: [Button, SaveNote],
  templateUrl: './excluded-modules.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ExcludedModulesPanel {
  protected readonly i18n = inject(I18n);
  private readonly store = inject(LevelEvaluations);

  protected readonly levels = this.store.levels;
  /** What was ticked and not saved yet, by level. */
  private readonly drafts = signal<ReadonlyMap<string, boolean>>(new Map());
  protected readonly loadFailed = this.store.loadFailed;
  private readonly saveFailed = signal(false);
  protected readonly stale = new StaleSave();
  /** What stands at the button when nothing was saved. */
  protected readonly unsaved = computed(() => {
    const stale = this.stale.text();
    if (stale) return this.i18n.t(stale);
    return this.saveFailed() ? this.i18n.t('epochs.ev.failed.save') : '';
  });
  /** Each ticked level as it was when it was ticked; the server compares it. */
  private readonly opened = new Map<string, LevelEvaluation>();
  protected readonly saving = signal(false);
  protected readonly savedAt = signal('');
  protected readonly rows = computed(() =>
    this.levels().map((l) => ({
      id: l.levelId,
      name: l.name,
      sheet: l.mode === SHEET,
      shown: this.drafts().get(l.levelId) ?? !!l.showsExcludedModules,
    })),
  );
  protected readonly changed = computed(() =>
    this.levels().filter(
      (l) => (this.drafts().get(l.levelId) ?? !!l.showsExcludedModules) !== !!l.showsExcludedModules,
    ),
  );
  private key = crypto.randomUUID();

  protected toggle(id: string, shown: boolean): void {
    const level = this.levels().find((l) => l.levelId === id);
    const drafts = new Map(this.drafts());
    // Ticked back to what is stored: nothing of hers is left on this level. While a save runs, what is stored is about to change.
    if (level && !shown === !!level.showsExcludedModules && !this.saving()) {
      drafts.delete(id);
      this.opened.delete(id);
    } else {
      drafts.set(id, !shown);
      if (level && !this.opened.has(id)) this.opened.set(id, level);
    }
    this.drafts.set(drafts);
    this.savedAt.set('');
  }

  protected cancel(): void {
    this.drafts.set(new Map());
    this.opened.clear();
    this.stale.clear();
    this.saveFailed.set(false);
  }

  /** Drops what was ticked and shows the levels as they are now. */
  protected reload(): Promise<void> {
    return this.stale.reload(async () => {
      await this.store.load();
      this.cancel();
    });
  }

  protected async save(): Promise<void> {
    if (this.saving() || this.changed().length === 0) return;
    this.saving.set(true);
    this.stale.clear();
    const sent = new Map(this.changed().map((l) => [l.levelId, this.drafts().get(l.levelId)!]));
    try {
      const savedAt = await this.store.save(
        this.key,
        [...sent].map(([levelId, showsExcludedModules]) => ({
          levelId,
          name: '',
          mode: LevelEvaluationMode.LEVEL_EVALUATION_MODE_UNSPECIFIED,
          showsExcludedModules,
        })),
        [...sent.keys()].flatMap((id) => this.opened.get(id) ?? []),
      );
      // What was ticked while the save ran and is not stored now stays, and can be saved next.
      const stored = new Map(this.levels().map((l) => [l.levelId, !!l.showsExcludedModules]));
      this.drafts.update((d) => new Map([...d].filter(([id, shown]) => stored.get(id) !== shown)));
      // A level this save changed goes on from the state stored now, another one from the state it was ticked on.
      for (const l of this.levels()) if (sent.has(l.levelId)) this.opened.set(l.levelId, l);
      for (const id of [...this.opened.keys()]) if (!this.drafts().has(id)) this.opened.delete(id);
      this.savedAt.set(savedAt ? zurichTime(savedAt.toISOString()) : '');
      this.saveFailed.set(false);
    } catch (error) {
      console.warn('the setting was not saved', error);
      this.saveFailed.set(!this.stale.refused(error));
    } finally {
      this.key = crypto.randomUUID();
      this.saving.set(false);
    }
  }
}
