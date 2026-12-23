import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { YearReportOverview } from '../../../gen/schulkern/learning/v1/year_report';

/**
 * The enclosed table of the year's modules (boards YearReport, YearReportFamily; slice 6B.6; REQ-CUST-ACAD-078; UJ-02.S98): for each epoch the weekly
 * hours of every module in the column of how it ended. Its words are those of the report, in the language of the report.
 */
@Component({
  selector: 'sk-yr-overview',
  template: `
    @let o = overview();
    <p class="sk-xs sk-muted sk-m0">{{ o.note }}</p>
    @for (e of o.epochs; track $index) {
      <table class="sk-yr-table" data-e2e="yr.overview.epoch">
        <caption class="sk-sm sk-strong">
          {{
            e.name
          }}
        </caption>
        <thead>
          <tr>
            <th scope="col">{{ o.columns[0] }}</th>
            @for (c of o.columns.slice(2); track $index) {
              <th scope="col" class="sk-num">{{ c }}</th>
            }
          </tr>
        </thead>
        <tbody>
          @for (r of e.rows; track $index) {
            <tr data-e2e="yr.overview.row">
              <th scope="row">
                <span class="sk-block">{{ r.module }}</span>
                @if (r.subject) {
                  <span class="sk-xs sk-muted sk-block">{{ r.subject }}</span>
                }
              </th>
              @for (c of r.cells; track $index) {
                <td class="sk-num">{{ c }}</td>
              }
            </tr>
          }
        </tbody>
        <tfoot>
          <tr>
            <td></td>
            @for (c of e.sums; track $index) {
              <td class="sk-num sk-strong">{{ c }}</td>
            }
          </tr>
        </tfoot>
      </table>
      <p class="sk-sm sk-m0" data-e2e="yr.overview.share">{{ e.share }}</p>
    }
    <p class="sk-sm sk-strong sk-m0" data-e2e="yr.overview.total">{{ o.total }}</p>
  `,
  host: { class: 'sk-vstack', '[attr.lang]': 'language()', 'data-e2e': 'yr.overview' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OverviewTable {
  readonly overview = input.required<YearReportOverview>();
  readonly language = input.required<string>();
}
