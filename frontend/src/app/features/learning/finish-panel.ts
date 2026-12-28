import { NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  ElementRef,
  Injector,
  computed,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import { GrpcStatus } from 'nggorpc';
import { focusAfterRender } from '../../core/focus';
import {
  PreviewYearReportResponse,
  YearReport,
  YearReportEndGap,
  YearReportField,
  YearReportGap,
} from '../../../gen/schulkern/learning/v1/year_report';
import { zurichTime } from '../../core/format/zurich-time';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate, value } from '../../core/people/labels';
import { saveFile } from '../../core/save-file';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import type { Held } from './held';
import { fieldName, keyText, namesText } from './labels';
import { LearningApi, refusalOf } from './learning.api';
import { Leaving } from './leave';

/** The most characters of the reason for an exception. */
const MAX_REASON = 500;

const FAILED = {
  save: 'learning.failed.save',
  away: 'learning.failed.away',
  load: 'learning.failed.preview',
  unreadable: 'learning.finish.unreadable',
} as const;

/** What is missing at the end of a report. */
const END_GAPS: Partial<Record<YearReportEndGap, I18nKey>> = {
  [YearReportEndGap.YEAR_REPORT_END_GAP_DATE]: 'learning.finish.end.date',
  [YearReportEndGap.YEAR_REPORT_END_GAP_LEADERSHIP]: 'learning.finish.end.leadership',
  [YearReportEndGap.YEAR_REPORT_END_GAP_COACH]: 'learning.finish.end.coach',
};

/**
 * *Fertigstellen* of a report (board YearReport; slice 6B.3; REQ-CUST-ACAD-075; UJ-02.S93, E87): the preview as a PDF, then a question that says who
 * will read it from when, and asks for a reason while something is empty. What is finished is what the preview showed: when the report
 * changed since, nothing is finished and the preview is offered again. Words that are still being typed are saved first.
 */
@Component({
  selector: 'sk-yr-finish',
  imports: [Button, Icon, NgTemplateOutlet],
  templateUrl: './finish-panel.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FinishPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly leaving = inject(Leaving);
  private readonly document = inject(DOCUMENT);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  protected readonly value = value;
  protected readonly failed = FAILED;

  readonly held = input.required<Held<YearReport>>();
  readonly report = input.required<YearReport>();
  /** The report is being finished: the page then goes on to what is finished. */
  readonly finishing = output<boolean>();

  /** The question on the screen, or that the report is not the one of the preview any more. */
  protected readonly asking = signal<'' | 'finish' | 'stale'>('');
  /** While the question stands nobody writes on the page: what she finishes is what she sees. */
  readonly locks = computed(() => this.asking() === 'finish');
  protected readonly plan = signal<PreviewYearReportResponse | undefined>(undefined);
  protected readonly reason = signal('');
  protected readonly noReason = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal<'' | keyof typeof FAILED>('');
  /** Whose signature does not open. */
  protected readonly signer = signal('');
  protected readonly tooLong = computed(() => [...this.reason().trim()].length > MAX_REASON);
  protected readonly max = MAX_REASON;
  /** The checksum of the preview she read, and the version of each field then. */
  private seen = '';
  private seenFields = new Map<string, bigint>();
  /** Who changed what since: "Ruth Ammann hat «Schlusssatz» um 14:06 geändert."; empty when it was no field. */
  protected readonly changed = signal('');

  protected readonly readers = computed(() => {
    const p = this.plan();
    if (!p) return '';
    if (p.readers.length === 0) return this.i18n.t('learning.finish.nobody');
    const names = namesText(this.i18n, p.readers);
    const one = p.readers.length === 1;
    if (!p.visibleFrom) return this.i18n.t(one ? 'learning.finish.now.one' : 'learning.finish.now.other', { names });
    const date = numericDate(p.visibleFrom);
    return this.i18n.t(one ? 'learning.finish.from.one' : 'learning.finish.from.other', { names, date });
  });

  /** What becomes of the earlier version: with a day ahead the family reads nothing until then. */
  protected readonly withdraws = computed(() => {
    const p = this.plan();
    if (!p?.withdrawsEarlier) return '';
    return p.visibleFrom
      ? this.i18n.t('learning.finish.withdraws.until', { date: numericDate(p.visibleFrom) })
      : this.i18n.t('learning.finish.withdraws');
  });

  protected gapText(g: YearReportGap): string {
    const end = END_GAPS[g.end];
    if (end) return this.i18n.t(end);
    const name = g.responsible.length > 0 ? `${g.name} (${g.responsible.join(', ')})` : g.name;
    const what = g.feedback ? 'learning.finish.feedback' : g.draft ? 'learning.finish.draft' : 'learning.finish.empty';
    return this.i18n.t(what, { name });
  }

  /** The report as it would be finished now, with everything on the page saved; undefined when she stays or it did not load. */
  private async look(): Promise<PreviewYearReportResponse | undefined> {
    if (this.busy()) return undefined;
    this.error.set('');
    if (!this.api.connected()) {
      this.error.set('away');
      return undefined;
    }
    this.busy.set(true);
    try {
      if (!(await this.leaving.mayLeave())) return undefined;
      const { studentId, academicYearId } = this.report();
      // A choice that is still being saved belongs to what she finishes. What stands on the page then is what a later change is compared with.
      await this.held().idle();
      await this.held().reload();
      return await this.api.preview(studentId, academicYearId);
    } catch (error) {
      console.warn('the preview did not load', error);
      this.fail(refusalOf(error).message, 'load');
      return undefined;
    } finally {
      this.busy.set(false);
    }
  }

  protected async preview(): Promise<void> {
    const p = await this.look();
    if (!p) return;
    const again = this.asking() === 'stale';
    this.saw(p);
    this.asking.set('');
    const r = this.report();
    const fileName = this.i18n.t('learning.finish.draftFile', { title: r.title, name: `${r.firstName} ${r.lastName}` });
    saveFile(this.document, { data: p.pdf, contentType: 'application/pdf', fileName });
    // The dialog she clicked in is gone: the way on is the button that asks.
    if (again) this.focusOn('yr.finish.open');
  }

  protected async ask(): Promise<void> {
    const p = await this.look();
    if (!p) return;
    this.plan.set(p);
    this.noReason.set(false);
    if (this.seen && this.seen !== p.contentSha256) await this.stale();
    else {
      this.saw(p);
      this.asking.set('finish');
    }
    this.focusOn('yr.finish.title');
  }

  private saw(p: PreviewYearReportResponse): void {
    this.seen = p.contentSha256;
    this.seenFields = new Map(this.fields().map((f) => [keyText(f.key), f.rowVersion]));
  }

  private fields(): YearReportField[] {
    return (this.held().value() ?? this.report()).sections.flatMap((s) => s.fields);
  }

  /** The report is another one than she saw: it says which field changed last, and by whom. */
  private async stale(): Promise<void> {
    await this.held()
      .reload()
      .catch((error: unknown) => console.warn('the report did not load', error));
    const last = this.fields()
      .filter(
        (f) =>
          f.updatedAt && this.seenFields.has(keyText(f.key)) && this.seenFields.get(keyText(f.key)) !== f.rowVersion,
      )
      .sort((a, b) => b.updatedAt!.getTime() - a.updatedAt!.getTime())[0];
    this.changed.set(
      last?.updatedByName
        ? this.i18n.t('learning.finish.changed', {
            name: last.updatedByName,
            field: fieldName(this.i18n, last),
            time: zurichTime(last.updatedAt!.toISOString()),
          })
        : this.i18n.t('learning.finish.stale'),
    );
    this.asking.set('stale');
  }

  protected cancel(): void {
    this.asking.set('');
    this.focusOn('yr.finish.open');
  }

  protected async finish(): Promise<void> {
    const p = this.plan();
    if (!p || this.busy() || this.tooLong()) return;
    const asks = p.gaps.length > 0 || p.notRead;
    const overrideReason = asks ? this.reason().trim() : '';
    if (asks && !overrideReason) {
      this.noReason.set(true);
      this.focusOn('yr.finish.reason');
      return;
    }
    this.error.set('');
    if (!this.api.connected()) {
      this.error.set('away');
      return;
    }
    this.busy.set(true);
    const { studentId, academicYearId } = this.report();
    const { contentSha256, visibleFrom, withdrawsEarlier } = p;
    try {
      // Words that still wait belong to the report: they are saved first, or she lets them go herself.
      if (!(await this.leaving.mayLeave())) return;
      this.finishing.emit(true);
      await this.held().act(() =>
        this.api.finish({ studentId, academicYearId, contentSha256, visibleFrom, overrideReason, withdrawsEarlier }),
      );
    } catch (error) {
      this.finishing.emit(false);
      console.warn('the report was not finished', error);
      const refusal = refusalOf(error);
      // Somebody wrote in it since: she looks at it again.
      if (refusal.code === GrpcStatus.ABORTED || refusal.message === 'gaps') await this.stale();
      else this.fail(refusal.message, 'save');
    } finally {
      this.busy.set(false);
    }
  }

  /** Already the preview is refused when the signature does not open: it says whose, because that person alone can store it again. */
  private fail(refusal: string, otherwise: 'load' | 'save'): void {
    const [why, name] = refusal.split(':', 2);
    this.signer.set(name ?? '');
    this.error.set(why === 'unreadable' ? 'unreadable' : otherwise);
  }

  private focusOn(e2e: string): void {
    focusAfterRender(this.injector, this.host, `[data-e2e="${e2e}"]`);
  }
}
