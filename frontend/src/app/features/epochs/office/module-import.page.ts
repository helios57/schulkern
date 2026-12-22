import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import {
  CatalogImportCounts,
  CatalogImportIssue,
  CatalogImportRun,
  CatalogImportStatus,
} from '../../../../gen/schulkern/epochs/v1/catalog_import';
import { StepUpCancelled } from '../../../core/auth/step-up';
import { I18n } from '../../../core/i18n/i18n';
import { zurichDateTime } from '../../../core/people/labels';
import { ChosenFile, MAX_FILE_BYTES, kilobytes, readChosen } from '../../../core/people/roster.api';
import { BackLink } from '../../../core/back-link';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { CATALOG_FILES, CatalogImportApi, problemKeys } from './catalog-import.api';

type Step = 1 | 2 | 3;
type FileName = (typeof CATALOG_FILES)[number]['file'];

/**
 * The one-time import of the existing modules and offerings in three steps (board ModuleImport, UJ-17.S48, E23, E24): the two
 * files are chosen and read in the browser (rows, size, separator); the dry run shows the counts and every problem by file,
 * line, column and what to do, and changes nothing; the commit creates the rows in one transaction and shows its stored
 * report. A file may be given alone. The step buttons go back without losing the files.
 */
@Component({
  selector: 'sk-module-import-page',
  imports: [RouterLink, Button, Chip, Icon, BackLink],
  templateUrl: './module-import.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ModuleImportPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CatalogImportApi);
  protected readonly files = CATALOG_FILES;

  protected readonly step = signal<Step>(1);
  protected readonly chosen = signal<Partial<Record<FileName, ChosenFile>>>({});
  /** The run on screen: a dry run, or a committed one. */
  protected readonly run = signal<CatalogImportRun | null>(null);
  /** The newest committed run, retrievable from step 1. */
  protected readonly latest = signal<CatalogImportRun | null>(null);
  protected readonly busy = signal(false);
  /** A dry run was asked for without any file. */
  protected readonly needFile = signal(false);
  protected readonly problem = signal<'failed' | 'tooLarge' | null>(null);

  protected readonly ready = computed(() => CATALOG_FILES.some((f) => this.chosen()[f.file]));
  protected readonly committed = computed(
    () => this.run()?.status === CatalogImportStatus.CATALOG_IMPORT_STATUS_APPLIED,
  );
  protected readonly steps = computed(() =>
    (['epochs.import.step.files', 'epochs.import.step.check', 'epochs.import.step.commit'] as const).map((key, i) => {
      const n = (i + 1) as Step;
      const run = this.run();
      const open = n === 1 || (n === 2 && run !== null) || (n === 3 && run?.committable === true);
      return {
        n,
        key,
        current: n === this.step(),
        done: (n < this.step() || (n === 3 && this.committed())) && n !== this.step(),
        open,
      };
    }),
  );

  constructor() {
    this.api.latest().then(
      (run) => this.latest.set(run ?? null),
      (error: unknown) => console.warn('the newest catalog report did not load', error),
    );
  }

  protected file(name: FileName): ChosenFile | undefined {
    return this.chosen()[name];
  }

  protected fileLine(f: ChosenFile): string {
    return this.i18n.t(f.rows === 1 ? 'epochs.import.read.one' : 'epochs.import.read.other', {
      n: f.rows,
      kb: kilobytes(f.bytes.length),
      separator: f.separator,
    });
  }

  protected columnLabel(file: (typeof CATALOG_FILES)[number], column: string): string {
    return (file.optional as readonly string[]).includes(column)
      ? this.i18n.t('epochs.import.optional', { column })
      : column;
  }

  protected async pick(name: FileName, input: HTMLInputElement): Promise<void> {
    const picked = input.files?.[0];
    input.value = '';
    if (picked) await this.take(name, picked);
  }

  protected async drop(name: FileName, event: DragEvent): Promise<void> {
    event.preventDefault();
    const picked = event.dataTransfer?.files[0];
    if (picked) await this.take(name, picked);
  }

  protected over(event: DragEvent): void {
    event.preventDefault();
  }

  private async take(name: FileName, picked: File): Promise<void> {
    if (picked.size > MAX_FILE_BYTES) {
      this.problem.set('tooLarge');
      return;
    }
    const bytes = new Uint8Array(await picked.arrayBuffer());
    this.problem.set(null);
    this.needFile.set(false);
    this.chosen.update((c) => ({ ...c, [name]: readChosen(name, bytes) }));
    // New files make the shown dry run stale.
    this.run.set(null);
  }

  protected remove(name: FileName): void {
    this.chosen.update((c) => {
      const next = { ...c };
      delete next[name];
      return next;
    });
    this.run.set(null);
  }

  /** The file's template: the header line of its columns, to fill in. */
  protected template(file: (typeof CATALOG_FILES)[number]): string {
    return 'data:text/csv;charset=utf-8,' + encodeURIComponent(file.columns.join(';') + '\n');
  }

  private bytes(name: FileName): Uint8Array {
    return this.chosen()[name]?.bytes ?? new Uint8Array();
  }

  protected async dryRun(): Promise<void> {
    if (!this.ready()) {
      this.needFile.set(true);
      return;
    }
    await this.call(async () => {
      this.run.set(await this.api.dryRun(this.bytes('modules.csv'), this.bytes('offerings.csv')));
      this.step.set(2);
    });
  }

  protected async commit(): Promise<void> {
    const run = this.run();
    if (!run) return;
    await this.call(async () => {
      const done = await this.api.apply(run.id, this.bytes('modules.csv'), this.bytes('offerings.csv'));
      this.run.set(done);
      this.latest.set(done);
      this.step.set(3);
    });
  }

  private async call(work: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.problem.set(null);
    try {
      await work();
    } catch (error: unknown) {
      // Abbrechen at the step-up keeps the dry run as it is.
      if (error instanceof StepUpCancelled) return;
      console.warn('the catalog import failed', error);
      this.problem.set('failed');
    } finally {
      this.busy.set(false);
    }
  }

  protected go(step: Step): void {
    if (this.steps()[step - 1]!.open) this.step.set(step);
  }

  /** The stored report of the newest commit. */
  protected showLatest(): void {
    const latest = this.latest();
    if (!latest) return;
    this.run.set(latest);
    this.step.set(3);
  }

  protected restart(): void {
    this.chosen.set({});
    this.run.set(null);
    this.needFile.set(false);
    this.step.set(1);
  }

  protected when(at: Date | undefined): string {
    return zurichDateTime(at);
  }

  /** The counts as the page's groups show them (a file that was not given has none). */
  protected groups(r: CatalogImportRun) {
    return [
      { key: 'epochs.import.group.modules' as const, file: 'modules.csv', c: r.modules, id: 'modules' },
      { key: 'epochs.import.group.offerings' as const, file: 'offerings.csv', c: r.offerings, id: 'offerings' },
    ].filter((g): g is typeof g & { c: CatalogImportCounts } => g.c !== undefined);
  }

  protected line(c: CatalogImportCounts): string {
    return this.i18n.t('epochs.import.line', { new: c.created, existing: c.existing, errors: c.errors });
  }

  protected total(r: CatalogImportRun): string {
    const sum = (k: 'created' | 'existing' | 'errors') => (r.modules?.[k] ?? 0) + (r.offerings?.[k] ?? 0);
    return this.i18n.t('epochs.import.line', { new: sum('created'), existing: sum('existing'), errors: sum('errors') });
  }

  /** How many rows had a problem and how many were skipped as already there. */
  protected errors(r: CatalogImportRun): number {
    return (r.modules?.errors ?? 0) + (r.offerings?.errors ?? 0);
  }

  protected skipped(r: CatalogImportRun): number {
    return (r.modules?.existing ?? 0) + (r.offerings?.existing ?? 0);
  }

  protected isSkip(i: CatalogImportIssue): boolean {
    return i.code === 'exists';
  }

  protected problemText(i: CatalogImportIssue): string {
    return this.i18n.t(problemKeys(i.code)[0], { column: i.column, detail: i.detail });
  }

  protected todoText(i: CatalogImportIssue): string {
    return this.i18n.t(problemKeys(i.code)[1], { column: i.column, detail: i.detail });
  }

  protected issuesTitle(r: CatalogImportRun): string {
    return this.i18n.t('epochs.import.issues', { n: r.issues.length });
  }

  protected drafts(n: number): string {
    return this.i18n.t(n === 1 ? 'epochs.import.tell.drafts.one' : 'epochs.import.tell.drafts.other', { n });
  }
}
