import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { YearReportOverview } from '../../../gen/schulkern/learning/v1/year_report';
import { FormattedBox } from '../../core/formatted-box';

/**
 * What is enclosed with a report (boards YearReport, YearReportFamily; slices 6B.6, 9B.52; REQ-CUST-ACAD-078; UJ-02.S98, S128): the table of the year's
 * modules, for each epoch the weekly hours of every module in the column of how it ended, with the explanation of the school; before it the figures of
 * the year when the whole evaluation is enclosed. Its words are those of the report, in the language of the report.
 */
@Component({
  selector: 'sk-yr-overview',
  imports: [FormattedBox],
  template: `
    @let o = overview();
    @if (o.evaluation; as x) {
      <dl class="sk-kv" data-e2e="yr.overview.figures">
        @for (f of x.figures; track $index) {
          <dt>{{ f.label }}</dt>
          <dd class="sk-num">
            <span class="sk-strong">{{ f.value }}</span>
            @if (f.text) {
              · {{ f.text }}
            }
          </dd>
        }
      </dl>
      <h4 class="sk-sm sk-strong sk-m0">{{ x.epochsTitle }}</h4>
      <ul class="sk-yr-bars" data-e2e="yr.overview.epochs">
        @for (e of x.epochs; track $index) {
          <li>
            <span class="sk-min0"
              ><span class="sk-strong sk-block">{{ e.name }}</span
              ><span class="sk-xs sk-muted sk-num">{{ e.days }}</span></span
            >
            <span class="sk-num"
              ><span class="sk-block">{{ e.first }}</span
              ><span class="sk-xs sk-muted">{{ e.second }}</span></span
            >
            @if (e.length) {
              <span class="sk-bar" aria-hidden="true"
                ><span class="sk-bar-track" [style.width.%]="e.length / 10"
                  ><span class="sk-bar-fill" [style.width.%]="e.done / 10"></span></span
              ></span>
            }
          </li>
        }
      </ul>
      @if (x.subjects.length > 0) {
        <h4 class="sk-sm sk-strong sk-m0">{{ x.subjectsTitle }}</h4>
        <ul class="sk-yr-bars" data-e2e="yr.overview.subjects">
          @for (b of x.subjects; track $index) {
            <li>
              <span class="sk-min0">{{ b.name }}</span>
              <span class="sk-num">{{ b.value }}</span>
              <span class="sk-bar" aria-hidden="true"
                ><span class="sk-bar-track" [style.width.%]="b.track / 10"
                  ><span class="sk-bar-fill" [style.width.%]="b.fill / 10"></span></span
              ></span>
            </li>
          }
        </ul>
      }
      <h4 class="sk-sm sk-strong sk-m0">{{ x.modulesTitle }}</h4>
    }
    <p class="sk-xs sk-muted sk-m0">{{ o.note }}</p>
    @if (o.explanation; as text) {
      <sk-formatted-box [text]="text" />
    }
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
