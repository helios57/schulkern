import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError } from 'nggorpc';
import { CompletionStatus } from '../../../../gen/schulkern/epochs/v1/completions';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import {
  EpochReport,
  ReportFigures,
  ReportModule,
  ReportState,
  ReportTarget,
  TargetStanding,
  YearReport,
} from '../../../../gen/schulkern/epochs/v1/reports';
import { I18n } from '../../../core/i18n/i18n';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { PrintButton } from '../exports/print-button';
import { DraftConflict, type DraftChoice } from '../teacher/draft-conflict';
import { isStale, type SavedText } from '../../../core/drafts/draft-field';
import { date } from '../teacher/offering-labels';
import { Typing } from '../teacher/typing';
import { band, counted, hours, moduleCount, ws } from './report';
import { ReportsApi } from './reports.api';
import type { PersonRow } from './statistics';
import { epochBars, hasStarted } from './year';

/** The most characters of a remark, as the server holds it. */
export const MAX_REMARK = 500;

const missed = (m: ReportModule): boolean =>
  m.status === CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED ||
  m.status === CompletionStatus.COMPLETION_STATUS_WORK_MISSING;

/**
 * The coachee a coach opened in *Auswertungen* (board CoachReports; UJ-16.S16, S19, S20, S76, E9): her figures, the modules not completed with the
 * teacher's comment, the remark on the report of the epoch, the hours per epoch of the year, and the way to her report and its PDF.
 */
@Component({
  selector: 'sk-coachee-report',
  imports: [Chip, DraftConflict, Icon, PrintButton, RouterLink],
  templateUrl: './coachee-report.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CoacheeReport {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ReportsApi);
  readonly row = input.required<PersonRow>();
  readonly year = input.required<boolean>();
  readonly epochId = input.required<string>();
  /** *Schliessen*: back to her row. */
  readonly closed = output<void>();
  protected readonly max = MAX_REMARK;

  private readonly epochReport = signal<EpochReport | undefined>(undefined);
  protected readonly yearReport = signal<YearReport | undefined>(undefined);
  protected readonly failed = signal(false);
  /** The text in the field; undefined while it shows the saved remark. */
  private readonly typed = signal<string | undefined>(undefined);
  private readonly typing = new Typing();
  /** A remark is typed that no save has taken. */
  readonly dirty = this.typing.dirty;
  protected readonly busy = signal(false);
  /** What the last save said: saved, saved without what was typed meanwhile, too long, or that it failed. */
  protected readonly outcome = signal<'' | 'saved' | 'more' | 'long' | 'failed'>('');
  /** The remark is open work: typed and not saved, on its way, or just saved, which she still reads. A search leaves such a row where it is. */
  readonly holds = computed(() => this.dirty() || this.busy() || this.outcome() !== '');
  /** The remark somebody else saved while this one was typed; undefined while there is nothing to decide. */
  protected readonly other = signal<SavedText | undefined>(undefined);
  /** The version of the remark the person started to change. */
  private version = 0n;
  private readonly field = viewChild<ElementRef<HTMLTextAreaElement>>('remark');
  private readonly heading = viewChild<ElementRef<HTMLElement>>('heading');
  private turn = 0;
  private key = '';

  protected readonly initials = computed(() =>
    this.row()
      .name.split(' ')
      .map((p) => p[0] ?? '')
      .slice(0, 2)
      .join(''),
  );
  private readonly report = computed(() => (this.year() ? undefined : this.epochReport()));
  protected readonly started = computed(() => {
    const state = this.report()?.state;
    return state === ReportState.REPORT_STATE_RUNNING || state === ReportState.REPORT_STATE_ENDED;
  });
  protected readonly saved = computed(() => this.report()?.remark);
  protected readonly savedBy = computed(() => {
    const r = this.saved();
    return r ? [r.byName, date(r.writtenOn, true)].filter((p) => p).join(' · ') : '';
  });
  protected readonly text = computed(() => this.typed() ?? this.saved()?.text ?? '');
  protected readonly count = computed(() => [...this.text().trim()].length);
  protected readonly facts = computed(() => {
    const y = this.year() ? this.yearReport() : undefined;
    const r = this.report();
    const f = y?.figures ?? r?.figures;
    if (!f) return [];
    return [
      { key: 'enrolled', label: this.i18n.t('reports.tile.enrolled'), value: this.sum(f, f.enrolledTenths, f.modules) },
      {
        key: 'completed',
        label: this.i18n.t('reports.tile.completed'),
        value: [
          this.sum(f, f.completedTenths, f.completedModules),
          f.openModules ? counted(this.i18n, 'reports.stat.open', f.openModules) : '',
        ]
          .filter((p) => p)
          .join(' · '),
      },
      {
        key: 'target',
        label: this.i18n.t(y ? 'reports.tile.average' : 'reports.tile.target'),
        value: this.targetText(y?.target ?? r?.target, y ? y.averageTenths : undefined),
      },
    ];
  });
  protected readonly missed = computed(() => {
    const y = this.year() ? this.yearReport() : undefined;
    const lists = y
      ? y.epochs
          .filter(hasStarted)
          .map((e) => ({ prefix: `${this.i18n.t('reports.epoch', { n: e.epoch?.number ?? 0 })}: `, list: e.modules }))
      : [{ prefix: '', list: this.report()?.modules ?? [] }];
    return lists.flatMap(({ prefix, list }) =>
      list.filter(missed).map((m) => ({
        id: m.enrolmentId || m.selfModuleId,
        title: prefix + (m.workloadTenths ? `${m.title} · ${hours(this.i18n, m.workloadTenths)}` : m.title),
        comment: m.comment,
      })),
    );
  });
  protected readonly bars = computed(() => {
    const y = this.yearReport();
    return this.year() && y ? epochBars(this.i18n, y) : [];
  });
  protected readonly printable = computed(() =>
    this.year() ? !!this.yearReport()?.epochs.some(hasStarted) : this.started(),
  );

  /** *«Ziel» drucken* (UJ-16.S91): the choice made last while its save runs, else what the server says. Without a target there is no choice. */
  private readonly printing = signal<boolean | undefined>(undefined);
  protected readonly printTarget = computed(
    () => this.printing() ?? (this.year() ? this.yearReport() : this.report())?.printTarget ?? true,
  );
  protected readonly hasTarget = computed(() => !!(this.year() ? this.yearReport() : this.report())?.target);
  protected readonly printFailed = signal(false);

  private click = 0;

  protected async setPrint(event: Event): Promise<void> {
    const print = (event.target as HTMLInputElement).checked;
    const about = this.about();
    // Of several clicks the last one decides what the box and the message say.
    const click = ++this.click;
    const last = () => about === this.about() && click === this.click;
    this.printing.set(print);
    this.printFailed.set(false);
    try {
      await this.api.printTarget(this.row().id, print);
      if (last()) await this.load();
    } catch (e) {
      console.warn('the print setting was not saved', e);
      if (last()) this.printFailed.set(true);
    } finally {
      if (last()) this.printing.set(undefined);
    }
  }

  /** What the panel is about: another student or period is another report. */
  private readonly about = computed(() => [this.row().id, this.epochId(), this.year()].join('|'));

  constructor() {
    // Another student or period: what was typed for the earlier one goes, and the panel loads again.
    effect(() => {
      this.about();
      untracked(() => {
        this.typed.set(undefined);
        this.typing.reset();
        this.other.set(undefined);
        this.outcome.set('');
        this.key = '';
        this.printing.set(undefined);
        this.printFailed.set(false);
        this.epochReport.set(undefined);
        this.yearReport.set(undefined);
      });
    });
    effect(() => {
      this.about();
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  /** The person lets go what she typed. */
  discard(): void {
    this.typed.set(undefined);
    this.typing.reset();
    this.other.set(undefined);
  }

  /** The panel was opened: the keyboard and the screen reader go on here. */
  focus(): void {
    this.heading()?.nativeElement.focus();
  }

  private sum(f: ReportFigures, tenths: number, modules: number): string {
    const count = moduleCount(this.i18n, modules);
    return f.byModules ? count : `${hours(this.i18n, tenths)} · ${count}`;
  }

  private targetText(t: ReportTarget | undefined, average: number | undefined): string {
    if (!t) return this.i18n.t('reports.stat.notarget');
    const goal = `${band(this.i18n, t)} ${this.i18n.t('reports.col.ws')}`;
    const stand =
      t.standing === TargetStanding.TARGET_STANDING_UNDER
        ? this.i18n.t('reports.target.missing', { n: ws(this.i18n, t.missingTenths) })
        : this.i18n.t(
            t.standing === TargetStanding.TARGET_STANDING_REACHED ? 'reports.standing.reached' : 'reports.target.later',
          );
    if (average === undefined || t.standing === TargetStanding.TARGET_STANDING_OPEN) return `${goal} · ${stand}`;
    return `${hours(this.i18n, average)} · ${this.i18n.t('reports.tile.target')} ${goal} · ${stand}`;
  }

  protected type(event: Event): void {
    if (this.typed() === undefined) this.version = this.saved()?.version ?? 0n;
    this.typed.set((event.target as HTMLTextAreaElement).value);
    this.typing.touch();
    this.outcome.set('');
    this.key = '';
  }

  /** Two people changed the remark: the typed text stays, and the person saves hers or takes the other. */
  protected readonly conflict: DraftChoice = {
    other: this.other,
    tooLong: () => this.count() > MAX_REMARK,
    keep: () => {
      this.version = this.other()?.version ?? this.version;
      this.other.set(undefined);
      void this.save();
    },
    take: () => {
      this.typed.set(undefined);
      this.typing.reset();
      this.other.set(undefined);
    },
  };

  protected async save(): Promise<void> {
    if (this.busy()) return;
    if (this.count() > MAX_REMARK) {
      this.outcome.set('long');
      this.field()?.nativeElement.focus();
      return;
    }
    this.busy.set(true);
    // The same text sent again after a lost answer is one command.
    this.key ||= crypto.randomUUID();
    // The person may open another coachee or type on while the save runs: its answer belongs to this one, and to what was typed until now.
    const about = this.about();
    const mark = this.typing.mark();
    const [student, epoch] = [this.row().id, this.epochId()];
    try {
      const version = this.typed() === undefined ? (this.saved()?.version ?? 0n) : this.version;
      const remark = await this.api.setRemark(this.key, student, epoch, this.text().trim(), version);
      if (about !== this.about()) return;
      this.epochReport.update((r) => r && { ...r, remark });
      this.version = remark?.version ?? 0n;
      this.key = '';
      const all = this.typing.saved(mark);
      if (all) this.typed.set(undefined);
      this.outcome.set(all ? 'saved' : 'more');
      // A load that began before the save carries the earlier remark: this one replaces it.
      void this.load();
    } catch (e) {
      if (about !== this.about()) return;
      if (isStale(e)) {
        this.key = '';
        await this.readOther(student, epoch, about);
      } else {
        this.outcome.set(e instanceof GrpcError && e.message === 'text' ? 'long' : 'failed');
      }
    } finally {
      this.busy.set(false);
    }
  }

  /** The save was refused because somebody else saved meanwhile: her remark stands beside the typed one. */
  private async readOther(student: string, epoch: string, about: string): Promise<void> {
    try {
      const { report } = await this.api.epoch(student, epoch);
      if (about !== this.about()) return;
      this.epochReport.set(report);
      this.other.set({ text: report?.remark?.text ?? '', version: report?.remark?.version ?? 0n });
    } catch {
      if (about === this.about()) this.outcome.set('failed');
    }
  }

  protected readonly pdf = (): Promise<ExportFile> =>
    this.year()
      ? this.api.yearPdf(this.row().id, this.yearReport()?.yearId ?? '')
      : this.api.epochPdf(this.row().id, this.epochId());

  private async load(): Promise<void> {
    const turn = ++this.turn;
    try {
      if (this.year()) {
        const y = await this.api.year(this.row().id, '');
        if (turn === this.turn) this.yearReport.set(y);
      } else {
        const r = await this.api.epoch(this.row().id, this.epochId());
        if (turn === this.turn) this.epochReport.set(r.report);
      }
      if (turn === this.turn) this.failed.set(false);
    } catch (e) {
      if (turn !== this.turn) return;
      console.warn('the report of the coachee did not load', e);
      this.failed.set(true);
    }
  }
}
