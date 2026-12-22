import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { ReportState, StatisticsPeriod } from '../../../../gen/schulkern/epochs/v1/reports';
import { I18n } from '../../../core/i18n/i18n';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { date } from '../teacher/offering-labels';
import { counted, yearLabel } from './report';

/** A day as a number that sorts: 20261218; 0 for none. */
const sortable = (d: LocalDate | undefined): number => (d ? d.year * 10000 + d.month * 100 + d.day : 0);

/**
 * The period of a statistics (board CoachReports): *Epoche* or *Schuljahr*, the epoch, its days, and whether the figures are preliminary; for the
 * coachees and for the whole school.
 */
@Component({
  selector: 'sk-period-bar',
  imports: [Chip, Icon],
  templateUrl: './period-bar.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PeriodBar {
  protected readonly i18n = inject(I18n);
  readonly data = input.required<StatisticsPeriod | undefined>();
  readonly state = input.required<ReportState | undefined>();
  readonly asOf = input.required<LocalDate | undefined>();
  readonly year = input.required<boolean>();
  /** How many completions are still open. */
  readonly open = input.required<number>();
  readonly yearPick = output<boolean>();
  readonly epochPick = output<string>();

  protected readonly epochs = computed(() => this.data()?.epochs ?? []);
  protected readonly epochId = computed(() => this.data()?.epochId ?? '');
  private readonly current = computed(() => this.epochs().find((e) => e.id === this.epochId()));
  protected readonly period = computed(() => {
    const e = this.current();
    if (!e) return yearLabel(this.i18n, this.data()?.yearFirst, this.data()?.yearLast);
    return this.i18n.t('reports.period', {
      n: e.number,
      from: date(e.dates?.firstDay, false),
      to: date(e.dates?.lastDay, true),
    });
  });
  protected readonly planned = computed(() => this.state() === ReportState.REPORT_STATE_PLANNED);
  protected readonly preliminary = computed(() =>
    this.state() === ReportState.REPORT_STATE_RUNNING ? date(this.asOf(), true) : '',
  );
  /** What preliminary figures count: which epochs of the year, or how many completions of the epoch are open. */
  protected readonly text = computed(() => {
    const e = this.current();
    if (e)
      return this.open() === 0
        ? this.i18n.t('reports.stat.prelim.none', { epoch: e.number, day: date(e.dates?.lastDay, true) })
        : counted(this.i18n, 'reports.stat.prelim.epoch', this.open(), {
            epoch: e.number,
            day: date(e.dates?.lastDay, true),
          });
    const started = this.epochs().filter((x) => sortable(x.dates?.firstDay) <= sortable(this.asOf()));
    const from = started[0]?.number ?? 1;
    const to = started.at(-1)?.number ?? from;
    const span =
      from === to ? this.i18n.t('reports.epoch', { n: from }) : this.i18n.t('reports.epochs.span', { from, to });
    return this.i18n.t('reports.prelim.year', { span });
  });
}
