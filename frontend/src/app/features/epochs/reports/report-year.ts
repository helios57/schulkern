import { ChangeDetectionStrategy, Component, computed, inject, input, linkedSignal } from '@angular/core';
import { TargetStanding, YearReport } from '../../../../gen/schulkern/epochs/v1/reports';
import { I18n } from '../../../core/i18n/i18n';
import { FormattedBox } from '../../../core/formatted-box';
import { Icon } from '../../../ui/icon';
import { amount, subjectBars, uncountedOf } from './report';
import { ReportTiles } from './report-tiles';
import { epochBars, hasStarted, shareText, yearLists, yearTiles } from './year';

/**
 * The view *Schuljahr* of the reports (board Reports, slices 2G.2, 2G.7; REQ-CUST-ACAD-019; UJ-02.S12, S118, UJ-15.S69), in the colours of the school: the
 * sums of the epochs that have started, one bar per epoch, the sums by subject in the colours of the subjects, and per epoch every module with its weekly hours in the column of its
 * status and the percentage completed; at the end the percentage of the year.
 */
@Component({
  selector: 'sk-report-year',
  imports: [FormattedBox, Icon, ReportTiles],
  templateUrl: './report-year.html',
  host: { class: 'sk-vstack sk-rp-year' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReportYear {
  protected readonly i18n = inject(I18n);
  readonly report = input.required<YearReport>();

  protected readonly byModules = computed(() => !!this.report().figures?.byModules);
  protected readonly tiles = computed(() => yearTiles(this.i18n, this.report()));
  protected readonly bars = computed(() => epochBars(this.i18n, this.report()));
  protected readonly subjects = computed(() => subjectBars(this.i18n, this.report().subjects, this.byModules()));
  protected readonly lists = computed(() =>
    yearLists(this.i18n, this.report(), (e) => e.uncounted.map((u) => uncountedOf(this.i18n, u))),
  );
  /** The epochs whose list is open: those that have started, below each other, until the person closes one. A live update keeps the choice. */
  protected readonly opened = linkedSignal<string, ReadonlySet<number>>({
    source: () =>
      this.report()
        .epochs.filter(hasStarted)
        .map((e) => e.epoch?.number ?? 0)
        .join(' '),
    computation: (started) => new Set(started.split(' ').map(Number)),
  });
  protected readonly percent = computed(() => {
    const f = this.report().figures;
    return f?.modules ? `${f.percent} %` : '–';
  });
  protected readonly amount = computed(() => {
    const f = this.report().figures;
    return f ? amount(this.i18n, f) : '';
  });
  protected readonly shareText = computed(() => {
    const f = this.report().figures;
    return f ? shareText(this.i18n, f) : '';
  });
  protected readonly under = TargetStanding.TARGET_STANDING_UNDER;

  protected toggle(n: number): void {
    const next = new Set(this.opened());
    if (!next.delete(n)) next.add(n);
    this.opened.set(next);
  }
}
