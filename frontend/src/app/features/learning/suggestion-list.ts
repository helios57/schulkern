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
  viewChild,
} from '@angular/core';
import { GrpcStatus } from 'nggorpc';
import {
  YearReportPart,
  YearReportTemplate,
  YearReportTextSuggestion,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { focusAfterRender } from '../../core/focus';
import { I18n } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import type { Held } from './held';
import { problemText } from './labels';
import { LearningApi, refusalOf } from './learning.api';
import { Leaving } from './leave';
import { Placeholders } from './placeholders';
import { insertAt } from './text-draft';

/** The most characters of a title and of a text. */
const MAX = { title: 80, text: 4000 };

interface Draft {
  readonly title: string;
  readonly siteId: string;
  readonly text: string;
}

const EMPTY: Draft = { title: '', siteId: '', text: '' };

/**
 * The text suggestions of the school for a running text (board YearReportTemplate, *Textvorschlag*; slice 6B.5; REQ-CUST-ACAD-076; UJ-02.S96): each with a
 * title, a site or all of them and an example. Saving one releases it to the coaches; a text into which it was put stays as it is.
 */
@Component({
  selector: 'sk-yr-suggestions',
  imports: [Button, Chip, Icon, Placeholders],
  template: `
    <h3 class="sk-h3 sk-m0">{{ i18n.t('learning.suggestions.of', { year: template().yearName }) }}</h3>
    <p class="sk-help sk-m0">{{ i18n.t('learning.suggestions.help') }}</p>
    @if (error()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="yr.suggestions.error"><sk-icon name="alert" />{{ error() }}</p>
    }
    @if (editing() !== undefined) {
      <form class="sk-form" novalidate (submit)="$event.preventDefault(); save()" data-e2e="yr.suggestion.form">
        <div class="sk-field">
          <label class="sk-label" for="yt-st">{{ i18n.t('learning.suggestions.title') }}</label>
          <input
            #first
            class="sk-input"
            id="yt-st"
            type="text"
            autocomplete="off"
            [attr.maxlength]="max.title"
            [value]="draft().title"
            (input)="change({ title: value($event) })"
            data-e2e="yr.suggestion.title"
          />
        </div>
        @if (template().sites.length > 1) {
          <div class="sk-field">
            <label class="sk-label" for="yt-ss">{{ i18n.t('learning.site') }}</label>
            <select
              class="sk-input"
              id="yt-ss"
              (change)="change({ siteId: value($event) })"
              data-e2e="yr.suggestion.site"
            >
              <option value="" [selected]="draft().siteId === ''">{{ i18n.t('learning.allSites') }}</option>
              @for (s of template().sites; track s.id) {
                <option [value]="s.id" [selected]="draft().siteId === s.id">{{ s.name }}</option>
              }
            </select>
          </div>
        }
        <div class="sk-field">
          <label class="sk-label" for="yt-sx">{{ i18n.t('learning.guide.text') }}</label>
          <textarea
            #area
            class="sk-input sk-yr-area"
            id="yt-sx"
            rows="6"
            [value]="draft().text"
            (input)="change({ text: value($event) })"
            data-e2e="yr.suggestion.text"
          ></textarea>
          <span class="sk-help">{{ i18n.t('learning.suggestions.text.help') }}</span>
        </div>
        <sk-yr-placeholders [template]="template()" (put)="insert($event)" />
        <div class="sk-actions">
          <button skButton type="button" (click)="cancel()" data-e2e="yr.suggestion.cancel">
            {{ i18n.t('learning.cancel') }}
          </button>
          <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="yr.suggestion.save">
            {{ i18n.t(current()?.draft ? 'learning.suggestions.release' : 'learning.save') }}
          </button>
        </div>
      </form>
    } @else {
      <ul class="sk-yr-lines">
        @for (s of live(); track s.suggestionId) {
          <li [attr.data-suggestion]="s.suggestionId" data-e2e="yr.suggestion">
            <span class="sk-grow sk-min0">
              <span class="sk-strong sk-block" data-e2e="yr.suggestion.name">{{ s.title }}</span>
              <span class="sk-xs sk-muted sk-block" data-e2e="yr.suggestion.for">{{
                s.siteName || i18n.t('learning.allSites')
              }}</span>
              <span class="sk-sm sk-pre sk-block" data-e2e="yr.suggestion.example">{{ s.example }}</span>
              @if (s.draft) {
                <span skChip tone="warn">{{ i18n.t('learning.suggestions.draft') }}</span>
              }
            </span>
            <span class="sk-yr-tools">
              <button
                skButton
                variant="ghost"
                class="sk-btn--icon"
                [disabled]="$first"
                [attr.aria-label]="i18n.t('learning.moveUp', { name: s.title })"
                (click)="act('up', s)"
                data-e2e="yr.suggestion.up"
              >
                <sk-icon name="up" />
              </button>
              <button
                skButton
                variant="ghost"
                class="sk-btn--icon"
                [disabled]="$last"
                [attr.aria-label]="i18n.t('learning.moveDown', { name: s.title })"
                (click)="act('down', s)"
                data-e2e="yr.suggestion.down"
              >
                <sk-icon name="down" />
              </button>
              <button
                skButton
                variant="ghost"
                class="sk-btn--icon"
                [attr.aria-label]="i18n.t('learning.suggestions.change', { name: s.title })"
                (click)="edit(s)"
                data-e2e="yr.suggestion.open"
              >
                <sk-icon name="edit" />
              </button>
              <button
                skButton
                variant="ghost"
                class="sk-btn--icon"
                [attr.aria-label]="i18n.t('learning.people.remove', { name: s.title })"
                (click)="act('archive', s)"
                data-e2e="yr.suggestion.remove"
              >
                <sk-icon name="trash" />
              </button>
            </span>
          </li>
        }
        @for (s of archived(); track s.suggestionId) {
          <li [attr.data-suggestion]="s.suggestionId" data-e2e="yr.suggestion.archived">
            <span class="sk-grow sk-min0 sk-muted">{{ i18n.t('learning.sentence.archived', { text: s.title }) }}</span>
            <button skButton (click)="act('restore', s)" data-e2e="yr.suggestion.restore">
              {{ i18n.t('learning.restore') }}
            </button>
          </li>
        }
      </ul>
      <button skButton class="sk-self-start" (click)="edit(undefined)" data-e2e="yr.suggestion.add">
        <sk-icon name="plus" />{{ i18n.t('learning.suggestions.add') }}
      </button>
    }
  `,
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SuggestionList {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly leaving = inject(Leaving);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  protected readonly value = value;
  protected readonly max = MAX;

  readonly held = input.required<Held<YearReportTemplate>>();
  readonly template = input.required<YearReportTemplate>();

  protected readonly live = computed(() => this.template().suggestions.filter((s) => !s.archived));
  protected readonly archived = computed(() => this.template().suggestions.filter((s) => s.archived));
  /** The suggestion that is being changed, '' for a new one, undefined for none. */
  protected readonly editing = signal<string | undefined>(undefined);
  protected readonly draft = signal<Draft>(EMPTY);
  /** What the form began with, and on which version. */
  private from: { draft: Draft; version: bigint } = { draft: EMPTY, version: 0n };
  protected readonly current = computed(() => this.live().find((s) => s.suggestionId === this.editing()));
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  private readonly first = viewChild<ElementRef<HTMLInputElement>>('first');
  private readonly area = viewChild<ElementRef<HTMLTextAreaElement>>('area');

  constructor() {
    // It is saved only with its button: whoever leaves before is asked.
    const place = this.leaving.add({
      settle: () => this.settle(),
      dirty: () => this.dirty(),
      discard: () => this.editing.set(undefined),
      enter: () => this.area()?.nativeElement.focus(),
    });
    inject(DestroyRef).onDestroy(() => place.done());
  }

  /** False when something would be lost: whoever closes right after *Speichern* is asked only once the answer is there, and only if it was a refusal. */
  private async settle(): Promise<boolean> {
    if (this.dirty()) await this.held().idle();
    return !this.dirty();
  }

  private dirty(): boolean {
    const [a, b] = [this.draft(), this.from.draft];
    return this.editing() !== undefined && (a.title !== b.title || a.siteId !== b.siteId || a.text !== b.text);
  }

  protected change(part: Partial<Draft>): void {
    this.error.set('');
    this.draft.update((d) => ({ ...d, ...part }));
  }

  protected insert(words: string): void {
    const box = this.area()?.nativeElement;
    if (box) this.change({ text: insertAt(box, words) });
  }

  protected edit(s: YearReportTextSuggestion | undefined): void {
    this.error.set('');
    const draft = s ? { title: s.title, siteId: s.siteId, text: s.text } : EMPTY;
    this.from = { draft, version: s?.rowVersion ?? 0n };
    this.draft.set(draft);
    this.editing.set(s?.suggestionId ?? '');
    afterNextRender(() => this.first()?.nativeElement.focus(), { injector: this.injector });
  }

  protected async cancel(): Promise<void> {
    const id = this.editing();
    if (!(await this.leaving.mayLeave())) return;
    this.close(id);
  }

  private close(id: string | undefined): void {
    this.editing.set(undefined);
    this.focusOn(id ? `[data-suggestion="${id}"] [data-e2e="yr.suggestion.open"]` : '[data-e2e="yr.suggestion.add"]');
  }

  protected async save(): Promise<void> {
    const suggestionId = this.editing();
    if (suggestionId === undefined || this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    const { version } = this.from;
    const sent = this.draft();
    const before = new Set(this.live().map((s) => s.suggestionId));
    try {
      await this.held().act((t) =>
        this.api.saveSuggestion({ templateId: t.templateId, suggestionId, rowVersion: version, ...sent }),
      );
      const saved = this.held()
        .value()
        ?.suggestions.find((s) => (suggestionId ? s.suggestionId === suggestionId : !before.has(s.suggestionId)));
      if (saved) this.from = { draft: sent, version: saved.rowVersion };
      // What she typed while it was being saved stays in the form, on the version that holds now.
      if (saved && this.dirty()) this.editing.set(saved.suggestionId);
      else this.close(suggestionId);
    } catch (error) {
      console.warn('the suggestion was not saved', error);
      const refusal = refusalOf(error);
      this.error.set(
        problemText(this.i18n, refusal) ||
          this.i18n.t(refusal.code === GrpcStatus.ABORTED ? 'learning.failed.stale' : 'learning.failed.save'),
      );
    } finally {
      this.busy.set(false);
    }
  }

  protected async act(what: 'up' | 'down' | 'archive' | 'restore', s: YearReportTextSuggestion): Promise<void> {
    const part = YearReportPart.YEAR_REPORT_PART_SUGGESTION;
    const id = s.suggestionId;
    this.error.set('');
    try {
      await this.held().act((t) => {
        if (what === 'archive') return this.api.archive(t.templateId, part, id);
        if (what === 'restore') return this.api.restore(t.templateId, part, id);
        return this.api.move(t.templateId, part, id, what === 'up', t.orderVersion);
      });
      const next = what === 'archive' ? 'restore' : 'open';
      this.focusOn(`[data-suggestion="${id}"] [data-e2e="yr.suggestion.${next}"]`);
    } catch (error) {
      console.warn('the suggestions were not changed', error);
      this.error.set(
        this.i18n.t(refusalOf(error).code === GrpcStatus.ABORTED ? 'learning.failed.stale' : 'learning.failed.save'),
      );
    }
  }

  private focusOn(selector: string): void {
    focusAfterRender(this.injector, this.host, selector);
  }
}
