import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import {
  YearReportBlock,
  YearReportBlockKind,
  YearReportPart,
  YearReportSection,
  YearReportSigner,
  YearReportTemplate,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { focusAfterRender } from '../../core/focus';
import { SavedText } from '../../core/drafts/draft-field';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { LastChoice } from '../../core/rpc/last-choice';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { SavedChoice } from '../../ui/saved-choice';
import { ArticleEnd, ArticleSection, YearReportArticle } from './article';
import { BlockPanel } from './block-panel';
import { EndingCard } from './ending-card';
import { Held } from './held';
import {
  KIND_KEYS,
  blockMeta,
  languageName,
  liveBlocks,
  liveSections,
  ofModules,
  paragraphs,
  scopeText,
} from './labels';
import { LearningApi, Saved, refusalOf } from './learning.api';
import { LeaveAsk, Leaving } from './leave';
import { queryParam, routeParam } from './params';
import { PeoplePanel } from './people-panel';
import { printedDate } from './reports-date';
import { TemplateRead } from './template-read';
import { TextDraft } from './text-draft';
import { TimelinePanel } from './timeline-panel';

/** The most characters of the title of the report, a section and the guide (DATA-MODEL *Year Report*). */
const MAX = { title: 60, section: 120, guide: 4000 };

/** What goes with the reports of a template (REQ-CUST-ACAD-078). */
const ENCLOSURES = ['none', 'overview', 'year'] as const;
type Enclosure = (typeof ENCLOSURES)[number];
const ENCLOSURE_NAME: Readonly<Record<Enclosure, I18nKey>> = {
  none: 'learning.encloses.none',
  overview: 'learning.encloses.overview',
  year: 'learning.encloses.year',
};

const TABS = ['structure', 'people', 'timeline', 'guide'] as const;
type Tab = (typeof TABS)[number];

/** The three forms a report can speak in: the example shows each. */
const FORMS: readonly I18nKey[] = ['learning.form.she', 'learning.form.he', 'learning.form.name'];

/**
 * One template of the year report (board YearReportTemplate; slice 6B.2; REQ-CUST-ACAD-069, -070; UJ-02.S80, S81, E81): its sections with their blocks,
 * which move with buttons, the block that is being changed beside them (on a phone in their place), the people, the guide, and the
 * report of a made-up child in all three forms. Every part is saved on its own; what somebody else changes follows live. A template
 * of an earlier year is shown to read.
 */
@Component({
  selector: 'sk-yr-template-page',
  imports: [
    BlockPanel,
    Button,
    Chip,
    EndingCard,
    Icon,
    LeaveAsk,
    PeoplePanel,
    RouterLink,
    SavedChoice,
    TemplateRead,
    TextDraft,
    TimelinePanel,
    YearReportArticle,
    BackLink,
  ],
  templateUrl: './template.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearReportTemplatePage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly leaving = inject(Leaving);
  private readonly router = inject(Router);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  protected readonly value = value;
  protected readonly max = MAX;
  protected readonly forms = FORMS;
  protected readonly live = liveBlocks;
  protected readonly section = YearReportPart.YEAR_REPORT_PART_SECTION;
  protected readonly blockPart = YearReportPart.YEAR_REPORT_PART_BLOCK;
  private readonly kinds = Object.entries(KIND_KEYS).map(([kind, key]) => ({ kind: Number(kind), key: key! }));
  protected readonly tabs: readonly { id: Tab; key: I18nKey }[] = [
    { id: 'structure', key: 'learning.tab.structure' },
    { id: 'people', key: 'learning.tab.people' },
    { id: 'timeline', key: 'learning.tab.timeline' },
    { id: 'guide', key: 'learning.tab.guide' },
  ];

  /** The route parameter. */
  readonly templateId = routeParam('templateId');
  /** The query parameter: which part is shown. */
  readonly tab = queryParam('tab');

  /** The template in the address; all parts of the page change it through here, one after the other. */
  protected readonly held = new Held<YearReportTemplate>(() => this.api.template(this.templateId()));
  protected readonly template = this.held.value;
  protected readonly failed = signal(false);
  protected readonly open = computed<Tab>(() => TABS.find((t) => t === this.tab()) ?? 'structure');
  protected readonly preview = signal(false);
  /** Which form the example speaks in: an index of FORMS. */
  protected readonly form = signal(0);
  /** The block that is being changed. */
  protected readonly chosen = signal('');
  protected readonly sections = computed(() => (this.template() ? liveSections(this.template()!) : []));
  private readonly blocks = computed(() => this.sections().flatMap((s) => s.blocks));
  protected readonly block = computed(() => this.blocks().find((b) => b.blockId === this.chosen() && !b.archived));
  protected readonly archived = computed(() => this.blocks().filter((b) => b.archived));
  protected readonly archivedSections = computed(() => this.template()?.sections.filter((s) => s.archived) ?? []);
  private readonly panel = viewChild(BlockPanel, { read: ElementRef });
  /** The section whose title is being changed, and the one that gets a new block. */
  protected readonly renaming = signal('');
  protected readonly adding = signal('');
  protected readonly newKind = signal(YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_FREE_TEXT);
  protected readonly newName = signal('');
  protected readonly deleting = signal(false);
  protected readonly error = signal<'' | 'save' | 'stale' | 'twice'>('');
  protected readonly scope = computed(() => {
    const t = this.template();
    return t ? scopeText(this.i18n, t) : '';
  });

  constructor() {
    effect(() => {
      this.templateId();
      untracked(() => {
        this.held.reset();
        this.chosen.set('');
        this.renaming.set('');
        this.adding.set('');
        this.deleting.set(false);
        this.preview.set(false);
        this.error.set('');
      });
    });
    effect(() => {
      this.api.changes();
      this.templateId();
      untracked(() => void this.load());
    });
  }

  protected async load(): Promise<void> {
    const id = this.templateId();
    try {
      await this.held.reload();
      if (id === this.templateId()) this.failed.set(false);
    } catch (error) {
      if (id !== this.templateId()) return;
      console.warn('the template did not load', error);
      // Deleted meanwhile: nothing of it can be changed any more.
      if (refusalOf(error).code === GrpcStatus.NOT_FOUND) this.held.reset();
      this.failed.set(true);
    }
  }

  protected over(t: YearReportTemplate): string {
    return `${this.i18n.t('learning.yearReport')} ${t.yearName} · ${languageName(this.i18n, t.language)}`;
  }

  protected meta(b: YearReportBlock): string {
    return blockMeta(this.i18n, b);
  }

  protected sectionTitle(s: YearReportSection): string {
    return s.title || this.i18n.t('learning.section.untitled');
  }

  /** How many standard texts of a copy nobody confirmed, and how many of its people have left. */
  protected toCheck(t: YearReportTemplate): number {
    return liveSections(t)
      .flatMap(liveBlocks)
      .filter((b) => b.checkText).length;
  }
  protected gone(t: YearReportTemplate): number {
    if (!t.copiedFromYear) return 0;
    const people = [
      ...t.team,
      ...liveSections(t)
        .flatMap(liveBlocks)
        .flatMap((b) => b.people),
    ];
    return new Set(people.filter((p) => !p.active).map((p) => p.userId)).size;
  }
  protected copiedText(t: YearReportTemplate): string {
    const [texts, people] = [this.toCheck(t), this.gone(t)];
    return [
      t.copiedFromYear ? this.i18n.t('learning.copied.from', { year: t.copiedFromYear }) : '',
      texts > 0
        ? this.i18n.t(texts === 1 ? 'learning.copied.text.one' : 'learning.copied.text.other', { n: texts })
        : '',
      people > 0
        ? this.i18n.t(people === 1 ? 'learning.copied.people.one' : 'learning.copied.people.other', { n: people })
        : '',
    ]
      .filter((x) => x !== '')
      .join(' ');
  }

  protected isEmpty(b: YearReportBlock): boolean {
    return b.kind === YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_STANDARD_TEXT && !b.text;
  }

  /** A block of modules while the modules are switched off: it keeps its settings and is in no report. */
  protected rests(t: YearReportTemplate, b: YearReportBlock): boolean {
    return ofModules(b) && !t.modulesOn;
  }

  /** What can be added: blocks of modules only while there are modules. */
  protected kindsOf(t: YearReportTemplate): readonly { kind: YearReportBlockKind; key: I18nKey }[] {
    return this.kinds.filter((k) => t.modulesOn || !ofModules(k));
  }

  /** The report of a made-up child: the first sentence of every list, the standard texts, and where somebody writes. */
  protected readonly article = computed<ArticleSection[]>(() => {
    const sentence = YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SENTENCE;
    const typed = [
      YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_FREE_TEXT,
      YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_RUNNING_TEXT,
    ];
    const form = this.form();
    const of = (x: { example: string; otherExamples: string[] } | undefined) =>
      (form > 0 && x?.otherExamples[form - 1]) || (x?.example ?? '');
    return this.sections().map((s) => ({
      title: s.title,
      paragraphs: paragraphs(
        liveBlocks(s).map((b) => ({
          heading: b.heading,
          sentence: b.kind === sentence,
          text:
            b.kind === sentence
              ? of(b.sentences.find((x) => !x.archived))
              : typed.includes(b.kind)
                ? `[${b.name}]`
                : of(b),
        })),
      ),
    }));
  });

  /** How it ends: the place and the person follow from the child. */
  protected readonly end = computed<ArticleEnd | undefined>(() => {
    const t = this.template();
    if (!t || t.signer === YearReportSigner.YEAR_REPORT_SIGNER_NOBODY) return undefined;
    const coach = t.signer === YearReportSigner.YEAR_REPORT_SIGNER_COACH;
    const place = `[${this.i18n.t('learning.ending.place')}]`;
    return {
      dateLine: [place, printedDate(t.language, t.dated)].filter((x) => x !== '').join(', '),
      line: t.signLine,
      name: `[${this.i18n.t(coach ? 'learning.ending.coach' : 'learning.ending.leadership')}]`,
    };
  });

  // The texts of the whole report.
  protected readonly saveTitle = (title: string, rowVersion: bigint, stop: AbortSignal): Promise<Saved> =>
    this.saveWhole({ title }, rowVersion, stop);
  protected readonly latestTitle = async (): Promise<SavedText> => this.titleOf(await this.held.reload());
  protected readonly saveGuide = (guide: string, rowVersion: bigint, stop: AbortSignal): Promise<Saved> =>
    this.saveWhole({ guide }, rowVersion, stop);
  protected readonly latestGuide = async (): Promise<SavedText> => this.guideOf(await this.held.reload());

  private saveWhole(change: { title: string } | { guide: string }, rowVersion: bigint, stop: AbortSignal) {
    const templateId = this.templateId();
    return this.held.save(() => this.api.saveTemplate({ templateId, rowVersion, ...change }, stop), stop);
  }

  protected async setEnclosure(event: Event): Promise<void> {
    const chosen = value(event) as Enclosure;
    const [enclosesOverview, enclosesYear] = [chosen !== 'none', chosen === 'year'];
    this.error.set('');
    await this.choices.save(
      'enclosure',
      () =>
        this.held.act((t) =>
          this.api.saveTemplate({ templateId: t.templateId, rowVersion: t.rowVersion, enclosesOverview, enclosesYear }),
        ),
      (error) => this.refused(error),
    );
  }
  private readonly choices = new LastChoice();
  protected readonly enclosures = ENCLOSURES;
  protected readonly enclosureName = ENCLOSURE_NAME;
  protected enclosureOf(t: YearReportTemplate): Enclosure {
    return t.enclosesYear ? 'year' : t.enclosesOverview ? 'overview' : 'none';
  }

  protected titleOf(t: YearReportTemplate): SavedText {
    return { text: t.title, version: t.rowVersion, by: t.updatedByName };
  }
  protected guideOf(t: YearReportTemplate): SavedText {
    return { text: t.guide, version: t.rowVersion, by: t.updatedByName };
  }

  // The sections.
  protected sectionSaver(s: YearReportSection) {
    const templateId = this.templateId();
    return (title: string, version: bigint, stop: AbortSignal): Promise<Saved> =>
      this.held.save(() => this.api.saveSection(templateId, s.sectionId, title, version, stop), stop);
  }
  protected sectionLatest(s: YearReportSection) {
    return async (): Promise<SavedText> => {
      const now = (await this.held.reload()).sections.find((x) => x.sectionId === s.sectionId);
      return this.sectionText(now ?? s);
    };
  }
  protected sectionText(s: YearReportSection): SavedText {
    return { text: s.title, version: s.rowVersion, by: s.updatedByName };
  }

  /** Opens and closes the field of a title; closing saves it first. */
  protected async rename(sectionId: string): Promise<void> {
    if (!(await this.leaving.mayLeave())) return;
    const open = this.renaming() !== sectionId;
    this.renaming.set(open ? sectionId : '');
    if (open) this.focusOn(`[data-section="${sectionId}"] input`);
  }

  protected async addSection(): Promise<void> {
    if (!(await this.leaving.mayLeave())) return;
    const id = await this.act((t) =>
      this.api.saveSection(t.templateId, '', this.i18n.t('learning.section.new'), 0n).then((a) => a.sectionId),
    );
    if (!id) return;
    this.renaming.set(id);
    this.focusOn(`[data-section="${id}"] input`);
  }

  /** Moves a part; the focus stays on the button that moved it, or on its other one at the end of the list. */
  protected async move(part: YearReportPart, id: string, up: boolean): Promise<void> {
    await this.act((t) => this.api.move(t.templateId, part, id, up, t.orderVersion));
    const [here, there] = up ? ['up', 'down'] : ['down', 'up'];
    const at = part === this.section ? `[data-section="${id}"] > .sk-yr-head` : `[data-block="${id}"]`;
    afterNextRender(
      () => {
        const button = (which: string) =>
          this.host.querySelector<HTMLButtonElement>(`${at} [data-e2e$=".${which}"]:not(:disabled)`);
        (button(here!) ?? button(there!))?.focus();
      },
      { injector: this.injector },
    );
  }

  protected async removeSection(id: string): Promise<void> {
    if (!(await this.leaving.mayLeave())) return;
    await this.act((t) => this.api.archive(t.templateId, YearReportPart.YEAR_REPORT_PART_SECTION, id));
    this.focusOn(`[data-gone="${id}"] button`);
  }

  protected async restoreSection(id: string): Promise<void> {
    await this.act((t) => this.api.restore(t.templateId, YearReportPart.YEAR_REPORT_PART_SECTION, id));
    this.focusOn(`[data-section="${id}"] [data-e2e="yr.section.edit"]`);
  }

  // The blocks.
  protected openAdd(sectionId: string): void {
    this.newName.set('');
    this.newKind.set(YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_FREE_TEXT);
    this.adding.set(sectionId);
    this.focusOn(`[data-section="${sectionId}"] form select`);
  }

  protected async addBlock(sectionId: string): Promise<void> {
    const kind = this.newKind();
    const key = KIND_KEYS[kind];
    const name = this.newName().trim() || (key ? this.i18n.t(key) : '');
    const saved = await this.act(() => this.api.saveBlock({ sectionId, kind, name }));
    if (!saved) return;
    this.adding.set('');
    await this.choose(saved.blockId);
  }

  /** Opens a block beside the structure, on a phone in its place and at its top; with an empty ID goes back to the structure. */
  protected async choose(blockId: string): Promise<void> {
    const before = this.chosen();
    if (blockId === before || !(await this.leaving.mayLeave())) return;
    this.chosen.set(blockId);
    if (!blockId) return this.focusOn(`[data-block="${before}"] [data-e2e="yr.block"]`);
    afterNextRender(
      () => {
        const panel = this.panel()?.nativeElement as HTMLElement | undefined;
        panel?.scrollIntoView({ block: 'start' });
        panel?.querySelector<HTMLElement>('h2')?.focus({ preventScroll: true });
      },
      { injector: this.injector },
    );
  }

  /** The block was taken out: the way back stands below the structure. */
  protected readonly removed = (blockId: string): void => {
    // Another block opened meanwhile stays open, and keeps the focus.
    if (this.chosen() !== blockId) return;
    this.chosen.set('');
    this.focusOn(`[data-gone="${blockId}"] button`);
  };

  protected async restore(b: YearReportBlock): Promise<void> {
    if (
      await this.act((t) =>
        this.api.restore(t.templateId, YearReportPart.YEAR_REPORT_PART_BLOCK, b.blockId).then(() => true),
      )
    )
      await this.choose(b.blockId);
  }

  protected async toTab(tab: Tab): Promise<void> {
    if (tab === this.open() || !(await this.leaving.mayLeave())) return;
    this.chosen.set('');
    await this.router.navigate([], { queryParams: { tab: tab === 'structure' ? null : tab } });
  }

  protected async togglePreview(): Promise<void> {
    if (await this.leaving.mayLeave()) this.preview.set(!this.preview());
  }

  protected askDelete(on: boolean): void {
    this.deleting.set(on);
    this.focusOn(on ? '[data-e2e="yr.delete.cancel"]' : '[data-e2e="yr.template.delete"]');
  }

  protected async remove(): Promise<void> {
    this.error.set('');
    try {
      const id = this.templateId();
      await this.held.turn(() => this.api.deleteTemplate(id));
      await this.router.navigate(['/year-reports/templates'], { replaceUrl: true });
    } catch (error) {
      console.warn('the template was not deleted', error);
      this.error.set('save');
      this.deleting.set(false);
      await this.load();
    }
  }

  private focusOn(selector: string): void {
    focusAfterRender(this.injector, this.host, selector);
  }

  /** Does something with the template as it is when its turn comes; when somebody else was faster the page says so and shows the new state. */
  private async act<T>(what: (t: YearReportTemplate) => Promise<T>): Promise<T | undefined> {
    this.error.set('');
    try {
      return await this.held.act(what);
    } catch (error) {
      console.warn('the template was not changed', error);
      this.refused(error);
      return undefined;
    }
  }

  private refused(error: unknown): void {
    const { code, message } = refusalOf(error);
    this.error.set(code === GrpcStatus.ABORTED ? 'stale' : message === 'twice' ? 'twice' : 'save');
  }
}
