import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  inject,
  input,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { GrpcStatus } from 'nggorpc';
import {
  YearReportBlock,
  YearReportLine,
  YearReportPart,
  YearReportSentence,
  YearReportTemplate,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { SavedText } from '../../core/drafts/draft-field';
import { I18n } from '../../core/i18n/i18n';
import { checked, gradeText, value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import type { Held } from './held';
import { lineProblem } from './labels';
import { LearningApi, type SuggestWhen, refusalOf } from './learning.api';
import { Leaving } from './leave';
import { Placeholders } from './placeholders';
import { TextDraft, insertAt } from './text-draft';

/** The most characters of one sentence. */
const MAX_SENTENCE = 600;

/**
 * The sentences of a list (board YearReportTemplate; slice 6B.2; REQ-CUST-ACAD-070; UJ-02.S81, E90): each with an example, changed one by one with
 * *Speichern*, a new one written, or a whole list pasted at once, both with a preview of every line; nothing is saved while a line has a problem.
 */
@Component({
  selector: 'sk-yr-sentences',
  imports: [Button, Chip, Icon, Placeholders, TextDraft],
  templateUrl: './sentence-list.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SentenceList {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly leaving = inject(Leaving);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  protected readonly value = value;
  protected readonly max = MAX_SENTENCE;

  /** The template the page holds: every change is made on what the last one left. */
  readonly held = input.required<Held<YearReportTemplate>>();
  readonly template = input.required<YearReportTemplate>();
  readonly block = input.required<YearReportBlock>();

  protected readonly live = computed(() => this.block().sentences.filter((s) => !s.archived));
  protected readonly archived = computed(() => this.block().sentences.filter((s) => s.archived));
  /** The sentence that is being changed. */
  protected readonly editing = signal('');
  /** New sentences are being written: one, or a pasted list. */
  protected readonly adding = signal<'' | 'one' | 'many'>('');
  protected readonly pasted = signal('');
  protected readonly lines = signal<readonly YearReportLine[]>([]);
  protected readonly tooMany = signal(false);
  protected readonly error = signal('');
  private readonly editor = viewChild(TextDraft);
  private readonly area = viewChild<ElementRef<HTMLTextAreaElement>>('area');

  protected readonly wrong = computed(() => this.lines().filter((l) => l.problem).length);
  protected readonly fresh = computed(() => this.lines().filter((l) => !l.problem && !l.known).length);

  constructor() {
    // New sentences are saved only with their button: whoever leaves before is asked.
    const place = this.leaving.add({
      settle: () => this.settle(),
      dirty: () => this.dirty(),
      discard: () => {
        if (this.adding()) this.stopAdding();
        const s = this.current();
        if (s) this.when.set({ otherLevel: s.suggestOtherLevel, fromGrade: s.suggestFromGrade });
      },
      enter: () => this.area()?.nativeElement.focus(),
    });
    inject(DestroyRef).onDestroy(() => place.done());
  }

  /** False when something would be lost: whoever closes right after *Speichern* is asked only once the answer is there, and only if it was a refusal. */
  private async settle(): Promise<boolean> {
    if (this.dirty()) await this.held().idle();
    return !this.dirty();
  }

  /** Words are written that no button saved yet. */
  private dirty(): boolean {
    return (!!this.adding() && !!this.pasted().trim()) || this.otherWhen();
  }

  /** The conditions of the sentence that is being changed, as they stand on the page. */
  protected readonly when = signal<SuggestWhen>({ otherLevel: false, fromGrade: undefined });
  protected readonly checked = checked;
  protected readonly grades = Array.from({ length: 13 }, (_, g) => g);

  protected gradeName(g: number): string {
    const t = gradeText(g);
    return `${g} · ${this.i18n.t(t.key, t.params)}`;
  }

  protected setGrade(event: Event): void {
    const g = value(event);
    this.when.update((w) => ({ ...w, fromGrade: g === '' ? undefined : Number(g) }));
  }

  /** "Vorschlag bei einem Modul einer anderen Stufe oder ab 8 · 6. Klasse"; empty for a sentence that is never suggested. */
  protected conditions(s: YearReportSentence): string {
    const parts = [
      ...(s.suggestOtherLevel ? [this.i18n.t('learning.suggest.when.otherLevel')] : []),
      ...(s.suggestFromGrade !== undefined
        ? [this.i18n.t('learning.suggest.when.fromGrade', { grade: this.gradeName(s.suggestFromGrade) })]
        : []),
    ];
    return parts.length > 0 ? this.i18n.t('learning.suggest.when', { when: parts.join(', ') }) : '';
  }

  /** As the page holds it: right after a save the inputs of this part still show the state before it. */
  private current(): YearReportSentence | undefined {
    const blocks = this.held()
      .value()
      ?.sections.flatMap((x) => x.blocks);
    return blocks?.flatMap((b) => b.sentences).find((s) => s.sentenceId === this.editing());
  }

  /** The conditions differ from the saved ones. */
  private otherWhen(): boolean {
    const [s, w] = [this.current(), this.when()];
    return s !== undefined && (s.suggestOtherLevel !== w.otherLevel || s.suggestFromGrade !== w.fromGrade);
  }

  protected textOf(s: YearReportSentence): SavedText {
    return { text: s.text, version: s.rowVersion, by: s.updatedByName };
  }

  /**
   * How the open editor saves and reads its sentence. It belongs to the sentence with which the editor was opened: a last save that runs while the
   * editor closes, or while another one opens, still goes to its own sentence with its own conditions.
   */
  protected readonly opened = computed(() => {
    const id = this.editing();
    let when = untracked(this.when);
    return {
      save: (text: string, version: bigint, stop: AbortSignal) => {
        if (this.editing() === id) when = this.when();
        return this.held().save(() => this.api.saveSentence(id, text, version, when, stop), stop);
      },
      latest: async (): Promise<SavedText> => {
        const all = (await this.held().reload()).sections.flatMap((x) => x.blocks).flatMap((b) => b.sentences);
        return this.textOf(all.find((x) => x.sentenceId === id)!);
      },
    };
  });

  protected async edit(s: YearReportSentence): Promise<void> {
    if (!(await this.leaving.mayLeave())) return;
    this.when.set({ otherLevel: s.suggestOtherLevel, fromGrade: s.suggestFromGrade });
    this.editing.set(s.sentenceId);
    afterNextRender(() => this.editor()?.enter(), { injector: this.injector });
  }

  /** Closes the editor once its words are saved, or given up. */
  protected async close(): Promise<void> {
    const id = this.editing();
    if (!(await this.leaving.mayLeave())) return;
    this.editing.set('');
    this.focusOn(id, 'open');
  }

  /** The text and its conditions are one save. */
  protected async submit(): Promise<void> {
    const s = this.current();
    if (this.editor()?.dirty() || !s || !this.otherWhen()) {
      this.editor()?.submit();
      return;
    }
    this.error.set('');
    try {
      await this.held().act((t) => {
        const now = t.sections.flatMap((x) => x.blocks).flatMap((b) => b.sentences);
        const { text, rowVersion } = now.find((x) => x.sentenceId === s.sentenceId) ?? s;
        return this.api.saveSentence(s.sentenceId, text, rowVersion, this.when());
      });
    } catch (error) {
      console.warn('the conditions were not saved', error);
      this.error.set(this.i18n.t('learning.failed.save'));
    }
  }

  protected put(words: string): void {
    this.editor()?.insert(words);
  }

  protected problem(l: YearReportLine): string {
    return lineProblem(this.i18n, l.problem);
  }

  protected async openAdd(how: 'one' | 'many'): Promise<void> {
    if (!(await this.leaving.mayLeave())) return;
    this.pasted.set('');
    this.lines.set([]);
    this.tooMany.set(false);
    this.error.set('');
    this.editing.set('');
    this.adding.set(how);
    afterNextRender(() => this.area()?.nativeElement.focus(), { injector: this.injector });
  }

  protected stopAdding(): void {
    const how = this.adding();
    this.adding.set('');
    this.pasted.set('');
    afterNextRender(
      () =>
        this.host.querySelector<HTMLElement>(`[data-e2e="yr.sentences.${how === 'one' ? 'add' : 'paste'}"]`)?.focus(),
      { injector: this.injector },
    );
  }

  /** The preview follows the text; an older answer never replaces a newer one. */
  protected async paste(text: string): Promise<void> {
    this.pasted.set(text);
    this.error.set('');
    try {
      // A single sentence is one line, however it was typed.
      const lines = this.adding() === 'one' ? text.replace(/\s+/g, ' ') : text;
      const answer = await this.api.check(this.block().blockId, lines);
      if (text !== this.pasted()) return;
      this.lines.set(answer.lines);
      this.tooMany.set(answer.tooMany);
    } catch (error) {
      console.warn('the list was not checked', error);
      this.error.set(this.i18n.t('learning.failed.load'));
    }
  }

  protected putInPaste(words: string): void {
    const box = this.area()?.nativeElement;
    if (box) void this.paste(insertAt(box, words));
  }

  protected async add(): Promise<void> {
    this.error.set('');
    const text = this.adding() === 'one' ? this.pasted().replace(/\s+/g, ' ') : this.pasted();
    const { blockId } = this.block();
    try {
      const written = this.pasted();
      await this.held().act(() => this.api.addSentences(blockId, text));
      if (this.pasted() === written) this.stopAdding();
      else void this.paste(this.pasted()); // typed while it was saved: those words wait for a save of their own
    } catch (error) {
      console.warn('the sentences were not added', error);
      this.error.set(this.i18n.t('learning.failed.save'));
    }
  }

  protected async act(what: 'up' | 'down' | 'archive' | 'restore', s: YearReportSentence): Promise<void> {
    const part = YearReportPart.YEAR_REPORT_PART_SENTENCE;
    this.error.set('');
    try {
      await this.held().act((t) => {
        if (what === 'archive') return this.api.archive(t.templateId, part, s.sentenceId);
        if (what === 'restore') return this.api.restore(t.templateId, part, s.sentenceId);
        return this.api.move(t.templateId, part, s.sentenceId, what === 'up', t.orderVersion);
      });
      this.focusOn(s.sentenceId, what === 'archive' ? 'restore' : what === 'restore' ? 'open' : what);
    } catch (error) {
      console.warn('the list was not changed', error);
      const { code } = refusalOf(error);
      this.error.set(
        this.i18n.t(
          code === GrpcStatus.ABORTED
            ? 'learning.failed.stale'
            : code === GrpcStatus.ALREADY_EXISTS
              ? 'learning.sentence.exists'
              : 'learning.failed.save',
        ),
      );
    }
  }

  /** The focus stays with the sentence: on the button that was used, or on the other one at the end of the list. */
  private focusOn(sentenceId: string, which: string): void {
    afterNextRender(
      () => {
        const button = (name: string) =>
          this.host.querySelector<HTMLButtonElement>(
            `[data-sentence="${sentenceId}"] [data-e2e="yr.sentence.${name}"]:not(:disabled)`,
          );
        (button(which) ?? button(which === 'up' ? 'down' : 'up'))?.focus();
      },
      { injector: this.injector },
    );
  }
}
