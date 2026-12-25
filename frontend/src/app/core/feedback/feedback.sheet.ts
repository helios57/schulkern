import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  inject,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { FeedbackItem, FeedbackStatus } from '../../../gen/schulkern/core/v1/feedback';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { zurichTime } from '../format/zurich-time';
import { I18n } from '../i18n/i18n';
import { cardTexts } from '../lazy-card';
import { SessionStore } from '../rpc/session.store';
import { feedbackDictionary } from './feedback.i18n';
import { FeedbackStore } from './feedback.store';
import { UnusableImageError, imageBytes } from './image';

type Problem = 'note' | 'image' | 'server' | 'limited';

/** A picked image: what the person sees (name, size) and what is sent. */
interface Picked {
  name: string;
  size: number;
  bytes: Uint8Array;
}

/**
 * The feedback sheet of a test build (board Feedback, UJ-13.S4, S9, E6): a note, an optional image,
 * what is sent along (page, build, language, screen), the thanks with the item's number and time,
 * and the person's own items, live (Mein Feedback). Loaded only when the person opens it; its store
 * and its texts come with it.
 */
@Component({
  selector: 'sk-feedback-sheet',
  imports: [Button, Chip, Field, Icon, Input],
  templateUrl: './feedback.sheet.html',
  providers: [FeedbackStore],
  host: {
    class: 'sk-fb-layer',
    '(keydown.escape)': 'closed.emit()',
  },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FeedbackSheet {
  protected readonly i18n = inject(I18n);
  protected readonly store = inject(FeedbackStore);
  private readonly session = inject(SessionStore);
  private readonly window = inject(DOCUMENT).defaultView;
  private readonly injector = inject(Injector);
  private readonly note = viewChild<ElementRef<HTMLTextAreaElement>>('note');

  /** The route of the page the sheet was opened on. */
  readonly route = input.required<string>();
  /** The person closed the sheet (Abbrechen, Zurück zur Seite, the close button, Escape). */
  readonly closed = output<void>();

  protected readonly view = signal<'form' | 'sent'>('form');
  protected readonly text = signal('');
  protected readonly image = signal<Picked | null>(null);
  protected readonly sending = signal(false);
  protected readonly problem = signal<Problem | null>(null);
  protected readonly sent = signal<FeedbackItem | null>(null);
  protected readonly sentWithImage = signal(false);

  protected readonly build = computed(() => this.session.me()?.build ?? '');
  protected readonly viewport = signal(this.measure());
  protected readonly Closed = FeedbackStatus.FEEDBACK_STATUS_CLOSED;

  constructor() {
    cardTexts(['feedback', feedbackDictionary]);
    afterNextRender(() => this.note()?.nativeElement.focus());
  }

  private measure(): string {
    return this.window ? `${this.window.innerWidth} × ${this.window.innerHeight}` : '';
  }

  /** "1,4 MB", "350 KB". */
  protected size(bytes: number): string {
    const locale = this.i18n.locale();
    if (bytes >= 1024 * 1024) {
      const size = new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(bytes / (1024 * 1024));
      return this.i18n.t('feedback.size.mb', { size });
    }
    return this.i18n.t('feedback.size.kb', { size: Math.max(1, Math.round(bytes / 1024)) });
  }

  /** "Heute, 14:02" for an item of today on the server's clock, else "05.12.2026". */
  protected when(item: FeedbackItem): string {
    const at = item.createdAt;
    if (!at) return '';
    const today = this.session.me()?.today;
    const day = new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Zurich' }).format(at);
    const todayIso = today
      ? `${today.year}-${String(today.month).padStart(2, '0')}-${String(today.day).padStart(2, '0')}`
      : '';
    if (day === todayIso) return this.i18n.t('feedback.mine.today', { time: zurichTime(at.toISOString()) });
    const locale = this.i18n.locale();
    return new Intl.DateTimeFormat(locale === 'en' ? 'en-CH' : locale, {
      day: '2-digit',
      month: '2-digit',
      year: 'numeric',
      timeZone: 'Europe/Zurich',
    }).format(at);
  }

  protected meta(item: FeedbackItem): string {
    const params = { number: String(item.number), when: this.when(item) };
    return item.status === FeedbackStatus.FEEDBACK_STATUS_CLOSED
      ? this.i18n.t('feedback.mine.closedMeta', { ...params, ref: item.closedRef })
      : this.i18n.t('feedback.mine.openMeta', { ...params, route: item.route });
  }

  protected sentMeta(): string {
    const item = this.sent();
    if (!item?.createdAt) return '';
    return this.i18n.t('feedback.sent.meta', {
      number: String(item.number),
      time: zurichTime(item.createdAt.toISOString()),
    });
  }

  protected async pick(input: HTMLInputElement): Promise<void> {
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    try {
      this.image.set({ name: file.name, size: file.size, bytes: await imageBytes(file) });
      this.problem.set(null);
    } catch (error) {
      if (!(error instanceof UnusableImageError)) console.warn('reading the image failed', error);
      this.problem.set('image');
    }
  }

  protected detach(): void {
    this.image.set(null);
  }

  protected async send(event: Event): Promise<void> {
    event.preventDefault();
    if (this.sending()) return;
    const note = this.text().trim();
    if (!note) {
      this.problem.set('note');
      return;
    }
    const image = this.image();
    this.sending.set(true);
    this.problem.set(null);
    try {
      const item = await this.store.send({
        note,
        route: this.route(),
        locale: this.i18n.locale(),
        viewport: this.measure(),
        image: image ? { data: image.bytes, name: image.name } : undefined,
      });
      this.sent.set(item);
      this.sentWithImage.set(item.hasImage);
      this.view.set('sent');
    } catch (error) {
      console.warn('sending feedback failed', error);
      // RESOURCE_EXHAUSTED: too many items this hour, or no room for more (REQ-TECH-QA-011).
      this.problem.set(
        error instanceof GrpcError && error.code === GrpcStatus.RESOURCE_EXHAUSTED ? 'limited' : 'server',
      );
    } finally {
      this.sending.set(false);
    }
  }

  /** Weiteres Feedback: an empty form. */
  protected again(): void {
    this.text.set('');
    this.image.set(null);
    this.problem.set(null);
    this.viewport.set(this.measure());
    this.view.set('form');
    afterNextRender(() => this.note()?.nativeElement.focus(), { injector: this.injector });
  }
}
