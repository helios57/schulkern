import { ChangeDetectionStrategy, Component, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { PreviewYearRemovalResponse, YearPreparation } from '../../../gen/schulkern/core/v1/school_year';
import { Button } from '../../ui/button';
import { BackLink } from '../back-link';
import { I18n } from '../i18n/i18n';
import { injectOwnNavigation } from '../own-navigation';
import { SchoolYearApi } from './school-year.api';

/**
 * *Schuljahr entfernen* (board Rollover, slice 11A.2b; UJ-07.E27), for the school admin: a year in which nothing is planned goes, with its holidays. The
 * page follows what others change meanwhile, and only what was shown goes.
 */
@Component({
  selector: 'sk-year-remove-page',
  imports: [RouterLink, BackLink, Button],
  templateUrl: './remove.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearRemovePage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SchoolYearApi);
  private readonly lead = injectOwnNavigation();

  protected readonly year = signal<YearPreparation | null>(null);
  protected readonly counts = signal<PreviewYearRemovalResponse | null>(null);
  protected readonly failed = signal(false);
  protected readonly saving = signal(false);
  protected readonly problem = signal('');

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  protected async remove(): Promise<void> {
    if (this.saving()) return;
    this.saving.set(true);
    this.problem.set('');
    try {
      await this.api.remove(this.year()!.yearId, this.counts()!.state);
      await this.lead(() => ({ commands: ['/settings'], extras: { replaceUrl: true } }));
    } catch (error) {
      console.warn('the year was not removed', error);
      const code = error instanceof GrpcError ? error.code : undefined;
      this.problem.set(
        this.i18n.t(
          code === GrpcStatus.FAILED_PRECONDITION
            ? 'schoolyear.remove.notEmpty'
            : code === GrpcStatus.ABORTED
              ? 'schoolyear.remove.stale'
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
      const counts = year && (await this.api.previewRemoval(year.yearId));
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
