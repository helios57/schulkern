import { Injectable, inject, signal } from '@angular/core';
import { LevelEvaluation } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { EvaluationApi } from '../evaluation/evaluation.api';

/**
 * The levels with their evaluation for the two cards below *Wochenstunden* (*Auswertung* and *Module, die nicht zählen*): one load for
 * both, which the panel around them starts after its own. The page of the settings asks for much at once, and the server refuses the
 * ninth open call of a connection.
 */
@Injectable()
export class LevelEvaluations {
  private readonly api = inject(EvaluationApi);
  readonly levels = signal<readonly LevelEvaluation[]>([]);
  readonly loadFailed = signal(false);

  /** Reads the levels again; the cards say when that did not work. */
  async refresh(): Promise<void> {
    try {
      await this.load();
      this.loadFailed.set(false);
    } catch (error) {
      console.warn('the evaluations of the levels did not load', error);
      this.loadFailed.set(true);
    }
  }

  /** Reads the levels as they are now; rejects when the server does not answer. */
  async load(): Promise<void> {
    this.levels.set(await this.api.levels());
  }

  /** Saves some levels (`opened` are the same levels as they were when chosen); both cards show the levels after it. */
  async save(key: string, levels: LevelEvaluation[], opened: LevelEvaluation[]): Promise<Date | undefined> {
    const saved = await this.api.saveLevels(key, levels, opened);
    this.levels.set(saved.levels);
    return saved.savedAt;
  }
}
