import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { MealImportIssue, MealImportRow, MealImportRun } from '../../../gen/schulkern/meals/v1/import';
import { StepUpCancelled } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { zurichDateTime } from '../../core/people/labels';
import { MAX_FILE_BYTES } from '../../core/people/roster.api';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { IMPORT_COLUMNS, IMPORT_FILE, MealImportApi, problemText } from './import.api';
import { percent, periodName, weekdayNames } from './labels';
import { refused } from './retry-keys';

/**
 * The one-time import of the lunch subscriptions in three steps (board MealImport; slice 3A.7, UJ-03.S14, E13): choosing the file runs
 * the dry run at once, which names every row that is not taken over and changes nothing; the commit writes the rest.
 */
@Component({
  selector: 'sk-meal-import-page',
  imports: [Button, Chip, Icon, RouterLink, BackLink],
  providers: [MealImportApi],
  templateUrl: './import.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MealImportPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MealImportApi);
  protected readonly file = IMPORT_FILE;
  protected readonly columns = IMPORT_COLUMNS;
  /** The header line of the file, to fill in. */
  protected readonly template = 'data:text/csv;charset=utf-8,' + encodeURIComponent(IMPORT_COLUMNS.join(';') + '\n');

  private csv: Uint8Array = new Uint8Array();
  protected readonly run = signal<MealImportRun | undefined>(undefined);
  protected readonly busy = signal(false);
  protected readonly problem = signal<
    'meals.import.tooLarge' | 'meals.import.failed' | 'meals.import.open' | undefined
  >(undefined);
  protected readonly step = computed(() => (this.run() ? (this.run()!.applied ? 3 : 2) : 1));
  protected readonly steps = computed(() =>
    (['meals.import.step.1', 'meals.import.step.2', 'meals.import.step.3'] as const).map((key, i) => ({
      key,
      current: i + 1 === this.step(),
      done: i + 1 < this.step(),
    })),
  );

  protected async pick(input: HTMLInputElement): Promise<void> {
    const picked = input.files?.[0];
    input.value = '';
    if (picked) await this.take(picked);
  }

  protected async drop(event: DragEvent): Promise<void> {
    event.preventDefault();
    const picked = event.dataTransfer?.files[0];
    if (picked) await this.take(picked);
  }

  protected over(event: DragEvent): void {
    event.preventDefault();
  }

  protected async take(picked: File): Promise<void> {
    if (picked.size > MAX_FILE_BYTES) {
      this.problem.set('meals.import.tooLarge');
      return;
    }
    this.csv = new Uint8Array(await picked.arrayBuffer());
    await this.call(() => this.api.dryRun(this.csv));
  }

  protected async commit(): Promise<void> {
    const id = this.run()?.id;
    if (id) await this.call(() => this.api.apply(id, this.csv), true);
  }

  /** commits: without an answer nobody knows whether the import was taken over, so the page does not say that nothing changed. */
  private async call(work: () => Promise<MealImportRun>, commits = false): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.problem.set(undefined);
    try {
      this.run.set(await work());
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      this.problem.set(commits && !refused(error) ? 'meals.import.open' : 'meals.import.failed');
    } finally {
      this.busy.set(false);
    }
  }

  protected again(): void {
    this.run.set(undefined);
    this.problem.set(undefined);
  }

  protected at(run: MealImportRun): string {
    return zurichDateTime(run.at);
  }

  protected what(issue: MealImportIssue): string {
    return problemText(this.i18n, issue);
  }

  /** "Spielhausen · Montag, Dienstag · pro Monat · 12 % Ermässigung, Familienrabatt". */
  protected meta(row: MealImportRow): string {
    const s = row.subscription!;
    const reduction =
      s.discountHundredths > 0
        ? `${this.i18n.t('meals.reduction', { percent: percent(s.discountHundredths) })}, ${s.discountReason}`
        : '';
    return [row.site, weekdayNames(this.i18n, s.weekdays), periodName(this.i18n, s.period), reduction]
      .filter((part) => part !== '')
      .join(' · ');
  }
}
