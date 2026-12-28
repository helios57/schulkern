import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  ElementRef,
  afterNextRender,
  computed,
  inject,
  input,
  signal,
} from '@angular/core';
import { YearReport, YearReportVersion } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { zurichDay, zurichTime } from '../../core/format/zurich-time';
import { numericDate } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { saveFile } from '../../core/save-file';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { YearReportArticle } from './article';
import type { Held } from './held';
import { LearningApi } from './learning.api';
import { ReadingNotes } from './reading-notes';

const FAILED = {
  save: 'learning.failed.save',
  away: 'learning.failed.away',
  load: 'learning.failed.file',
} as const;

/**
 * A finished report for the staff (board YearReport, *Fertig*; slice 6B.3; REQ-CUST-ACAD-075; UJ-02.S93, S95, E87): the text as it was finished, its
 * version, from when the family reads it, the PDF, and for the coach and the school admin the way to a correction. Nothing on it can be
 * changed.
 */
@Component({
  selector: 'sk-yr-finished',
  imports: [Button, Chip, Icon, ReadingNotes, YearReportArticle],
  template: `
    @let v = report().version!;
    <div class="sk-cluster">
      @if (report().correcting) {
        <span skChip tone="primary" data-e2e="yr.finished.correcting"
          ><sk-icon name="edit" />{{ i18n.t('learning.beingCorrected') }}</span
        >
      } @else {
        <span skChip tone="ok"><sk-icon name="check" />{{ i18n.t('learning.finished') }}</span>
      }
      <h2 class="sk-sm sk-m0 sk-min0" tabindex="-1" data-e2e="yr.finished">{{ line() }}</h2>
      @if (v.exception) {
        <span skChip tone="warn" data-e2e="yr.finished.exception"
          ><sk-icon name="alert" />{{ i18n.t('learning.finished.exception') }}</span
        >
      }
    </div>
    @if (report().correcting) {
      <div class="sk-row sk-row--info" role="note" data-e2e="yr.finished.wait">
        <sk-icon name="info" /><span>{{ i18n.t('learning.beingCorrected.text') }}</span>
      </div>
    }
    <div class="sk-cols">
      <sk-yr-article
        class="sk-yr-list"
        [title]="report().textTitle"
        [yearLine]="report().yearLine"
        [language]="report().language"
        [sections]="report().text"
        [overview]="report().overview"
        [end]="report().end"
      />
      <aside class="sk-vstack sk-yr-side" [attr.aria-label]="i18n.t('learning.document')">
        <section class="sk-card sk-vstack" aria-labelledby="yr-t-doc">
          <h2 class="sk-h3 sk-m0" id="yr-t-doc">{{ i18n.t('learning.document') }}</h2>
          <dl class="sk-kv">
            <dt>{{ i18n.t('learning.version') }}</dt>
            <dd class="sk-num" data-e2e="yr.finished.version">{{ v.version }}</dd>
            <dt>{{ i18n.t('learning.forFamily') }}</dt>
            <dd class="sk-num" data-e2e="yr.finished.family">{{ family() }}</dd>
            <dt>{{ i18n.t('learning.checksum') }}</dt>
            <dd class="sk-num sk-yr-sum" data-e2e="yr.finished.sha">{{ v.pdfSha256 }}</dd>
          </dl>
          @if (error(); as e) {
            <p class="sk-error sk-m0" role="alert" data-e2e="yr.finished.error">
              <sk-icon name="alert" />{{ i18n.t(failed[e]) }}
            </p>
          }
          <div class="sk-actions">
            <!-- A version that is being corrected is not handed out any more. -->
            @if (!report().correcting) {
              <button
                skButton
                variant="primary"
                [disabled]="busy()"
                (click)="pdf(v.version)"
                data-e2e="yr.finished.pdf"
              >
                <sk-icon name="download" />{{ i18n.t('learning.finished.pdf') }}
              </button>
            }
            @if (report().canFinish) {
              <button skButton [disabled]="busy()" (click)="correct()" data-e2e="yr.finished.correct">
                {{ i18n.t('learning.correct') }}
              </button>
            }
          </div>
        </section>
        @if (report().withdrawn.length > 0) {
          <section class="sk-card sk-vstack" aria-labelledby="yr-t-wd" data-e2e="yr.withdrawn">
            <h2 class="sk-h3 sk-m0" id="yr-t-wd">{{ i18n.t('learning.withdrawn') }}</h2>
            <p class="sk-help sk-m0">{{ i18n.t('learning.withdrawn.help') }}</p>
            @for (w of report().withdrawn; track w.version) {
              <div class="sk-vstack sk-vstack--tight" data-e2e="yr.withdrawn.version">
                <p class="sk-sm sk-m0">
                  <span class="sk-strong">{{ i18n.t('learning.versionNo', { n: w.version }) }}</span> ·
                  {{ withdrawnText(w) }}
                </p>
                @if (w.opens) {
                  <button
                    skButton
                    class="sk-self-start"
                    [disabled]="busy()"
                    (click)="pdf(w.version)"
                    data-e2e="yr.withdrawn.pdf"
                  >
                    <sk-icon name="download" />{{ i18n.t('learning.withdrawn.pdf', { n: w.version }) }}
                  </button>
                }
              </div>
            }
          </section>
        }
        @if (report().reading?.notes?.length) {
          <sk-yr-reading-notes [notes]="report().reading!.notes" data-e2e="yr.finished.notes" />
        }
      </aside>
    </div>
  `,
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FinishedReport {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly session = inject(SessionStore);
  private readonly document = inject(DOCUMENT);
  protected readonly failed = FAILED;

  readonly held = input.required<Held<YearReport>>();
  readonly report = input.required<YearReport>();
  /** She finished it just now: the focus goes to what became of it. */
  readonly fresh = input(false);
  /** Called once a correction was begun: by then the fields stand here, and this component is gone. */
  readonly onCorrected = input.required<() => void>();

  protected readonly busy = signal(false);
  protected readonly error = signal<'' | keyof typeof FAILED>('');

  protected readonly line = computed(() => {
    const v = this.report().version!;
    return [
      this.i18n.t('learning.versionNo', { n: v.version }),
      numericDate(v.finishedOn),
      ...(v.finishedByName ? [v.finishedByName] : []),
    ].join(' · ');
  });
  protected readonly family = computed(() => {
    const v = this.report().version!;
    const from = v.visibleFrom;
    const reads = this.report().familyReads;
    if (!from) return this.i18n.t(reads > 0 ? 'learning.family.reads' : 'learning.family.never', { n: reads });
    const today = this.session.me()?.today;
    const day = (d: { year: number; month: number; day: number }) => d.year * 10000 + d.month * 100 + d.day;
    const ahead = today !== undefined && day(from) > day(today);
    const text = this.i18n.t(ahead ? 'learning.family.from' : 'learning.family.since', { date: numericDate(from) });
    // After a version was taken back the family counts otherwise, and so does its PDF.
    return v.familyVersion === v.version
      ? text
      : `${text} · ${this.i18n.t('learning.family.number', { n: v.familyVersion })}`;
  });

  constructor() {
    const host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
    afterNextRender(() => {
      if (this.fresh()) host.querySelector<HTMLElement>('[data-e2e="yr.finished"]')?.focus();
    });
  }

  protected withdrawnText(w: YearReportVersion): string {
    const at = w.withdrawnAt!.toISOString();
    const when = `${zurichDay(at)}, ${zurichTime(at)}`;
    return w.withdrawnByName
      ? this.i18n.t('learning.withdrawn.by', { name: w.withdrawnByName, when })
      : this.i18n.t('learning.withdrawn.at', { when });
  }

  protected async pdf(version: number): Promise<void> {
    const r = this.report();
    await this.run('load', async () =>
      saveFile(this.document, await this.api.reportFile(r.studentId, r.academicYearId, version, this.session.view())),
    );
  }

  protected async correct(): Promise<void> {
    if (!this.api.connected()) {
      this.error.set('away');
      return;
    }
    const { studentId, academicYearId, version } = this.report();
    const then = this.onCorrected();
    await this.run('save', async () => {
      await this.held().act(() => this.api.correct(studentId, academicYearId, version!.version));
      then();
    });
  }

  private async run(what: 'save' | 'load', job: () => Promise<unknown>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      await job();
    } catch (error) {
      console.warn('the finished report', error);
      this.error.set(what);
    } finally {
      this.busy.set(false);
    }
  }
}
