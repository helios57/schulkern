import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { GrpcStatus } from 'nggorpc';
import {
  YearReportBlock,
  YearReportBlockKind,
  YearReportModuleSettings,
  YearReportModules,
  YearReportTemplate,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { SavedText } from '../../core/drafts/draft-field';
import { I18n } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { LastChoice } from '../../core/rpc/last-choice';
import { Icon } from '../../ui/icon';
import { SavedChoice } from '../../ui/saved-choice';
import type { Held } from './held';
import { LearningApi, refusalOf } from './learning.api';
import { Placeholders } from './placeholders';
import { TextDraft } from './text-draft';

/** The value of the choice for the modules of another level; every other value is the ID of a subject. */
const OTHER_LEVEL = 'other-level';
/** And the one for a field for each subject. */
const EVERY = 'every-subject';

/**
 * The settings of a block that takes modules (board YearReportTemplate; slice 6B.4; REQ-CUST-ACAD-072; UJ-02.S84, S85, E16): which modules, and the
 * sentence each field begins with. While the modules are switched off the block keeps its settings and rests.
 */
@Component({
  selector: 'sk-yr-modules',
  imports: [Icon, Placeholders, SavedChoice, TextDraft],
  template: `
    @if (!template().modulesOn) {
      <div class="sk-row sk-row--info" role="note" data-e2e="yr.modules.rests">
        <sk-icon name="info" /><span>{{ i18n.t('learning.modules.rests') }}</span>
      </div>
    }
    @if (error(); as e) {
      <p class="sk-error sk-m0" role="alert" data-e2e="yr.modules.error">
        <sk-icon name="alert" />{{ i18n.t(failed[e]) }}
      </p>
    }
    @if (isModules()) {
      <div class="sk-field">
        <label class="sk-label" for="yt-sub">{{ i18n.t('learning.modules.which') }}</label>
        <select
          class="sk-input"
          id="yt-sub"
          [disabled]="!template().modulesOn || block().reportsWithText > 0"
          aria-describedby="yt-sub-h"
          [skSaved]="chosen()"
          #which="skSaved"
          (change)="which.until(choose($event))"
          data-e2e="yr.modules.which"
        >
          @for (s of template().subjects; track s.id) {
            <option [value]="s.id">
              {{ i18n.t('learning.modules.subject', { name: s.name }) }}
            </option>
          }
          <option [value]="every">{{ i18n.t('learning.modules.every') }}</option>
          <option [value]="other">{{ i18n.t('learning.modules.otherLevel') }}</option>
        </select>
        @if (block().reportsWithText > 0) {
          <span class="sk-help" id="yt-sub-h" data-e2e="yr.modules.hasText">{{
            i18n.t('learning.modules.hasText')
          }}</span>
        }
      </div>
    }
    <p class="sk-sm sk-m0">{{ i18n.t(help()) }}</p>
    <sk-yr-text
      #one
      [label]="i18n.t(isModules() ? 'learning.opening.one' : 'learning.opening')"
      [lines]="2"
      [max]="600"
      [saved]="of(settings().openingOne)"
      [save]="saveOne"
      [latest]="latestOne"
      e2e="yr.modules.one"
    />
    <sk-yr-placeholders [template]="template()" [opening]="true" (put)="one.insert($event)" />
    @if (isModules()) {
      <sk-yr-text
        #many
        [label]="i18n.t('learning.opening.many')"
        [lines]="2"
        [max]="600"
        [saved]="of(settings().openingMany)"
        [save]="saveMany"
        [latest]="latestMany"
        e2e="yr.modules.many"
      />
      <sk-yr-placeholders [template]="template()" [opening]="true" (put)="many.insert($event)" />
    }
    @if (block().example || block().exampleMany) {
      <div class="sk-yr-example">
        <span class="sk-xs sk-muted sk-block">{{ i18n.t('learning.example') }}</span>
        <span class="sk-pre sk-block" data-e2e="yr.modules.example">{{ block().example }}</span>
        @if (block().exampleMany) {
          <span class="sk-pre sk-block" data-e2e="yr.modules.example.many">{{ block().exampleMany }}</span>
        }
      </div>
    }
  `,
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ModuleSettings {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  protected readonly other = OTHER_LEVEL;
  protected readonly every = EVERY;
  protected readonly failed = {
    save: 'learning.failed.save',
    stale: 'learning.failed.stale',
    twice: 'learning.block.twice',
    text: 'learning.modules.hasText',
  } as const;

  readonly held = input.required<Held<YearReportTemplate>>();
  readonly template = input.required<YearReportTemplate>();
  readonly block = input.required<YearReportBlock>();

  protected readonly error = signal<'' | 'save' | 'stale' | 'twice' | 'text'>('');
  private readonly choices = new LastChoice();
  protected readonly isModules = computed(
    () => this.block().kind === YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_MODULES,
  );
  protected readonly settings = computed(() => settingsOf(this.block()));
  protected readonly chosen = computed(() => {
    const s = this.settings();
    if (s.modules === YearReportModules.YEAR_REPORT_MODULES_EVERY_SUBJECT) return EVERY;
    return s.subjectId || OTHER_LEVEL;
  });
  protected readonly help = computed(() => {
    if (this.block().kind === YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SELF_MODULES) return 'learning.self.help';
    if (!this.isModules()) return 'learning.offerings.help';
    return this.chosen() === EVERY ? 'learning.modules.every.help' : 'learning.modules.help';
  });

  protected of(text: string): SavedText {
    return { text, version: this.block().rowVersion, by: this.block().updatedByName };
  }

  private blockIn(t: YearReportTemplate | undefined): YearReportBlock {
    const all = t?.sections.flatMap((s) => s.blocks) ?? [];
    return all.find((b) => b.blockId === this.block().blockId) ?? this.block();
  }

  /** The settings are saved as one: each change is made on what stands there now. */
  private save(change: Partial<YearReportModuleSettings>, rowVersion: bigint, stop?: AbortSignal) {
    const moduleSettings = { ...settingsOf(this.blockIn(this.held().value())), ...change };
    return this.api.saveBlock({ blockId: this.block().blockId, rowVersion, moduleSettings }, stop);
  }

  protected readonly saveOne = (openingOne: string, version: bigint, stop: AbortSignal) =>
    this.held().save(() => this.save({ openingOne }, version, stop), stop);
  protected readonly saveMany = (openingMany: string, version: bigint, stop: AbortSignal) =>
    this.held().save(() => this.save({ openingMany }, version, stop), stop);
  protected readonly latestOne = () => this.latest((s) => s.openingOne);
  protected readonly latestMany = () => this.latest((s) => s.openingMany);

  private async latest(pick: (s: YearReportModuleSettings) => string): Promise<SavedText> {
    const b = this.blockIn(await this.held().reload());
    return { text: pick(settingsOf(b)), version: b.rowVersion, by: b.updatedByName };
  }

  protected choose(event: Event): Promise<unknown> {
    this.error.set('');
    const id = value(event);
    const change =
      id === OTHER_LEVEL
        ? { modules: YearReportModules.YEAR_REPORT_MODULES_OTHER_LEVEL, subjectId: '' }
        : id === EVERY
          ? { modules: YearReportModules.YEAR_REPORT_MODULES_EVERY_SUBJECT, subjectId: '' }
          : { modules: YearReportModules.YEAR_REPORT_MODULES_SUBJECT, subjectId: id };
    return this.choices.save(
      'modules',
      () => this.held().act((t) => this.save(change, this.blockIn(t).rowVersion)),
      (error) => {
        const { code, message } = refusalOf(error);
        this.error.set(
          code === GrpcStatus.ABORTED
            ? 'stale'
            : message === 'twice'
              ? 'twice'
              : message.startsWith('has_text:')
                ? 'text'
                : 'save',
        );
      },
    );
  }
}

const settingsOf = (b: YearReportBlock): YearReportModuleSettings =>
  b.moduleSettings ?? YearReportModuleSettings.fromPartial({});
