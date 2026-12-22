import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { MealImportIssue, MealImportRun, MealImportServiceDefinition } from '../../../gen/schulkern/meals/v1/import';
import { StepUp } from '../../core/auth/step-up';
import { I18n, I18nKey } from '../../core/i18n/i18n';

/** The file of the import and its columns; the last three may be left out. */
export const IMPORT_FILE = 'meal_subscriptions.csv';
export const IMPORT_COLUMNS = [
  'external_id',
  'meals_per_week',
  'period',
  'discount_percent',
  'discount_reason',
  'site',
] as const;

/** The one-time import of the lunch subscriptions (MealImportService, slice 3A.7; board MealImport). */
@Injectable()
export class MealImportApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = MealImportServiceDefinition;
  private readonly stepUp = inject(StepUp);

  async dryRun(csv: Uint8Array): Promise<MealImportRun> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.dryRunMealImport, { csv })))
      .run!;
  }

  /** Commits a dry run with a fresh second factor; the run's ID makes a repeated call harmless. */
  async apply(runId: string, csv: Uint8Array): Promise<MealImportRun> {
    const send = () =>
      firstValueFrom(this.transport.request(this.service, this.service.methods.applyMealImport, { runId, csv }));
    return (await this.stepUp.run(send, 'shell.stepUp.action.roster')).run!;
  }
}

const PROBLEMS: Readonly<Record<string, I18nKey>> = {
  exists: 'meals.import.problem.exists',
  id_missing: 'meals.import.problem.id_missing',
  student_unknown: 'meals.import.problem.student_unknown',
  student_left: 'meals.import.problem.student_left',
  duplicate: 'meals.import.problem.duplicate',
  meals_invalid: 'meals.import.problem.meals_invalid',
  period_unknown: 'meals.import.problem.period_unknown',
  period_not_offered: 'meals.import.problem.period_not_offered',
  period_over: 'meals.import.problem.period_over',
  discount_invalid: 'meals.import.problem.discount_invalid',
  reason_missing: 'meals.import.problem.reason_missing',
  value_too_long: 'meals.import.problem.value_too_long',
  site_unknown: 'meals.import.problem.site_unknown',
  no_meals: 'meals.import.problem.no_meals',
  encoding: 'meals.import.problem.encoding',
  missing_column: 'meals.import.problem.missing_column',
  columns: 'meals.import.problem.columns',
  too_many_rows: 'meals.import.problem.too_many_rows',
};

/** What is wrong with a row: "Wochentage: höchstens 3 am Standort Lernwil". */
export function problemText(i18n: Pick<I18n, 't'>, issue: Pick<MealImportIssue, 'code' | 'detail'>): string {
  if (issue.code === 'too_many_meals') {
    const [n, site] = issue.detail.split('|');
    return site
      ? i18n.t('meals.import.problem.too_many_site', { n: n!, site })
      : i18n.t('meals.import.problem.too_many', { n: n! });
  }
  const key = PROBLEMS[issue.code];
  return key ? i18n.t(key, { detail: issue.detail }) : issue.code;
}
