import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  OnInit,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
  viewChild,
  ElementRef,
} from '@angular/core';
import { DraftField, SavedText } from '../../core/drafts/draft-field';
import { zurichTime } from '../../core/format/zurich-time';
import { I18n } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { LearningApi, Saved, refusalOf } from './learning.api';
import { Leaving, LostWords, Unsaved } from './leave';
import { problemText } from './labels';

/** How long typing pauses before a text is saved. */
export const PAUSE_MS = 1000;

let nextId = 0;

/** Puts words in at the cursor of a box and returns its text. As typed, so Ctrl+Z takes them away again; the browser moves the cursor behind them. */
export function insertAt(box: HTMLTextAreaElement | HTMLInputElement, words: string): string {
  box.focus();
  // There is no other way to insert text that the browser's own undo knows (HTML, "execCommand" stays for editing).
  if (!box.ownerDocument.execCommand('insertText', false, words)) {
    const at = (box.selectionStart ?? box.value.length) + words.length;
    box.setRangeText(words, box.selectionStart ?? box.value.length, box.selectionEnd ?? box.value.length);
    box.setSelectionRange(at, at);
  }
  return box.value;
}

/**
 * One text under several hands (FRONTEND-AND-UX, *Fields under several hands*; REQ-CUST-ACAD-071; UJ-02.S82, E80): the texts of a report and of
 * a template. It saves when typing pauses and when the field is left, with the version it was opened with. What another person saves
 * shows at once while nobody types here, and never touches what is being typed: a refused save keeps the typed words, shows the saved ones
 * below with their writer, and the person decides. The draft belongs to this component, never to the object of the last load: whoever
 * shows it keeps it by the ID of its field.
 */
@Component({
  selector: 'sk-yr-text',
  imports: [Button, Icon],
  template: `
    <label [class]="hiddenLabel() ? 'sk-vh' : 'sk-label'" [attr.for]="id">{{ label() }}</label>
    @if (lines() > 1) {
      <textarea
        #box
        class="sk-input sk-yr-area"
        [id]="id"
        [rows]="lines()"
        [value]="field.text()"
        [attr.aria-invalid]="bad() ? 'true' : null"
        [attr.aria-describedby]="id + '-h'"
        (input)="type(value($event))"
        (focus)="focus(true)"
        (blur)="focus(false)"
        [attr.data-e2e]="e2e()"
      ></textarea>
    } @else {
      <input
        #box
        class="sk-input"
        type="text"
        autocomplete="off"
        [id]="id"
        [value]="field.text()"
        [attr.aria-invalid]="bad() ? 'true' : null"
        [attr.aria-describedby]="id + '-h'"
        (input)="type(value($event))"
        (focus)="focus(true)"
        (blur)="focus(false)"
        [attr.data-e2e]="e2e()"
      />
    }
    <div class="sk-yr-under" [id]="id + '-h'">
      @if (bad(); as text) {
        <span class="sk-error" role="alert" [attr.data-e2e]="e2e() + '.error'"
          ><sk-icon name="alert" /><span>{{ text }}</span></span
        >
      } @else if (help()) {
        <span class="sk-help">{{ help() }}</span>
      }
      <span class="sk-xs sk-muted" role="status" [attr.data-e2e]="e2e() + '.status'">{{ status() }}</span>
      @if (counted()) {
        <span class="sk-xs sk-muted sk-num sk-yr-count" [attr.data-e2e]="e2e() + '.count'">{{ count() }}</span>
      }
    </div>
    @if (field.other(); as o) {
      <div class="sk-banner" role="alert" [attr.data-e2e]="e2e() + '.conflict'">
        <sk-icon name="alert" />
        <div class="sk-grow sk-min0 sk-vstack sk-vstack--tight">
          <p class="sk-m0">
            @if (field.changed()) {
              <span class="sk-strong">{{ i18n.t('learning.draft.notSaved') }}</span>
            }
            {{ conflict(o) }}
          </p>
          <div class="sk-yr-saved">
            <span class="sk-xs sk-muted sk-block">{{
              o.by ? i18n.t('learning.draft.savedBy', { name: o.by }) : i18n.t('learning.draft.saved')
            }}</span>
            <span class="sk-pre" [attr.data-e2e]="e2e() + '.other'">{{
              o.text || i18n.t('learning.draft.empty')
            }}</span>
          </div>
          <div class="sk-actions">
            <button skButton type="button" (click)="field.take()" [attr.data-e2e]="e2e() + '.take'">
              {{ i18n.t('learning.draft.take') }}
            </button>
            @if (field.changed()) {
              <button
                skButton
                variant="primary"
                type="button"
                [disabled]="field.tooLong()"
                (click)="field.keep()"
                [attr.data-e2e]="e2e() + '.keep'"
              >
                {{ i18n.t('learning.draft.keep') }}
              </button>
            }
          </div>
        </div>
      </div>
    }
  `,
  host: { class: 'sk-field sk-yr-text' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TextDraft implements OnInit, Unsaved {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly destroyed = inject(DestroyRef);
  private readonly leaving = inject(Leaving);
  protected readonly value = value;
  protected readonly id = `sk-yr-text-${nextId++}`;
  private readonly box = viewChild.required<ElementRef<HTMLTextAreaElement | HTMLInputElement>>('box');

  readonly label = input.required<string>();
  readonly hiddenLabel = input(false);
  readonly help = input('');
  readonly lines = input(4);
  /** The most characters. */
  readonly max = input.required<number>();
  /** Shows how many characters there are. */
  readonly counted = input(false);
  /** The text as the last load gave it, with its version. */
  readonly saved = input.required<SavedText>();
  /** Saves the text on a version; the new version. `stop` takes it back while it waits. */
  readonly save = input.required<(text: string, version: bigint, stop: AbortSignal) => Promise<Saved>>();
  /** Saves only with `submit` (a sentence of a list), not while it is typed. */
  readonly manual = input(false);
  /** The person opened this text to edit it: a live change is offered to her, also while the focus is elsewhere. */
  readonly held = input(false);
  /** Reads what the server holds now. */
  readonly latest = input.required<() => Promise<SavedText>>();
  readonly e2e = input.required<string>();
  /** Every letter, for an example that follows the text. */
  readonly typed = output<string>();
  /** The text was saved. */
  readonly stored = output<void>();
  /** Somebody is in the text, or something is not saved: whoever shows this field leaves it standing. */
  readonly engaged = output<boolean>();
  private readonly inside = signal(false);

  protected field!: DraftField;
  /** What the server found wrong with the text; the next letter clears it. */
  private readonly refused = signal('');
  private readonly savedAt = signal('');

  protected readonly bad = computed(() =>
    this.field.tooLong() ? this.i18n.t('learning.draft.tooLong', { n: this.max() }) : this.refused(),
  );
  protected readonly count = computed(() =>
    this.i18n.t('learning.draft.count', { n: [...this.field.text().trim()].length, max: this.max() }),
  );
  protected readonly status = computed(() => {
    if (this.bad() || this.field.other()) return this.bad() ? this.i18n.t('learning.draft.notSavedYet') : '';
    switch (this.field.state()) {
      case 'saving':
        return this.i18n.t(this.api.connected() ? 'learning.draft.saving' : 'learning.draft.failed');
      case 'saved':
        return this.savedAt()
          ? this.i18n.t('learning.draft.savedAt', { time: this.savedAt() })
          : this.i18n.t('learning.draft.saved');
      case 'failed':
        return this.i18n.t('learning.draft.failed');
      default:
        return '';
    }
  });

  constructor() {
    effect(() => {
      const saved = this.saved();
      untracked(() => this.field.fill(saved));
    });
    effect(() => {
      this.api.connects();
      const connected = this.api.connected();
      untracked(() => connected && this.field.resume());
    });
    effect(() => {
      const held = this.held() || this.inside();
      untracked(() => this.field.hold(held));
    });
    effect(() => {
      const open = ['failed', 'saving'].includes(this.field.state());
      const busy = this.inside() || !!this.field.other() || this.field.tooLong() || open;
      untracked(() => this.engaged.emit(busy));
    });
    // Leaving the page saves what waits for the pause.
    const place = this.leaving.add(this);
    this.destroyed.onDestroy(() => {
      place.gone();
      void this.last().then((words) => place.done(words));
    });
  }

  ngOnInit(): void {
    this.field = new DraftField(
      this.max(),
      async (text, version, stop) => {
        try {
          const next = await this.save()(text, version, stop);
          this.savedAt.set(next.at ? zurichTime(next.at.toISOString()) : '');
          if (!this.destroyed.destroyed) this.stored.emit();
          return { text, version: next.version };
        } catch (error) {
          this.refused.set(problemText(this.i18n, refusalOf(error)));
          throw error;
        }
      },
      () => this.latest()(),
      this.manual() ? Infinity : PAUSE_MS,
    );
    this.field.open(this.saved());
  }

  protected type(text: string): void {
    this.refused.set('');
    this.field.type(text);
    this.typed.emit(text);
  }

  protected focus(inside: boolean): void {
    this.inside.set(inside);
    if (!inside) this.field.leave();
  }

  protected conflict(o: SavedText): string {
    const typed = this.field.changed();
    if (!o.by) return this.i18n.t(typed ? 'learning.draft.staleAnon' : 'learning.draft.newAnon');
    return this.i18n.t(typed ? 'learning.draft.stale' : 'learning.draft.new', { name: o.by });
  }

  /** Puts words in at the cursor; `apart` keeps a space between them and the words around them. */
  insert(words: string, apart = false): void {
    const box = this.box().nativeElement;
    const [from, to] = [box.selectionStart ?? box.value.length, box.selectionEnd ?? box.value.length];
    const before = apart && /\S$/.test(box.value.slice(0, from)) ? ' ' : '';
    const after = apart && /^\S/.test(box.value.slice(to)) ? ' ' : '';
    this.type(insertAt(box, before + words + after));
  }

  /** The text as it stands in the box. */
  shown(): string {
    return this.field.text();
  }

  /** Back into the text, where the cursor was. */
  back(): void {
    this.box().nativeElement.focus();
  }

  submit(): void {
    this.field.submit();
  }

  settle(): Promise<boolean> {
    return this.field.settle();
  }

  dirty(): boolean {
    return this.field.pending || this.field.tooLong() || (!!this.field.other() && this.field.changed());
  }

  /** The words go for good, also those that wait for the connection. */
  discard(): void {
    this.field.cancel();
  }

  /** The saved text stands again; a save on its way arrives. */
  revert(): void {
    this.field.discard();
  }

  /** The field goes from the page: what is typed is saved, and what cannot be saved is kept to be copied. */
  private async last(): Promise<LostWords | undefined> {
    if (!this.dirty()) return undefined;
    const [name, text] = [this.label(), this.field.text().trim()];
    return !(await this.field.settle()) && text ? { name, text } : undefined;
  }

  /** Puts the cursor behind the text, also when its section is closed. */
  enter(): void {
    const box = this.box().nativeElement;
    const section = box.closest('details');
    if (section) section.open = true;
    box.focus();
    box.setSelectionRange(box.value.length, box.value.length);
  }
}
