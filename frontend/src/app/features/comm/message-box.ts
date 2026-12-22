import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import type { Attachment } from '../../../gen/schulkern/comm/v1/announcements';
import { I18n } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { FileRefused, Files, MESSAGE_FILES } from './files';
import { fileMeta, typeNames } from './labels';
import { MessageDraft } from './messages.api';

/** The most files a message has, and the longest text. */
const MOST_FILES = 5;
export const MAX_TEXT = 4000;

/** The text and the files of a message with *Senden* (board Messages); what is typed lives in the draft of the conversation. */
@Component({
  selector: 'sk-message-box',
  imports: [Button, Field, Icon, Input],
  templateUrl: './message-box.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MessageBox {
  protected readonly i18n = inject(I18n);
  private readonly files = inject(Files);
  protected readonly value = value;
  protected readonly fileMeta = fileMeta;
  protected readonly maxText = MAX_TEXT;

  readonly draft = input.required<MessageDraft>();
  readonly label = input.required<string>();
  /** The media types and the size the school allows. */
  readonly types = input.required<readonly string[]>();
  readonly megabytes = input.required<number>();
  /** Nobody would read a message: what is typed stays, but cannot be sent. */
  readonly closed = input(false);
  readonly textError = input('');
  readonly send = output();

  protected readonly limits = computed(() => ({ types: typeNames(this.types()), mb: this.megabytes() }));
  protected readonly accept = computed(() => this.types().join(','));
  protected readonly room = computed(() => this.draft().files().length < MOST_FILES && !this.closed());

  protected async pick(event: Event): Promise<void> {
    const box = event.target as HTMLInputElement;
    const chosen = [...(box.files ?? [])];
    box.value = '';
    // The draft of the conversation she is in now: an upload that ends when she looks at another one stays here.
    const draft = this.draft();
    draft.error.set('');
    for (const file of chosen.slice(0, MOST_FILES - draft.files().length)) {
      draft.uploading.update((n) => n + 1);
      try {
        const stored = await this.upload(file);
        draft.files.update((all) => [...all, stored]);
      } catch (error) {
        const problem = error instanceof FileRefused ? error.problem : 'other';
        const why =
          problem === 'type'
            ? this.i18n.t('comm.error.file.type', this.limits())
            : problem === 'size'
              ? this.i18n.t('comm.error.file.size', this.limits())
              : this.i18n.t('comm.error.file.other');
        draft.error.set(`${file.name}: ${why}`);
      } finally {
        draft.uploading.update((n) => n - 1);
      }
    }
  }

  /** A picture is drawn again, so it carries no place. */
  private upload(file: File): Promise<Attachment> {
    if (!file.type.startsWith('image/') || !this.types().includes(file.type)) return this.check(file);
    return this.files.uploadPhoto(file, this.types(), MESSAGE_FILES, file.name.replace(/\.[^.]*$/, ''));
  }

  private async check(file: File): Promise<Attachment> {
    if (file.size > this.megabytes() * 1024 * 1024) throw new FileRefused('size');
    return this.files.upload(file, MESSAGE_FILES);
  }

  protected remove(file: Attachment): void {
    this.draft().files.update((all) => all.filter((f) => f.id !== file.id));
  }
}
