import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { GrpcError } from 'nggorpc';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { GetMealExportResponse, MealExportRun } from '../../../gen/schulkern/meals/v1/billing';
import { I18n } from '../../core/i18n/i18n';
import { cardTexts } from '../../core/lazy-card';
import { monthYear, numericDate, parseDate, value, zurichDateTime } from '../../core/people/labels';
import { saveFile } from '../../core/save-file';
import { SaveNote } from '../../core/settings/save-note';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { MealExportApi } from './export.api';
import { mealsDictionary } from './meals.i18n';

/**
 * *Mittagstisch für die Buchhaltung* (board Exports; slice 3A.6, UJ-03.E11): the new lunch lines of a month as CSV, each exactly once.
 * It stands on the feature's own page with its history, or as a card on the office's *Exporte*, whose history lists it too.
 */
@Component({
  selector: 'sk-meal-export-card',
  imports: [Button, Chip, Icon, SaveNote],
  providers: [MealExportApi],
  templateUrl: './export-card.html',
  host: { class: 'sk-ml-export' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MealExportCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MealExportApi);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly ready = cardTexts(['meals', mealsDictionary]);
  /** With its own history below; on a page that has one it is off. */
  readonly history = input(true);
  /** A file has left. */
  readonly exported = output<void>();

  protected readonly data = signal<GetMealExportResponse | undefined>(undefined);
  protected readonly state = signal<'loading' | 'ready' | 'failed' | 'invoiced'>('loading');
  protected readonly reason = signal('');
  protected readonly reasonMissing = signal(false);
  protected readonly busy = signal(false);
  protected readonly note = signal('');
  protected readonly error = signal('');
  /** The key of the export under way: it stays until the file has arrived, so a repeated click after a lost answer gets the same file. */
  private key = '';

  protected readonly missing = computed(() => this.data()?.missingExternalIds ?? 0);
  protected readonly stats = computed(() => this.count('meals.export.new', this.data()?.newLines ?? 0));

  /** The lines that nobody pays stay behind; the card says whose they are. */
  protected readonly unpaid = computed(() => {
    const d = this.data();
    if (!d?.linesWithoutPayer) return '';
    const names = new Intl.ListFormat(this.i18n.locale(), { type: 'conjunction' }).format(d.withoutPayer);
    return this.i18n.t(d.linesWithoutPayer === 1 ? 'meals.export.unpaid.one' : 'meals.export.unpaid.many', {
      n: d.linesWithoutPayer,
      names,
    });
  });

  constructor() {
    void this.load();
  }

  private async load(month?: LocalDate): Promise<void> {
    try {
      this.data.set(await this.api.get(month));
      this.state.set('ready');
    } catch (e) {
      this.state.set(e instanceof GrpcError && e.message === 'invoiced' ? 'invoiced' : 'failed');
    }
  }

  private count(key: 'meals.export.new' | 'meals.export.rows' | 'meals.export.missing', n: number): string {
    return this.i18n.t(n === 1 ? `${key}.one` : `${key}.many`, { n });
  }

  protected missingText(): string {
    return this.count('meals.export.missing', this.missing());
  }

  protected id(day: LocalDate | undefined): string {
    return numericDate(day);
  }

  protected monthLabel(month: LocalDate | undefined): string {
    return month ? monthYear(this.i18n.locale(), month) : '';
  }

  protected async pick(event: Event): Promise<void> {
    this.key = '';
    this.note.set('');
    this.error.set('');
    this.reason.set('');
    this.reasonMissing.set(false);
    await this.load(parseDate(value(event)));
  }

  protected what(run: MealExportRun): string {
    return this.i18n.t('meals.export.what', { month: this.monthLabel(run.month) });
  }

  protected rows(run: MealExportRun): string {
    return this.count('meals.export.rows', run.rows);
  }

  protected when(run: MealExportRun): string {
    return zurichDateTime(run.at);
  }

  protected async download(): Promise<void> {
    const month = this.data()?.month;
    if (this.busy() || !month) return;
    const reason = this.reason().trim();
    if (this.missing() > 0 && !reason) {
      this.reasonMissing.set(true);
      return;
    }
    this.busy.set(true);
    this.note.set('');
    this.error.set('');
    this.key ||= crypto.randomUUID();
    try {
      const file = await this.api.take(this.key, month, reason);
      this.key = '';
      saveFile(this.document, file);
      this.note.set(
        file.rows === 0
          ? this.count('meals.export.new', 0)
          : this.i18n.t(file.remaining > 0 ? 'meals.export.part' : 'meals.export.done', {
              file: file.fileName,
              rows: this.count('meals.export.rows', file.rows),
              rest: this.count('meals.export.rows', file.remaining),
            }),
      );
      this.reason.set('');
      this.exported.emit();
    } catch (e) {
      const why = e instanceof GrpcError ? e.message : '';
      if (why === 'missing_external_id') this.reasonMissing.set(true);
      else this.error.set(this.i18n.t('meals.export.failed'));
    } finally {
      this.busy.set(false);
    }
    await this.load(month);
  }
}
