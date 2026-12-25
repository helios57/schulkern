import { ChangeDetectionStrategy, Component, effect, inject, signal, untracked } from '@angular/core';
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
 * empty year can be removed. The numbers follow what others change meanwhile, and only what was shown goes.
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
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  protected async reset(): Promise<void> {
    await this.run(() => this.api.reset(this.year()!.yearId, this.counts()!.state), '/school-year');
  }

  protected async remove(): Promise<void> {
    await this.run(() => this.api.remove(this.year()!.yearId, this.counts()!.state), '/settings');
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
      const code = error instanceof GrpcError ? error.code : undefined;
      this.problem.set(
        this.i18n.t(
          code === GrpcStatus.FAILED_PRECONDITION
            ? 'schoolyear.reset.notEmpty'
            : code === GrpcStatus.ABORTED
              ? 'schoolyear.reset.stale'
              : 'schoolyear.notSaved',
        ),
      );
      this.saving.set(false);
      await this.load();
    }
  }

  private last = 0;
  private async load(): Promise<void> {
    const mine = ++this.last;
    try {
      const year = await this.api.preparation();
      const counts = year && (await this.api.previewReset(year.yearId));
      // A newer answer is on its way, or the page leaves after its own change.
      if (mine !== this.last || this.saving()) return;
      if (!year || !counts) {
        await this.lead(() => ({ commands: ['/school-year'], extras: { replaceUrl: true } }));
        return;
      }
      this.counts.set(counts);
      this.year.set(year);
      this.failed.set(false);
    } catch (error) {
      console.warn('the preparation did not load', error);
      if (mine === this.last) this.failed.set(true);
    }
  }
}
