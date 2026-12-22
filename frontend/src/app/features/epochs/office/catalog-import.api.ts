import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { StepUp } from '../../../core/auth/step-up';
import type { I18nKey } from '../../../core/i18n/i18n';
import { CatalogImportRun, CatalogImportServiceDefinition } from '../../../../gen/schulkern/epochs/v1/catalog_import';

/** The two files with their fixed columns (DATA-MODEL, catalog import); optional ones are marked. */
export const CATALOG_FILES = [
  {
    file: 'modules.csv',
    columns: [
      'external_id',
      'title',
      'subject',
      'kind',
      'weekly_hours',
      'description',
      'completion_criteria',
      'learning_goals',
      'additional_info',
      'owner_external_id',
    ],
    optional: ['completion_criteria', 'learning_goals', 'additional_info', 'owner_external_id'],
  },
  {
    file: 'offerings.csv',
    columns: [
      'external_id',
      'module_external_id',
      'epoch',
      'group',
      'topic',
      'weekday',
      'first_window',
      'last_window',
      'own_start',
      'own_end',
      'time_grid',
      'room',
      'teacher_external_ids',
      'workload_ws',
      'pass_mark',
      'min',
      'max',
    ],
    optional: [
      'group',
      'topic',
      'weekday',
      'first_window',
      'last_window',
      'own_start',
      'own_end',
      'time_grid',
      'room',
      'teacher_external_ids',
      'workload_ws',
      'pass_mark',
      'min',
      'max',
    ],
  },
] as const;

/** The problems the runner names (CatalogImportIssue.code): what the problem is ({column}, {detail}) and what to do. */
const PROBLEMS: Readonly<Record<string, readonly [I18nKey, I18nKey]>> = {
  encoding: ['epochs.import.problem.encoding', 'epochs.import.todo.encoding'],
  missing_column: ['epochs.import.problem.missing_column', 'epochs.import.todo.missing_column'],
  columns: ['epochs.import.problem.columns', 'epochs.import.todo.columns'],
  too_many_rows: ['epochs.import.problem.too_many_rows', 'epochs.import.todo.too_many_rows'],
  id_missing: ['epochs.import.problem.id_missing', 'epochs.import.todo.id_missing'],
  id_duplicate: ['epochs.import.problem.id_duplicate', 'epochs.import.todo.id_duplicate'],
  value_missing: ['epochs.import.problem.value_missing', 'epochs.import.todo.value_missing'],
  value_too_long: ['epochs.import.problem.value_too_long', 'epochs.import.todo.value_too_long'],
  kind_invalid: ['epochs.import.problem.kind_invalid', 'epochs.import.todo.kind_invalid'],
  hours_invalid: ['epochs.import.problem.hours_invalid', 'epochs.import.todo.hours_invalid'],
  subject_unknown: ['epochs.import.problem.subject_unknown', 'epochs.import.todo.subject_unknown'],
  owner_locked: ['epochs.import.problem.owner_locked', 'epochs.import.todo.owner_locked'],
  epoch_mixed: ['epochs.import.problem.epoch_mixed', 'epochs.import.todo.epoch_mixed'],
  owner_unknown: ['epochs.import.problem.owner_unknown', 'epochs.import.todo.owner_unknown'],
  module_unknown: ['epochs.import.problem.module_unknown', 'epochs.import.todo.module_unknown'],
  module_archived: ['epochs.import.problem.module_archived', 'epochs.import.todo.module_archived'],
  epoch_unknown: ['epochs.import.problem.epoch_unknown', 'epochs.import.todo.epoch_unknown'],
  weekday_invalid: ['epochs.import.problem.weekday_invalid', 'epochs.import.todo.weekday_invalid'],
  window_unknown: ['epochs.import.problem.window_unknown', 'epochs.import.todo.window_unknown'],
  time_both: ['epochs.import.problem.time_both', 'epochs.import.todo.time_both'],
  time_invalid: ['epochs.import.problem.time_invalid', 'epochs.import.todo.time_invalid'],
  offer_needs_time: ['epochs.import.problem.offer_needs_time', 'epochs.import.todo.offer_needs_time'],
  grid_unknown: ['epochs.import.problem.grid_unknown', 'epochs.import.todo.grid_unknown'],
  room_unknown: ['epochs.import.problem.room_unknown', 'epochs.import.todo.room_unknown'],
  teacher_unknown: ['epochs.import.problem.teacher_unknown', 'epochs.import.todo.teacher_unknown'],
  teacher_locked: ['epochs.import.problem.teacher_locked', 'epochs.import.todo.teacher_locked'],
  teacher_count: ['epochs.import.problem.teacher_count', 'epochs.import.todo.teacher_count'],
  number_invalid: ['epochs.import.problem.number_invalid', 'epochs.import.todo.number_invalid'],
  exists: ['epochs.import.problem.exists', 'epochs.import.todo.exists'],
};

/** The codes of the problems. */
export const PROBLEM_CODES = Object.keys(PROBLEMS);

/** The texts of a problem; a code the page does not know is shown as a row problem. */
export function problemKeys(code: string): readonly [I18nKey, I18nKey] {
  return PROBLEMS[code] ?? PROBLEMS['columns']!;
}

/** The catalog import (CatalogImportService): dry run, commit and the stored report (UJ-17.S48, E23, E24). */
@Injectable()
export class CatalogImportApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = CatalogImportServiceDefinition;
  private readonly stepUp = inject(StepUp);

  async dryRun(modulesCsv: Uint8Array, offeringsCsv: Uint8Array): Promise<CatalogImportRun> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.dryRunCatalogImport, { modulesCsv, offeringsCsv }),
    );
    return answer.run!;
  }

  /** Commits the dry run with the same files; the run's ID makes a repeated request harmless. */
  async apply(runId: string, modulesCsv: Uint8Array, offeringsCsv: Uint8Array): Promise<CatalogImportRun> {
    // A commit writes the catalog of the school: a sensitive action; the retry carries the same run.
    const answer = await this.stepUp.run(
      () =>
        firstValueFrom(
          this.transport.request(this.service, this.service.methods.applyCatalogImport, {
            runId,
            modulesCsv,
            offeringsCsv,
          }),
        ),
      'shell.stepUp.action.roster',
    );
    return answer.run!;
  }

  /** The newest committed run, if there is one. */
  async latest(): Promise<CatalogImportRun | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getCatalogImportRun, { runId: '' }),
    );
    return answer.run;
  }
}
