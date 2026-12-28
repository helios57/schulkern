import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  computed,
  inject,
  input,
  signal,
} from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { GrpcStatus } from 'nggorpc';
import {
  SaveYearReportBlockRequest,
  YearReportBegin,
  YearReportBlock,
  YearReportBlockKind,
  YearReportPart,
  YearReportResponsible,
  YearReportTemplate,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { focusAfterRender } from '../../core/focus';
import { SavedText } from '../../core/drafts/draft-field';
import { I18n } from '../../core/i18n/i18n';
import { checked, value } from '../../core/people/labels';
import { LastChoice } from '../../core/rpc/last-choice';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { SavedChoice } from '../../ui/saved-choice';
import type { Held } from './held';
import { BEGINS, KIND_KEYS, RESPONSIBLES } from './labels';
import { LearningApi, Saved, refusalOf } from './learning.api';
import { ModuleSettings } from './module-settings';
import { PeoplePick, Pick as PickPeople } from './people-pick';
import { Placeholders } from './placeholders';
import { SentenceList } from './sentence-list';
import { SuggestionList } from './suggestion-list';
import { TextDraft } from './text-draft';

/** What a change of a block names; the rest of the block stays. */
type Change = Pick<
  Partial<SaveYearReportBlockRequest>,
  'name' | 'heading' | 'text' | 'beginsWith' | 'maxLength' | 'mayBeEmpty' | 'responsible' | 'people' | 'showsFeedback'
>;

/**
 * One block of a template that is being changed (board YearReportTemplate; slice 6B.2; REQ-CUST-ACAD-069; UJ-02.S80, S81, E90): its texts save as
 * they are typed, every choice at once, all under the version of the block. Taking it out says first in how many reports it holds text.
 */
@Component({
  selector: 'sk-yr-block',
  imports: [
    Button,
    Icon,
    ModuleSettings,
    NgTemplateOutlet,
    PeoplePick,
    Placeholders,
    SavedChoice,
    SentenceList,
    SuggestionList,
    TextDraft,
  ],
  templateUrl: './block-panel.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BlockPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  protected readonly value = value;
  protected readonly begins = BEGINS;
  protected readonly responsibles = RESPONSIBLES;
  protected readonly byPeople = YearReportResponsible.YEAR_REPORT_RESPONSIBLE_PEOPLE;
  protected readonly sentence = YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SENTENCE;
  protected readonly standard = YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_STANDARD_TEXT;
  protected readonly free = YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_FREE_TEXT;
  protected readonly self = YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SELF_MODULES;
  protected readonly running = YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_RUNNING_TEXT;
  protected readonly modules = YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_MODULES;
  protected readonly offerings = YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_OFFERINGS;

  /** The template the page holds: every choice is made on what the last one left. */
  readonly held = input.required<Held<YearReportTemplate>>();
  readonly template = input.required<YearReportTemplate>();
  readonly block = input.required<YearReportBlock>();
  /** Told once the block is taken out. No output: the live change may take this panel from the page before the answer, and then an output is lost. */
  readonly removed = input.required<(blockId: string) => void>();

  protected readonly kind = computed(() => {
    const key = KIND_KEYS[this.block().kind];
    return key ? this.i18n.t(key) : '';
  });
  /** The most characters the school can allow. */
  protected readonly most = computed(() => (this.block().kind === this.running ? 12000 : 4000));
  protected readonly asking = signal(false);
  protected readonly error = signal<'' | 'save' | 'stale' | 'length' | 'twice'>('');
  private readonly choices = new LastChoice();

  protected of(text: string): SavedText {
    return { text, version: this.block().rowVersion, by: this.block().updatedByName };
  }

  private saved(change: Change, rowVersion: bigint, stop: AbortSignal): Promise<Saved> {
    const { blockId } = this.block();
    return this.held().save(() => this.api.saveBlock({ blockId, rowVersion, ...change }, stop), stop);
  }

  private blockIn(t: YearReportTemplate): YearReportBlock {
    return t.sections.flatMap((s) => s.blocks).find((x) => x.blockId === this.block().blockId) ?? this.block();
  }

  private async latest(pick: (b: YearReportBlock) => string): Promise<SavedText> {
    const b = this.blockIn(await this.held().reload());
    return { text: pick(b), version: b.rowVersion, by: b.updatedByName };
  }

  protected readonly saveName = (name: string, version: bigint, stop: AbortSignal) =>
    this.saved({ name }, version, stop);
  protected readonly latestName = () => this.latest((b) => b.name);
  protected readonly saveHeading = (heading: string, version: bigint, stop: AbortSignal) =>
    this.saved({ heading }, version, stop);
  protected readonly latestHeading = () => this.latest((b) => b.heading);
  protected readonly saveText = (text: string, version: bigint, stop: AbortSignal) =>
    this.saved({ text }, version, stop);
  /** *Passt so* at a text of last year: it stands in the reports from now on. */
  protected confirmText(): Promise<boolean> {
    return this.set({ text: this.block().text });
  }
  protected readonly latestText = () => this.latest((b) => b.text);

  /** A choice, saved at once; false when it was refused. */
  protected set(change: Change): Promise<boolean> {
    this.error.set('');
    const { blockId } = this.block();
    return this.choices.save(
      Object.keys(change).join(),
      () => this.held().act((t) => this.api.saveBlock({ blockId, rowVersion: this.blockIn(t).rowVersion, ...change })),
      (error) => {
        const { code, message } = refusalOf(error);
        this.error.set(code === GrpcStatus.ABORTED ? 'stale' : message === 'twice' ? 'twice' : 'save');
      },
    );
  }

  protected setOptional(event: Event): Promise<unknown> {
    return this.set({ mayBeEmpty: checked(event) });
  }

  protected setFeedback(event: Event): Promise<unknown> {
    return this.set({ showsFeedback: checked(event) });
  }

  protected setResponsible(event: Event): Promise<unknown> {
    return this.set({ responsible: Number(value(event)) });
  }

  /** The beginning chosen last, until it is saved or refused: it is shown and compared, not the one that an earlier choice still leaves. */
  private readonly chosenBegin = signal<{ readonly begin: YearReportBegin } | undefined>(undefined);
  protected readonly begin = computed(() => this.chosenBegin()?.begin ?? this.block().beginsWith);

  protected async setBegin(beginsWith: YearReportBegin): Promise<void> {
    if (beginsWith === this.begin()) return;
    const mine = { begin: beginsWith };
    this.chosenBegin.set(mine);
    await this.set({ beginsWith });
    if (this.chosenBegin() === mine) this.chosenBegin.set(undefined);
  }

  /** The length as it is typed, until it is saved or refused: the answer to an earlier one does not write over it. */
  protected readonly typedLength = signal<string | undefined>(undefined);

  protected async setLength(event: Event): Promise<void> {
    const typed = value(event);
    this.typedLength.set(typed);
    const maxLength = Number(typed.trim());
    if (!Number.isInteger(maxLength) || maxLength < 100 || maxLength > this.most()) {
      this.error.set('length');
      return;
    }
    this.lengths++;
    await this.set({ maxLength });
    this.lengths--;
    if (this.typedLength() === typed) this.typedLength.set(undefined);
  }

  /** How many lengths are being saved. */
  private lengths = 0;

  /** A number that was put back before leaving the field is no change to save: the field follows the block again. */
  protected leaveLength(): void {
    if (this.lengths === 0 && this.typedLength()?.trim() === String(this.block().maxLength))
      this.typedLength.set(undefined);
  }

  protected setPeople(change: PickPeople): Promise<boolean> {
    this.error.set('');
    const { blockId } = this.block();
    return this.choices.save(
      undefined,
      () =>
        this.held().act((t) => {
          const b = this.blockIn(t);
          const userIds = change(b.people.map((p) => p.userId));
          return this.api.saveBlock({ blockId, rowVersion: b.rowVersion, people: { userIds } });
        }),
      (error) => this.error.set(refusalOf(error).code === GrpcStatus.ABORTED ? 'stale' : 'save'),
    );
  }

  /** The question takes the focus, and gives it back when it is closed. */
  protected ask(on: boolean): void {
    this.asking.set(on);
    const next = on ? 'yr.remove.cancel' : 'yr.panel.remove';
    focusAfterRender(this.injector, this.host, `[data-e2e="${next}"]`);
  }

  protected async remove(): Promise<void> {
    this.error.set('');
    const { blockId } = this.block();
    const removed = this.removed();
    try {
      await this.held().act((t) => this.api.archive(t.templateId, YearReportPart.YEAR_REPORT_PART_BLOCK, blockId));
      this.asking.set(false);
      removed(blockId);
    } catch (error) {
      console.warn('the block was not removed', error);
      this.error.set('save');
    }
  }
}
