import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  ExportFile,
  ExportFormat,
  ExportKind,
  ExportRun,
  GetExportsResponse,
} from '../../../../gen/schulkern/epochs/v1/exports';
import { I18n } from '../../../core/i18n/i18n';
import { monthYear, value, zurichDateTime } from '../../../core/people/labels';
import { ExportCards } from '../../../core/shell/export-cards';
import { PersonCalendars } from '../../../core/people/person-calendars';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { offeringTitle } from '../plan/plan';
import { slotText } from '../teacher/offering-labels';
import { ExportsApi } from './exports.api';
import { saveFile } from './save-file';

/**
 * *Exporte* of the office (board Exports; slice 2E.1, UJ-17.S42, E19, UJ-13.S3): the enrolments of an epoch as CSV (with
 * the warning about people without an external ID and the school admin's override), the participant lists of the
 * offerings as CSV and A4 PDF, and the history of the downloads. The calendars of other people are core's (person-calendars.ts, slice 5A.4).
 */
@Component({
  selector: 'sk-exports-page',
  imports: [Button, Chip, ExportCards, Icon, PersonCalendars, RouterLink],
  templateUrl: './exports.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ExportsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ExportsApi);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly formats = ExportFormat;

  protected readonly data = signal<GetExportsResponse | undefined>(undefined);
  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);
  /** The epoch picked; empty until the first answer names the epoch being planned. */
  protected readonly epochId = signal('');
  protected readonly offeringId = signal('');
  protected readonly reason = signal('');
  protected readonly reasonMissing = signal(false);
  protected readonly busy = signal(false);
  protected readonly note = signal('');
  protected readonly error = signal('');

  protected readonly epochs = computed(() => this.data()?.epochs ?? []);
  protected readonly missing = computed(() => this.data()?.missingExternalIds ?? 0);
  protected readonly offerings = computed(() => this.data()?.offerings ?? []);
  protected readonly picked = computed(() => {
    const list = this.offerings();
    return list.find((o) => o.offering?.id === this.offeringId()) ?? list[0];
  });
  protected readonly history = computed(() => this.data()?.history ?? []);
  protected readonly missingText = computed(() =>
    this.i18n.t(this.missing() === 1 ? 'epochs.exp.enrol.missing.one' : 'epochs.exp.enrol.missing.many', {
      n: this.missing(),
    }),
  );
  protected readonly epochName = computed(() => {
    const e = this.data()?.epoch;
    return e ? this.i18n.t('epochs.name', { n: e.number }) : '';
  });
  protected readonly meta = computed(() => {
    const o = this.picked()?.offering;
    return o
      ? this.i18n.t('epochs.exp.list.meta', {
          when: slotText(this.i18n, o),
          teachers: o.teacherNames.join(', '),
          n: this.picked()?.participants ?? 0,
          code: o.moduleCode,
        })
      : '';
  });

  constructor() {
    effect(() => {
      const id = this.epochId();
      void untracked(() => this.load(id));
    });
  }

  private async load(epochId: string): Promise<void> {
    try {
      const d = await this.api.list(epochId);
      this.data.set(d);
      this.failed.set(false);
      if (!epochId && d.epoch) this.epochId.set(d.epoch.id);
    } catch {
      this.failed.set(true);
    } finally {
      this.loaded.set(true);
    }
  }

  /** Another feature's card has exported something: the history lists it. */
  protected reload(): void {
    void this.load(this.epochId());
  }

  protected pickEpoch(id: string): void {
    this.note.set('');
    this.error.set('');
    this.reason.set('');
    this.reasonMissing.set(false);
    this.offeringId.set('');
    this.epochId.set(id);
  }

  protected title(o: { offering?: Parameters<typeof offeringTitle>[0] }): string {
    return o.offering ? offeringTitle(o.offering) : '';
  }

  protected what(run: ExportRun): string {
    if (run.kind === ExportKind.EXPORT_KIND_MEAL_LINES_CSV) {
      const [year, month] = run.subject.split('-').map(Number);
      return this.i18n.t('epochs.exp.what.mealLines', {
        month: monthYear(this.i18n.locale(), { year: year!, month: month! }),
      });
    }
    const key =
      run.kind === ExportKind.EXPORT_KIND_ENROLMENTS_CSV
        ? 'epochs.exp.what.enrolments'
        : run.kind === ExportKind.EXPORT_KIND_PARTICIPANTS_PDF
          ? 'epochs.exp.what.participantsPdf'
          : run.kind === ExportKind.EXPORT_KIND_TEACHER_YEAR_CSV
            ? run.teacherName
              ? 'epochs.exp.what.teacherYear'
              : 'epochs.exp.what.teacherYear.gone'
            : run.kind === ExportKind.EXPORT_KIND_YEAR_REPORTS_PDF
              ? 'epochs.exp.what.yearReports'
              : 'epochs.exp.what.participantsCsv';
    return this.i18n.t(key, { subject: run.subject, teacher: run.teacherName });
  }

  protected detail(run: ExportRun): string {
    if (run.kind === ExportKind.EXPORT_KIND_YEAR_REPORTS_PDF)
      return this.i18n.t(run.rows === 1 ? 'epochs.exp.history.reports.one' : 'epochs.exp.history.reports.other', {
        n: run.rows,
      });
    return this.i18n.t(
      run.kind === ExportKind.EXPORT_KIND_ENROLMENTS_CSV ||
        run.kind === ExportKind.EXPORT_KIND_TEACHER_YEAR_CSV ||
        run.kind === ExportKind.EXPORT_KIND_MEAL_LINES_CSV
        ? 'epochs.exp.history.rows'
        : 'epochs.exp.history.participants',
      { n: run.rows },
    );
  }

  protected when(run: ExportRun): string {
    return zurichDateTime(run.at);
  }

  /** *CSV* or *PDF (A4 hoch)* of the offering picked under *Teilnehmerlisten*. */
  protected async downloadList(format: ExportFormat): Promise<void> {
    const id = this.picked()?.offering?.id;
    if (!id) return;
    await this.run(() => this.api.participants(id, format));
  }

  /** *Kontrollblatt (A4 hoch)* of the offering picked under *Teilnehmerlisten* (slice 2E.5; UJ-16.S26). */
  protected async downloadControlSheet(): Promise<void> {
    const id = this.picked()?.offering?.id;
    if (!id) return;
    await this.run(() => this.api.controlSheet(id));
  }

  /** *CSV herunterladen* / *Trotzdem exportieren*: without people lacking an external ID at once, else with a reason. */
  protected async downloadEnrolments(): Promise<void> {
    const override = this.missing() > 0;
    const reason = this.reason().trim();
    if (override && !reason) {
      this.reasonMissing.set(true);
      return;
    }
    await this.run(() => this.api.enrolments(this.epochId(), override ? reason : ''));
  }

  private async run(make: () => Promise<ExportFile>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    this.note.set('');
    try {
      const file = await make();
      saveFile(this.document, file);
      this.note.set(this.i18n.t('epochs.exp.done', { file: file.fileName }));
      this.reason.set('');
      this.reasonMissing.set(false);
    } catch (e) {
      if (e instanceof GrpcError && e.message === 'missing_external_id') this.reasonMissing.set(true);
      else if (e instanceof GrpcError && e.code === GrpcStatus.FAILED_PRECONDITION && e.message === 'too_large')
        this.error.set(this.i18n.t('epochs.exp.download.too_large'));
      else this.error.set(this.i18n.t('epochs.exp.download.failed'));
    } finally {
      this.busy.set(false);
    }
    await this.load(this.epochId());
  }
}
