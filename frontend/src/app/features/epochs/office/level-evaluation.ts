import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { LevelEvaluation, LevelEvaluationMode } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { zurichTime } from '../../../core/format/zurich-time';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { SaveNote } from '../../../core/settings/save-note';
import { StaleSave } from '../../../core/settings/stale';
import { Button } from '../../../ui/button';
import { Field, Input } from '../../../ui/field';
import { LevelEvaluations } from './level-evaluations';

/** The three evaluations with their word, in the order of the choice. */
const MODES: readonly { mode: LevelEvaluationMode; key: I18nKey }[] = [
  { mode: LevelEvaluationMode.LEVEL_EVALUATION_MODE_COMPLETION_SHEET, key: 'epochs.ev.sheet' },
  { mode: LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK, key: 'epochs.ev.feedback' },
  { mode: LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK_YEAR_REPORT, key: 'epochs.ev.year' },
];

/**
 * *Auswertung* of each level next to its workload bands (board SettingsSchool, slice 2F.12; REQ-CUST-ACAD-051; UJ-17.S89): a choice per
 * level and one *Speichern* for what was changed. A level the school set nothing for reads *Abschlussblatt*. A level somebody else
 * changed since it was chosen here is not overwritten (issue 364; UJ-17.E118).
 */
@Component({
  selector: 'sk-level-evaluation',
  imports: [Button, Field, Input, SaveNote],
  templateUrl: './level-evaluation.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LevelEvaluationPanel {
  protected readonly i18n = inject(I18n);
  private readonly store = inject(LevelEvaluations);

  protected readonly modes = MODES;
  protected readonly levels = this.store.levels;
  /** What was chosen and not saved yet, by level. */
  protected readonly drafts = signal<ReadonlyMap<string, LevelEvaluationMode>>(new Map());
  protected readonly loadFailed = this.store.loadFailed;
  private readonly saveFailed = signal(false);
  protected readonly stale = new StaleSave();
  protected readonly saving = signal(false);
  protected readonly savedAt = signal('');
  protected readonly changed = computed(() =>
    this.levels().filter((l) => (this.drafts().get(l.levelId) ?? l.mode) !== l.mode),
  );
  /** What stands at the button when nothing was saved. */
  protected readonly unsaved = computed(() => {
    const stale = this.stale.text();
    if (stale) return this.i18n.t(stale);
    return this.saveFailed() ? this.i18n.t('epochs.ev.failed.save') : '';
  });
  /** Each chosen level as it was when it was chosen; the server compares it. */
  private readonly opened = new Map<string, LevelEvaluation>();
  private key = crypto.randomUUID();

  protected modeOf(l: LevelEvaluation): LevelEvaluationMode {
    return this.drafts().get(l.levelId) ?? l.mode;
  }

  protected choose(l: LevelEvaluation, event: Event): void {
    const mode = Number(value(event)) as LevelEvaluationMode;
    const opened = this.opened.get(l.levelId) ?? l;
    const drafts = new Map(this.drafts());
    // Chosen back to what is stored: nothing of hers is left on this level. While a save runs, what is stored is about to change.
    if (mode === l.mode && !this.saving()) {
      drafts.delete(l.levelId);
      this.opened.delete(l.levelId);
    } else {
      drafts.set(l.levelId, mode);
      this.opened.set(l.levelId, opened);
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

  /** Drops what was chosen and shows the levels as they are now. */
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
    const sent = this.changed();
    try {
      const savedAt = await this.store.save(
        this.key,
        sent.map((l) => ({ ...l, mode: this.modeOf(l), showsExcludedModules: undefined })),
        sent.flatMap((l) => this.opened.get(l.levelId) ?? []),
      );
      // What was chosen while the save ran and is not stored now stays and can be saved next: a level this save changed on the state
      // stored now, another one on the state it was chosen on.
      const stored = new Map(this.levels().map((l) => [l.levelId, l]));
      this.drafts.update((d) => new Map([...d].filter(([id, mode]) => stored.get(id)?.mode !== mode)));
      for (const { levelId } of sent) if (stored.has(levelId)) this.opened.set(levelId, stored.get(levelId)!);
      for (const id of [...this.opened.keys()]) if (!this.drafts().has(id)) this.opened.delete(id);
      this.savedAt.set(savedAt ? zurichTime(savedAt.toISOString()) : '');
      this.saveFailed.set(false);
    } catch (error) {
      console.warn('the evaluations were not saved', error);
      this.saveFailed.set(!this.stale.refused(error));
    } finally {
      this.key = crypto.randomUUID();
      this.saving.set(false);
    }
  }
}
