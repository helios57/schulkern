import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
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
import { GrpcStatus } from 'nggorpc';
import {
  SaveYearReportFieldRequest,
  YearReport,
  YearReportFact,
  YearReportField,
  YearReportFieldPart,
  YearReportFieldState,
} from '../../../gen/schulkern/learning/v1/year_report';
import { focusAfterRender } from '../../core/focus';
import { YearReportBlockKind } from '../../../gen/schulkern/learning/v1/year_report_template';
import { SavedText } from '../../core/drafts/draft-field';
import { zurichDateTime } from '../../core/people/labels';
import { I18n } from '../../core/i18n/i18n';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { BesidePanel } from './beside-panel';
import type { Held } from './held';
import { fieldName, fieldText, sameKey } from './labels';
import { LearningApi, Saved, refusalOf } from './learning.api';
import { Leaving } from './leave';
import { TextDraft } from './text-draft';

const SELF = YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SELF_MODULES;

const FAILED = {
  save: 'learning.failed.save',
  stale: 'learning.failed.stale',
  away: 'learning.failed.away',
} as const;

/** What a field needs of whoever holds its report: the page of one child, or the list of a teacher's children. */
export type FieldHolder = Pick<Held<YearReport>, 'save' | 'act' | 'reload'>;

/**
 * One field of a report (board YearReport; slice 6B.2; REQ-CUST-ACAD-071; UJ-02.S82, S83, E80, E95): it reads as it will be printed, with the words
 * Schulkern filled in marked. A sentence is chosen from its list, every automatic text can be edited for this child and set back, and
 * a field can be left out. While somebody writes here no live change touches the field (TextDraft), and no action takes the box away
 * before her words are saved. It belongs to one child, year and field for its whole life: the page makes new ones for another child.
 */
@Component({
  selector: 'sk-yr-field',
  imports: [BesidePanel, Button, Chip, Icon, RouterLink, TextDraft],
  templateUrl: './report-field.html',
  host: { class: 'sk-yr-field', '[class.sk-yr-field--run]': 'isRunning() && !omitted()' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReportField {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly leaving = inject(Leaving);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  protected readonly state = YearReportFieldState;
  protected readonly failed = FAILED;
  protected readonly birth = YearReportFact.YEAR_REPORT_FACT_BIRTH_DATE;
  protected readonly entered = YearReportFact.YEAR_REPORT_FACT_ENTERED_ON;

  /** The report the page holds; every action takes its version from there when its turn comes. */
  readonly held = input.required<FieldHolder>();
  readonly report = input.required<YearReport>();
  readonly field = input.required<YearReportField>();
  /** Where the person page of the child is for the reader; empty for whoever has none. */
  readonly personLink = input.required<string>();

  /** Somebody is writing here, or something is not saved: whoever shows the field leaves it in its place. */
  readonly kept = output<boolean>();

  private readonly draft = viewChild(TextDraft);
  protected readonly editing = signal(false);
  protected readonly choosing = signal(false);
  /** Somebody is in the box, or something in it is not saved. */
  protected readonly engaged = signal(false);
  protected readonly error = signal<'' | 'save' | 'stale' | 'away'>('');
  protected readonly busy = signal(false);
  /** What stands above the field: a refused change, or that there is no connection, as long as there is none. */
  protected readonly problem = computed(() => {
    const away = !this.api.connected();
    if (away && (this.busy() || this.error() === 'away')) return 'away';
    return this.error() === 'away' ? '' : this.error();
  });

  protected readonly isSentence = computed(
    () => this.field().kind === YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SENTENCE,
  );
  protected readonly isRunning = computed(
    () => this.field().kind === YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_RUNNING_TEXT && !this.field().key?.itemId,
  );
  /** What somebody writes from the start: a free text, the text of a subject, the personal sentences of an offering. */
  protected readonly isFree = computed(() => {
    const f = this.field();
    const part = f.key?.part ?? YearReportFieldPart.YEAR_REPORT_FIELD_PART_UNSPECIFIED;
    return (
      f.kind === YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_FREE_TEXT ||
      this.isRunning() ||
      (f.kind === SELF && part === YearReportFieldPart.YEAR_REPORT_FIELD_PART_UNSPECIFIED) ||
      part === YearReportFieldPart.YEAR_REPORT_FIELD_PART_PERSONAL ||
      (f.kind === YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_MODULES &&
        part === YearReportFieldPart.YEAR_REPORT_FIELD_PART_UNSPECIFIED)
    );
  });
  protected readonly name = computed(() => fieldName(this.i18n, this.field()));
  /** Put together from the epochs, and nobody looked at it yet. */
  protected readonly isDraft = computed(
    () => this.field().state === YearReportFieldState.YEAR_REPORT_FIELD_STATE_DRAFT,
  );
  /** A draft is never cut: how many characters it has, when these are too many to confirm it. */
  protected readonly tooLong = computed(() => {
    const n = [...fieldText(this.field())].length;
    return this.isDraft() && n > this.field().maxLength ? n : 0;
  });
  protected readonly omitted = computed(
    () => this.field().state === YearReportFieldState.YEAR_REPORT_FIELD_STATE_OMITTED,
  );
  protected readonly isOpen = computed(() => this.field().state === YearReportFieldState.YEAR_REPORT_FIELD_STATE_OPEN);
  /** A free text always stands in its box, an automatic one only once somebody edits it; a box somebody is in stays, also when another person leaves the field out. */
  protected readonly writing = computed(() => this.editing() || this.engaged() || (this.isFree() && !this.omitted()));
  /** The list stands there while nothing is chosen or written. */
  protected readonly picking = computed(
    () =>
      this.isSentence() && !this.omitted() && !this.writing() && (this.choosing() || this.field().spans.length === 0),
  );
  protected readonly saved = computed<SavedText>(() => savedOf(this.field()));
  protected readonly by = computed(() => {
    const f = this.field();
    if (f.updatedByName)
      return this.i18n.t('learning.field.lastBy', {
        name: f.updatedByName,
        when: f.updatedAt ? zurichDateTime(f.updatedAt) : '',
      });
    if (this.isOpen() && f.responsible.length > 0 && !f.mine)
      return this.i18n.t('learning.field.responsible', { names: f.responsible.join(', ') });
    return f.optional ? this.i18n.t('learning.optional') : '';
  });

  constructor() {
    effect(() => {
      const kept = this.editing() || this.engaged();
      untracked(() => this.kept.emit(kept));
    });
  }

  protected missing(fact: YearReportFact): boolean {
    return this.field().missing.includes(fact);
  }

  private send(change: SaveYearReportFieldRequest['change'], rowVersion: bigint, stop?: AbortSignal): Promise<Saved> {
    const { studentId, academicYearId } = this.report();
    return this.api.saveField({ studentId, academicYearId, key: this.field().key, rowVersion, change }, stop);
  }

  protected readonly save = (text: string, version: bigint, stop: AbortSignal): Promise<Saved> =>
    this.held().save(() => this.send({ $case: 'text', text }, version, stop), stop);

  protected readonly latest = async (): Promise<SavedText> => savedOf(this.fieldIn(await this.held().reload()));

  private fieldIn(r: YearReport): YearReportField {
    return r.sections.flatMap((s) => s.fields).find((x) => sameKey(x.key, this.field().key)) ?? this.field();
  }

  protected async choose(sentenceId: string): Promise<void> {
    if (await this.act({ $case: 'sentenceId', sentenceId })) {
      this.choosing.set(false);
      this.focusOn('yr.field.other');
    }
  }

  /** Saves what stands in the box; false when it is not saved, and the box says why. */
  protected readonly settle = async (): Promise<boolean> => {
    const draft = this.draft();
    return !!draft && this.leaving.settle(draft);
  };

  /** *Fertig bearbeitet*: closes the box once its text is saved; what is not saved stays open with the reason. */
  protected async done(): Promise<void> {
    if (await this.close()) this.focusOn('yr.field.edit');
  }

  /** *Anderer Satz*: the list, once the edited text is saved. */
  protected async other(): Promise<void> {
    if (!(await this.close())) return;
    this.choosing.set(!this.choosing());
    this.focusOn(this.choosing() ? 'yr.choice' : 'yr.field.other');
  }

  private async close(): Promise<boolean> {
    const draft = this.draft();
    this.error.set('');
    // Without a connection nobody knows when the words are saved: it says so instead of waiting.
    if (draft && !(await this.leaving.settle(draft))) {
      if (!this.api.connected()) this.error.set('away');
      draft.enter();
      return false;
    }
    this.editing.set(false);
    this.engaged.set(false);
    return true;
  }

  /** The automatic text, or the chosen sentence, stands again: the edited words go, that is what was asked for. */
  protected async reset(): Promise<void> {
    if (this.away()) return;
    this.draft()?.revert();
    if (!(await this.act({ $case: 'reset', reset: true }))) return;
    this.editing.set(false);
    this.engaged.set(false);
    this.focusOn('yr.field.edit');
  }

  /** What stood in the box when the button was pressed: pressing it leaves the box, and a draft made anew meanwhile comes in then. */
  private looked: string | undefined;

  protected look(): void {
    this.looked = this.draft()?.shown();
  }

  /** *Passt so*: exactly the draft that stands here is the text now; what was typed into it is saved instead. One she has not seen yet is only shown. */
  protected async confirm(): Promise<void> {
    const text = this.looked ?? this.draft()?.shown() ?? fieldText(this.field());
    this.looked = undefined;
    if (!(await this.close()) || (this.draft()?.shown() ?? text) !== text) return;
    if (this.isDraft() && !(await this.act({ $case: 'text', text }))) return;
    this.focusOn('yr.field.text');
  }

  /** Takes what is suggested: a sentence of the list, or the opening sentence of today. */
  protected async take(): Promise<void> {
    const s = this.field().suggestion;
    if (!s || !(await this.close())) return;
    // The sentence about self modules is never there by itself: taking it writes it.
    const words = this.field().kind === SELF ? ({ $case: 'text', text: s.text } as const) : undefined;
    const done = await this.act(
      words ?? (s.sentenceId ? { $case: 'sentenceId', sentenceId: s.sentenceId } : { $case: 'reset', reset: true }),
    );
    if (done) this.focusOn('yr.field.edit');
  }

  /** Leaving a field out keeps its text for later, so it is saved first. */
  protected async omit(omit: boolean): Promise<void> {
    if (omit && !(await this.close())) return;
    if (!(await this.act({ $case: 'omit', omit }))) return;
    this.choosing.set(false);
    this.focusOn(omit ? 'yr.field.takeBack' : 'yr.field.omit');
  }

  protected edit(): void {
    this.choosing.set(false);
    this.editing.set(true);
    afterNextRender(() => this.draft()?.enter(), { injector: this.injector });
  }

  private focusOn(e2e: string): void {
    focusAfterRender(this.injector, this.host, `[data-e2e="${e2e}"]`);
  }

  /** Without a connection a change would wait for it with nobody knowing: it is not begun. */
  private away(): boolean {
    if (this.api.connected()) return false;
    this.error.set('away');
    return true;
  }

  private async act(change: SaveYearReportFieldRequest['change']): Promise<boolean> {
    if (this.busy() || this.away()) return false;
    this.busy.set(true);
    this.error.set('');
    try {
      await this.held().act((now) => this.send(change, this.fieldIn(now).rowVersion));
      return true;
    } catch (error) {
      console.warn('the field was not changed', error);
      this.error.set(refusalOf(error).code === GrpcStatus.ABORTED ? 'stale' : 'save');
      return false;
    } finally {
      this.busy.set(false);
    }
  }
}

function savedOf(f: YearReportField): SavedText {
  return { text: fieldText(f), version: f.rowVersion, by: f.updatedByName };
}
