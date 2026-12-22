import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { RosterChange, RosterResult, SyncIssue, SyncRun, SyncRunStatus } from '../../../gen/schulkern/core/v1/adapters';
import { Button } from '../../ui/button';
import { Chip, ChipTone } from '../../ui/chip';
import { Icon, IconName } from '../../ui/icon';
import { StepUpCancelled } from '../auth/step-up';
import { PeopleTabs } from '../lists/people-tabs';
import { I18n, I18nKey } from '../i18n/i18n';
import { Role } from '../../../gen/schulkern/core/v1/session';
import type { Level } from '../../../gen/schulkern/core/v1/settings';
import { SessionStore } from '../rpc/session.store';
import { FIELD_KEYS, GRADES, gradePick, gradeText, zurichDateTime } from './labels';
import { PeopleApi } from './people.api';
import { AuditText } from './audit-text';
import {
  ChosenFile,
  MAX_FILE_BYTES,
  ROSTER_FILES,
  RosterApi,
  kilobytes,
  problemKey,
  readChosen,
  todoKey,
} from './roster.api';

type Step = 1 | 2 | 3;
type FileName = (typeof ROSTER_FILES)[number]['file'];

/** The labels of the fields a change names (the four of a correction and those of the roster). */
const CHANGE_FIELDS: Readonly<Record<string, I18nKey>> = {
  ...FIELD_KEYS,
  grade: 'people.import.field.grade',
  class: 'people.import.field.class',
  class_name: 'people.import.field.class_name',
  class_teacher: 'people.import.field.class_teacher',
  guardian1: 'people.import.field.guardian1',
  guardian2: 'people.import.field.guardian2',
  person: 'people.import.field.person',
  missing: 'people.import.field.missing',
  // The optional columns of slice 1A.10: they fill only what is empty.
  sex: 'people.stats.sex',
  nationality: 'people.stats.nationality',
  first_language: 'people.stats.firstLanguage',
  curriculum_status: 'people.stats.curriculum',
  ahv_number: 'people.stats.ahv',
  guardian1_contact: 'people.import.field.guardian1Contact',
  guardian2_contact: 'people.import.field.guardian2Contact',
  // Slice 9B.5: the child's own number, the roles and the contact persons without an account.
  student_phone: 'people.import.field.studentPhone',
  guardian1_role: 'people.import.field.guardian1Role',
  guardian2_role: 'people.import.field.guardian2Role',
  contacts: 'people.import.field.contacts',
};

/** How a result is shown: icon and word, never colour alone. */
const RESULTS: Readonly<Record<number, { key: I18nKey; tone: ChipTone; icon: IconName }>> = {
  [RosterResult.ROSTER_RESULT_APPLY]: { key: 'people.import.result.apply', tone: 'ok', icon: 'check' },
  [RosterResult.ROSTER_RESULT_KEEP_OVERRIDE]: { key: 'people.import.result.keep', tone: 'warn', icon: 'alert' },
  [RosterResult.ROSTER_RESULT_NEW]: { key: 'people.import.result.new', tone: 'accent', icon: 'plus' },
  [RosterResult.ROSTER_RESULT_BACK]: { key: 'people.import.result.back', tone: 'ok', icon: 'check' },
  [RosterResult.ROSTER_RESULT_NOTE]: { key: 'people.import.result.note', tone: 'neutral', icon: 'info' },
};

/**
 * The roster sync in three steps (board RosterImport, UJ-17.S11–S13, E2–E4): the two files are
 * chosen and read in the browser (rows, size, separator); the dry run shows the counts, the
 * problems by file, line and column, the people missing from the files and every change, and
 * changes nothing; the commit applies it in one transaction and shows its stored report. The step
 * buttons go back without losing the files; *Neuen Abgleich starten* begins again with none. The
 * newest committed report stays retrievable here.
 */
@Component({
  selector: 'sk-roster-import-page',
  imports: [RouterLink, Button, Chip, Icon, PeopleTabs],
  templateUrl: './roster-import.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RosterImportPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(RosterApi);
  private readonly people = inject(PeopleApi);
  protected readonly files = ROSTER_FILES;
  protected readonly gradeNumbers = GRADES;
  /** The school's levels (step 1 lists them next to the column grade, UJ-17.S71). */
  protected readonly levels = signal<readonly Level[]>([]);
  /** Only the school admin edits the levels; the secretary reads the list. */
  private readonly session = inject(SessionStore);
  protected readonly admin = computed(() => this.session.roles().includes(Role.ROLE_SCHOOL_ADMIN));

  protected readonly step = signal<Step>(1);
  protected readonly chosen = signal<Partial<Record<FileName, ChosenFile>>>({});
  /** The run on screen: a dry run, or a committed one. */
  protected readonly run = signal<SyncRun | null>(null);
  /** The newest committed run, retrievable from step 1. */
  protected readonly latest = signal<SyncRun | null>(null);
  protected readonly busy = signal(false);
  /** A dry run was asked for without both files (UJ-17.E2). */
  protected readonly needBoth = signal(false);
  protected readonly problem = signal<'failed' | 'tooLarge' | 'noRun' | null>(null);

  protected readonly ready = computed(() => ROSTER_FILES.every((f) => this.chosen()[f.file]));
  protected readonly committed = computed(() => this.run()?.status === SyncRunStatus.SYNC_RUN_STATUS_APPLIED);
  protected readonly steps = computed(() =>
    (['people.import.step.files', 'people.import.step.check', 'people.import.step.commit'] as const).map((key, i) => {
      const n = (i + 1) as Step;
      const done = n < this.step() || (n === 3 && this.committed());
      const run = this.run();
      // The check needs a dry run; committing needs one whose files could be read.
      const open = n === 1 || (n === 2 && run !== null) || (n === 3 && run?.committable === true);
      return { n, key, current: n === this.step(), done: done && n !== this.step(), open };
    }),
  );

  constructor() {
    effect(() => {
      this.people.changes();
      untracked(() =>
        this.people.levels().then(
          (levels) => this.levels.set(levels),
          (error: unknown) => console.warn('the levels did not load', error),
        ),
      );
    });
    // A dry run made through the API opens from its link: /people/import?run=<id> (slice 1D.23, UJ-13.S16).
    const linked = inject(ActivatedRoute).snapshot.queryParamMap.get('run');
    if (linked) this.open(linked);
    this.api.latest().then(
      (run) => this.latest.set(run ?? null),
      (error: unknown) => console.warn('the newest roster report did not load', error),
    );
  }

  /** Opens a stored run: a dry run at its check, a committed one at its report; a run that is gone says so. */
  private open(id: string): void {
    this.api.get(id).then(
      (run) => {
        if (!run) return this.problem.set('noRun');
        this.run.set(run);
        this.step.set(run.status === SyncRunStatus.SYNC_RUN_STATUS_APPLIED ? 3 : 2);
      },
      (error: unknown) => {
        console.warn('the stored run did not load', error);
        this.problem.set('noRun');
      },
    );
  }

  protected file(name: FileName): ChosenFile | undefined {
    return this.chosen()[name];
  }

  /** "55 Zeilen · 6 KB · Trennzeichen ;" */
  protected fileLine(f: ChosenFile): string {
    return this.i18n.t(f.rows === 1 ? 'people.import.read.one' : 'people.import.read.other', {
      n: f.rows,
      kb: kilobytes(f.bytes.length),
      separator: f.separator,
    });
  }

  protected gradePick(grade: number): string {
    return gradePick(this.i18n, grade);
  }

  /** "3 · 1. Klasse bis 8 · 6. Klasse", or one grade alone. */
  protected levelRange(l: Level): string {
    return l.gradeFrom === l.gradeTo
      ? gradePick(this.i18n, l.gradeFrom)
      : this.i18n.t('people.import.levels.range', {
          from: gradePick(this.i18n, l.gradeFrom),
          to: gradePick(this.i18n, l.gradeTo),
        });
  }

  protected columnLabel(file: (typeof ROSTER_FILES)[number], column: string): string {
    return (file.optional as readonly string[]).includes(column)
      ? this.i18n.t('people.import.optional', { column })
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
    this.needBoth.set(false);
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

  /** The file's template: the header line of its columns, to fill in the school's administration. */
  protected template(file: (typeof ROSTER_FILES)[number]): string {
    return 'data:text/csv;charset=utf-8,' + encodeURIComponent(file.columns.join(';') + '\n');
  }

  protected async dryRun(): Promise<void> {
    const c = this.chosen();
    const students = c['students.csv'];
    const staff = c['staff.csv'];
    if (!students || !staff) {
      this.needBoth.set(true);
      return;
    }
    await this.call(async () => {
      this.run.set(await this.api.dryRun(students.bytes, staff.bytes));
      this.step.set(2);
    });
  }

  protected async commit(): Promise<void> {
    const run = this.run();
    if (!run) return;
    await this.call(async () => {
      const done = await this.api.apply(run.id);
      this.run.set(done);
      this.latest.set(done);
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
      console.warn('the roster sync failed', error);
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
    this.needBoth.set(false);
    this.step.set(1);
  }

  protected when(at: Date | undefined): string {
    return zurichDateTime(at);
  }

  protected problemKey(issue: SyncIssue): I18nKey {
    return problemKey(issue.code);
  }

  protected todoKey(issue: SyncIssue): I18nKey {
    return todoKey(issue.code);
  }

  protected fieldLabel(field: string): string {
    const key = CHANGE_FIELDS[field];
    return key ? this.i18n.t(key) : field;
  }

  protected result(c: RosterChange) {
    return RESULTS[c.result] ?? RESULTS[RosterResult.ROSTER_RESULT_APPLY]!;
  }

  /** A value of a change as the office reads it: a date as dd.MM.yyyy, a grade as its name. */
  protected shown(c: RosterChange, value: string, before: boolean): string {
    if (c.field === 'missing') return this.i18n.t(before ? 'people.import.missingMark' : 'people.import.inFile');
    // The AHV number is never in the report, nor the tick for reports, only that the sync enters it.
    if (c.field === 'ahv_number' || c.field === 'report_first_name')
      return this.i18n.t(before ? 'people.none' : 'people.stats.ahvChanged');
    if (value && c.field.endsWith('_contact')) return new AuditText(this.i18n).contact(value);
    if (value && ['sex', 'nationality', 'first_language', 'curriculum_status'].includes(c.field))
      return new AuditText(this.i18n).statistics(`${c.field}=${value}`).split(': ').slice(1).join(': ');
    if (!value) return this.i18n.t(c.field.startsWith('guardian') ? 'people.import.noGuardian' : 'people.none');
    if (c.field === 'birth_date' || c.field === 'entered_on') return value.split('-').reverse().join('.');
    // The report keeps the number; the screen adds the school's label, live (REQ-CUST-GOV-028).
    if (c.field === 'grade') return gradePick(this.i18n, Number(value));
    if (before && c.result === RosterResult.ROSTER_RESULT_KEEP_OVERRIDE)
      return this.i18n.t('people.import.locallyCorrected', { value });
    return value;
  }

  /** The local corrections the run kept (the report lists them, UJ-13.E1). */
  protected kept(r: SyncRun): RosterChange[] {
    return r.changes.filter((c) => c.result === RosterResult.ROSTER_RESULT_KEEP_OVERRIDE);
  }

  /** The notes about archived and restored classes of a run (UJ-17.E51), in the order of the report. */
  protected classNotes(r: SyncRun): RosterChange[] {
    return r.changes.filter((c) => c.result === RosterResult.ROSTER_RESULT_NOTE);
  }

  protected missingLine(m: SyncRun['missing'][number]): string {
    const parts = [m.externalId];
    if (m.grade >= 0) {
      const g = gradeText(m.grade);
      parts.push(this.i18n.t(g.key, g.params));
    }
    if (m.className) parts.push(m.className);
    return parts.join(' · ');
  }

  /** The counted texts of a report, each in its singular or plural. */
  protected texts(r: SyncRun) {
    const p = (n: number, one: I18nKey, other: I18nKey, params: Record<string, string | number> = {}) =>
      this.i18n.t(n === 1 ? one : other, { n, ...params });
    const guardians = p(r.guardiansCreated, 'people.import.guardians.one', 'people.import.guardians.other');
    return {
      issues: p(r.errorCount, 'people.import.issues.one', 'people.import.issues.other'),
      missing: p(r.missing.length, 'people.import.missing.one', 'people.import.missing.other'),
      changes: p(r.changedCount + r.newCount, 'people.import.changes.one', 'people.import.changes.other'),
      previewChanged: p(r.changedCount, 'people.import.preview.changed.one', 'people.import.preview.changed.other', {
        guardians,
      }),
      previewNew: p(r.newCount, 'people.import.preview.new.one', 'people.import.preview.new.other'),
      previewKept: p(r.overridesKept, 'people.import.preview.kept.one', 'people.import.preview.kept.other'),
      previewMissing: p(r.missingCount, 'people.import.preview.missing.one', 'people.import.preview.missing.other'),
      previewErrors: p(r.errorCount, 'people.import.preview.errors.one', 'people.import.preview.errors.other'),
      changedPeople: p(r.changedCount, 'people.import.people.one', 'people.import.people.other'),
      guardians,
      newPeople: p(r.newCount, 'people.import.people.one', 'people.import.people.other'),
      keptFields: p(r.overridesKept, 'people.import.fields.one', 'people.import.fields.other'),
      missingPeople: p(r.missingCount, 'people.import.people.one', 'people.import.people.other'),
      notInvited: p(r.notInvited.length, 'people.import.notInvited.one', 'people.import.notInvited.other'),
    };
  }

  /** "1 Zeile (students.csv, Zeile 38)": the rows not taken over, with the first one's place. */
  protected notTaken(run: SyncRun): string {
    const rows = this.i18n.t(run.errorCount === 1 ? 'people.import.rows.one' : 'people.import.rows.other', {
      n: run.errorCount,
    });
    const first = run.issues.find((i) => i.line > 0);
    return first ? this.i18n.t('people.import.notTakenAt', { rows, file: first.file, line: first.line }) : rows;
  }

  protected newPersonLine(p: SyncRun['notInvited'][number]): string {
    return p.childName ? this.i18n.t('people.import.guardianOf', { name: p.name, child: p.childName }) : p.name;
  }
}
