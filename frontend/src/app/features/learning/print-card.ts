import { ChangeDetectionStrategy, Component, DOCUMENT, computed, inject, input, output, signal } from '@angular/core';
import { YearReportPrint, YearReportPrintState, YearReportRow } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { saveFile } from '../../core/save-file';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { andMore, namesText } from './labels';
import { LearningApi } from './learning.api';

/** What the office chose in the list. */
export interface PrintChoice {
  readonly academicYearId: string;
  readonly siteId: string;
  readonly classId: string;
  readonly templateId: string;
}

/**
 * *Drucken* above the list of the office (board YearReports; slice 6B.3; REQ-CUST-ACAD-075; UJ-02.S95, E97): how many reports of what is chosen are
 * finished and whose are not, and one PDF of all finished ones, which a job makes while she goes on working.
 */
@Component({
  selector: 'sk-yr-print',
  imports: [Button, Icon],
  template: `
    <section class="sk-card sk-vstack" aria-labelledby="yv-t-pr" data-e2e="yr.print">
      <h2 class="sk-h3 sk-m0" id="yv-t-pr">{{ i18n.t('learning.print') }}</h2>
      <p class="sk-sm sk-m0" data-e2e="yr.print.count">{{ count() }}</p>
      @if (error()) {
        <p class="sk-error sk-m0" role="alert" data-e2e="yr.print.error">
          <sk-icon name="alert" />{{ i18n.t(error() === 'load' ? 'learning.failed.file' : 'learning.failed.save') }}
        </p>
      }
      <div role="status">
        @switch (print()?.state) {
          @case (state.YEAR_REPORT_PRINT_STATE_QUEUED) {
            <div class="sk-row sk-row--info" data-e2e="yr.print.making">
              <sk-icon name="clock" /><span
                ><span class="sk-strong">{{ print()!.label }}</span
                ><br />{{ i18n.t('learning.print.making') }}</span
              >
            </div>
          }
          @case (state.YEAR_REPORT_PRINT_STATE_READY) {
            @if (print()!.outdated) {
              <div class="sk-banner" data-e2e="yr.print.outdated">
                <sk-icon name="alert" />
                <div class="sk-grow sk-min0 sk-vstack sk-vstack--tight">
                  <p class="sk-m0">
                    <span class="sk-strong">{{ print()!.label }}</span><br />{{ i18n.t('learning.print.outdated') }}
                  </p>
                  <button
                    skButton
                    variant="primary"
                    class="sk-self-start"
                    [disabled]="busy()"
                    (click)="again()"
                    data-e2e="yr.print.renew"
                  >
                    {{ i18n.t('learning.print.renew') }}
                  </button>
                </div>
              </div>
            } @else {
              <div class="sk-row sk-row--info sk-yr-ready" data-e2e="yr.print.ready">
                <sk-icon name="check" /><span class="sk-grow"
                  ><span class="sk-strong" data-e2e="yr.print.label">{{ print()!.label }}</span
                  ><br />{{ ready() }}
                  @if (leftOut(); as names) {
                    <span class="sk-block" data-e2e="yr.print.leftOut">{{ names }}</span>
                  }
                </span>
                <button skButton variant="primary" [disabled]="busy()" (click)="open()" data-e2e="yr.print.open">
                  {{ i18n.t('learning.print.open') }}
                </button>
              </div>
            }
          }
          @case (state.YEAR_REPORT_PRINT_STATE_FAILED) {
            <div class="sk-banner" data-e2e="yr.print.failed">
              <sk-icon name="alert" />
              <div class="sk-grow sk-min0 sk-vstack sk-vstack--tight">
                <p class="sk-m0">
                  <span class="sk-strong">{{ i18n.t('learning.print.failed') }}</span><br />{{ print()!.label }}
                </p>
                @if (leftOut(); as names) {
                  <p class="sk-m0" data-e2e="yr.print.leftOut">{{ names }}</p>
                }
                <button
                  skButton
                  variant="primary"
                  class="sk-self-start"
                  [disabled]="busy()"
                  (click)="again()"
                  data-e2e="yr.print.again"
                >
                  {{ i18n.t('learning.print.again') }}
                </button>
              </div>
            </div>
          }
        }
      </div>
      @if (offered()) {
        <button
          skButton
          [variant]="print() ? 'default' : 'primary'"
          class="sk-self-start"
          [disabled]="busy()"
          (click)="ask()"
          data-e2e="yr.print.all"
        >
          <sk-icon name="file" />{{ i18n.t('learning.print.all') }}
        </button>
        <p class="sk-xs sk-muted sk-m0">{{ i18n.t('learning.print.help') }}</p>
      }
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PrintCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly document = inject(DOCUMENT);
  protected readonly state = YearReportPrintState;

  /** The reports of the list as it is filtered. */
  readonly rows = input.required<readonly YearReportRow[]>();
  readonly choice = input.required<PrintChoice>();
  /** The last print she asked for. */
  readonly print = input.required<YearReportPrint | undefined>();
  /** She asked for one: the list reads again. */
  readonly asked = output<void>();

  protected readonly busy = signal(false);
  protected readonly error = signal<'' | 'save' | 'load'>('');
  protected readonly finished = computed(() => this.rows().filter((r) => r.finished));
  /** While one is being made the button would only give the same again. */
  protected readonly offered = computed(
    () => this.finished().length > 0 && this.print()?.state !== YearReportPrintState.YEAR_REPORT_PRINT_STATE_QUEUED,
  );
  protected readonly count = computed(() => {
    const n = this.finished().length;
    const done = this.i18n.t(
      n === 0 ? 'learning.print.none' : n === 1 ? 'learning.print.count.one' : 'learning.print.count.other',
      { n },
    );
    const open = this.rows().filter((r) => !r.finished);
    if (open.length === 0) return done;
    return `${done} ${this.i18n.t('learning.print.open.names', {
      names: andMore(
        this.i18n,
        open.map((r) => r.name),
      ),
    })}`;
  });
  protected readonly ready = computed(() => {
    const n = this.print()?.reports ?? 0;
    return this.i18n.t(n === 1 ? 'learning.print.ready.one' : 'learning.print.ready.other', { n });
  });

  /** Whose report is not in the PDF: all of them, because each is printed another way. */
  protected readonly leftOut = computed(() => {
    const names = this.print()?.leftOut ?? [];
    return names.length > 0 ? this.i18n.t('learning.print.leftOut', { names: namesText(this.i18n, names) }) : '';
  });

  protected ask(): Promise<void> {
    return this.request(this.choice());
  }

  /** The print that could not be made, or is out of date, once more, whatever the list shows by now. */
  protected again(): Promise<void> {
    const { siteId, classId, templateId } = this.print()!;
    return this.request({ academicYearId: this.choice().academicYearId, siteId, classId, templateId });
  }

  private request(choice: PrintChoice): Promise<void> {
    return this.run('save', async () => {
      await this.api.requestPrint(choice, this.print()?.printId ?? '');
      this.asked.emit();
    });
  }

  protected async open(): Promise<void> {
    await this.run('load', async () => saveFile(this.document, await this.api.printFile(this.print()!.printId)));
    // It may be out of date since she looked: the list says so.
    if (this.error()) this.asked.emit();
  }

  private async run(what: 'save' | 'load', job: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      await job();
    } catch (error) {
      console.warn('the print', error);
      this.error.set(what);
    } finally {
      this.busy.set(false);
    }
  }
}
