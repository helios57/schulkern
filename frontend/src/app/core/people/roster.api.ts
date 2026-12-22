import { Injectable, inject } from '@angular/core';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { AdapterServiceDefinition, SyncRun } from '../../../gen/schulkern/core/v1/adapters';
import { StepUp } from '../auth/step-up';
import type { I18nKey } from '../i18n/i18n';

/** The two roster files with their fixed columns (DATA-MODEL, Roster files); optional ones are marked. */
export const ROSTER_FILES = [
  {
    file: 'students.csv',
    columns: [
      'external_id',
      'first_name',
      'last_name',
      'birth_date',
      'grade',
      'class',
      'student_email',
      'guardian1_first_name',
      'guardian1_last_name',
      'guardian1_email',
      'guardian2_first_name',
      'guardian2_last_name',
      'guardian2_email',
    ],
    optional: ['student_email'],
  },
  {
    file: 'staff.csv',
    columns: ['external_id', 'first_name', 'last_name', 'email', 'roles', 'class'],
    optional: ['class'],
  },
] as const;

/** The largest file the server takes (adapters.MaxFileBytes). */
export const MAX_FILE_BYTES = 120 * 1024;

/** The roster sync (AdapterService): dry run, commit and the stored reports (UJ-17.S11–S13). */
@Injectable()
export class RosterApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = AdapterServiceDefinition;
  private readonly stepUp = inject(StepUp);

  async dryRun(studentsCsv: Uint8Array, staffCsv: Uint8Array): Promise<SyncRun> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.dryRunRoster, { studentsCsv, staffCsv }),
    );
    return answer.run!;
  }

  /**
   * Commits a dry run; the run's ID makes a repeated request harmless. New staff get the roles of the
   * file, so the commit asks for the second factor when it is due (UJ-11.S2); the retry sends the same run.
   * A commit that met a change of the corrected addresses while it locked its accounts answers ABORTED
   * (nothing was written): it is sent once more, with the same run.
   */
  async apply(runId: string): Promise<SyncRun> {
    const send = () =>
      firstValueFrom(this.transport.request(this.service, this.service.methods.applyRoster, { runId }));
    const answer = await this.stepUp.run(async () => {
      try {
        return await send();
      } catch (error: unknown) {
        if (!(error instanceof GrpcError) || error.code !== GrpcStatus.ABORTED) throw error;
        return send();
      }
    }, 'shell.stepUp.action.roster');
    return answer.run!;
  }

  /** A stored run by its ID (a dry run made through the API opens from its link, slice 1D.23). */
  async get(runId: string): Promise<SyncRun | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getSyncRun, { runId }),
    );
    return answer.run;
  }

  /** The newest committed run, if there is one. */
  async latest(): Promise<SyncRun | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getSyncRun, { runId: '' }),
    );
    return answer.run;
  }
}

/** A file as the office chose it, read in the browser: rows without the header, size and separator. */
export interface ChosenFile {
  name: string;
  bytes: Uint8Array;
  rows: number;
  separator: ';' | ',';
}

/** Reads a chosen file the way the server does: a BOM skipped, the separator from the header line. */
export function readChosen(name: string, bytes: Uint8Array): ChosenFile {
  const text = new TextDecoder().decode(bytes);
  const lines = text.split(/\r?\n/).filter((line) => line.trim() !== '');
  const header = lines[0] ?? '';
  const commas = header.split(',').length;
  const semicolons = header.split(';').length;
  return { name, bytes, rows: Math.max(0, lines.length - 1), separator: commas > semicolons ? ',' : ';' };
}

/** The size as the board shows it: whole kilobytes, at least 1. */
export function kilobytes(bytes: number): number {
  return Math.max(1, Math.floor(bytes / 1024));
}

/** The problems the runner names (SyncIssue.code): what the problem is ({column}) and what to do. */
const PROBLEMS: Readonly<Record<string, readonly [I18nKey, I18nKey]>> = {
  encoding: ['people.import.problem.encoding', 'people.import.todo.encoding'],
  missing_column: ['people.import.problem.missing_column', 'people.import.todo.missing_column'],
  columns: ['people.import.problem.columns', 'people.import.todo.columns'],
  value_missing: ['people.import.problem.value_missing', 'people.import.todo.value_missing'],
  value_invalid: ['people.import.problem.value_invalid', 'people.import.todo.value_invalid'],
  role_unknown: ['people.import.problem.role_unknown', 'people.import.todo.role_unknown'],
  grade_missing: ['people.import.problem.grade_missing', 'people.import.todo.grade_missing'],
  grade_invalid: ['people.import.problem.grade_invalid', 'people.import.todo.grade_invalid'],
  date_invalid: ['people.import.problem.date_invalid', 'people.import.todo.date_invalid'],
  email_invalid: ['people.import.problem.email_invalid', 'people.import.todo.email_invalid'],
  roles_invalid: ['people.import.problem.roles_invalid', 'people.import.todo.roles_invalid'],
  duplicate_id: ['people.import.problem.duplicate_id', 'people.import.todo.duplicate_id'],
  email_taken: ['people.import.problem.email_taken', 'people.import.todo.email_taken'],
  email_left: ['people.import.problem.email_left', 'people.import.todo.email_left'],
  class_unknown_year: ['people.import.problem.class_unknown_year', 'people.import.todo.class_unknown_year'],
  class_name_taken: ['people.import.problem.class_name_taken', 'people.import.todo.class_name_taken'],
  mail_domain: ['people.import.problem.mail_domain', 'people.import.todo.mail_domain'],
  needs_admin: ['people.import.problem.needs_admin', 'people.import.todo.needs_admin'],
};

const problem = (code: string) => PROBLEMS[code] ?? PROBLEMS['columns']!;

/** The text of a problem ({column} is its column). */
export function problemKey(code: string): I18nKey {
  return problem(code)[0];
}

/** What to do about a problem. */
export function todoKey(code: string): I18nKey {
  return problem(code)[1];
}
