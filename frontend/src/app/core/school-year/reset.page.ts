import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { PreviewYearResetResponse, YearPreparation } from '../../../gen/schulkern/core/v1/school_year';
import { Button } from '../../ui/button';
import { BackLink } from '../back-link';
import { I18n } from '../i18n/i18n';
import { injectOwnNavigation } from '../own-navigation';
import { SchoolYearApi } from './school-year.api';

/**
 * *Vorbereitung zurücksetzen?* (board Rollover, slice 11A.2b; UJ-07.E27), for the school admin: what goes and what stays, before the click; and an
 * empty year can be removed.
 */
@Component({
  selector: 'sk-year-reset-page',
  imports: [RouterLink, BackLink, Button],
  templateUrl: './reset.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearResetPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SchoolYearApi);
  private readonly lead = injectOwnNavigation();

  protected readonly year = signal<YearPreparation | null>(null);
  protected readonly counts = signal<PreviewYearResetResponse | null>(null);
  protected readonly failed = signal(false);
  protected readonly saving = signal(false);
  protected readonly problem = signal('');

  constructor() {
    void this.load();
  }

  protected async reset(): Promise<void> {
    await this.run(() => this.api.reset(this.year()!.yearId), '/school-year');
  }

  protected async remove(): Promise<void> {
    await this.run(() => this.api.remove(this.year()!.yearId), '/settings');
  }

  private async run(change: () => Promise<void>, then: string): Promise<void> {
    if (this.saving()) return;
    this.saving.set(true);
    this.problem.set('');
    try {
      await change();
      await this.lead(() => ({ commands: [then], extras: { replaceUrl: true } }));
    } catch (error) {
      console.warn('the preparation was not reset', error);
      const kept = error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION;
      this.problem.set(this.i18n.t(kept ? 'schoolyear.reset.notEmpty' : 'schoolyear.notSaved'));
      if (kept) await this.load();
    } finally {
      this.saving.set(false);
    }
  }

  private async load(): Promise<void> {
    try {
      const year = await this.api.preparation();
      if (!year) {
        await this.lead(() => ({ commands: ['/school-year'], extras: { replaceUrl: true } }));
        return;
      }
      this.counts.set(await this.api.previewReset(year.yearId));
      this.year.set(year);
    } catch (error) {
      console.warn('the preparation did not load', error);
      this.failed.set(true);
    }
  }
}
