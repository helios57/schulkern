import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  DestroyRef,
  computed,
  inject,
  input,
  signal,
} from '@angular/core';
import { GetOwnSignatureResponse } from '../../../gen/schulkern/core/v1/letters';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { Leave } from '../leave';
import { value } from '../people/labels';
import { SaveNote } from '../settings/save-note';
import { LettersApi } from './letters.api';
import { shown, signatureFromFile } from './signature-file';

/** *Meine Unterschrift* (board LetterSettings; slice 9B.49; REQ-CUST-COMM-031; UJ-19.S50, UJ-11.S71): the picture that stands below the letters and the year reports she signs, and for the school leadership the function below her name in a letter. Only she sees and changes them. */
@Component({
  selector: 'sk-signature-card',
  imports: [Button, Field, Icon, Input, SaveNote],
  template: `
    @if (there()) {
      <h2 [class]="heading() + ' sk-m0'">{{ i18n.t('letters.signature') }}</h2>
      <p class="sk-sm sk-muted sk-m0" data-e2e="letters.signature.lead">
        {{ i18n.t(there()!.signs ? 'letters.signature.lead' : 'letters.signature.over') }}
      </p>
    }
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert">{{ i18n.t('letters.unloaded') }}</p>
      <button skButton class="sk-self-start" (click)="load()">{{ i18n.t('letters.retry') }}</button>
    }
    @if (there(); as s) {
      @if (s.leads) {
        <sk-field [label]="i18n.t('letters.function')" [help]="i18n.t('letters.function.help')">
          <input
            skInput
            maxlength="80"
            autocomplete="off"
            [value]="typed() ?? s.function"
            (input)="type(value($event))"
            data-e2e="letters.function"
          />
        </sk-field>
      }
      @if (picture(); as src) {
        <!-- eslint-disable-next-line @angular-eslint/template/prefer-ngsrc -- one small picture; the directive takes no data: address -->
        <img class="sk-lt-signature" [src]="src" [alt]="i18n.t('letters.signature')" data-e2e="letters.signature" />
      } @else if (s.unreadable && !remove()) {
        <p class="sk-error sk-m0" data-e2e="letters.signature.unreadable">
          {{ i18n.t(s.signs ? 'letters.signature.unreadable' : 'letters.signature.shut') }}
        </p>
      } @else if (s.signs) {
        <p class="sk-sm sk-muted sk-m0" data-e2e="letters.signature.none">{{ i18n.t('letters.signature.none') }}</p>
      }
      <div class="sk-actions">
        @if (s.signs) {
          <label class="sk-btn sk-lt-upload">
            <sk-icon name="image" />{{ i18n.t('letters.signature.choose') }}
            <input
              class="sk-vh"
              type="file"
              accept="image/png,image/jpeg"
              (change)="choose($event)"
              data-e2e="letters.signature.file"
            />
          </label>
        }
        @if (picture() || (s.unreadable && !remove())) {
          <button skButton (click)="drop()" data-e2e="letters.signature.remove">
            <sk-icon name="trash" />{{ i18n.t('letters.signature.remove') }}
          </button>
        }
      </div>
      <sk-save-note
        okId="letters.signature.saved"
        badId="letters.signature.failed"
        [saved]="saved()"
        [failed]="problem()"
      />
      @if (s.signs || remove()) {
        <button
          skButton
          variant="primary"
          class="sk-self-start"
          [disabled]="busy()"
          (click)="save()"
          data-e2e="letters.signature.save"
        >
          {{ i18n.t('letters.save') }}
        </button>
      }
    }
  `,
  host: { '[class]': "there() || failed() ? 'sk-card sk-vstack' : ''" },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SignatureCard {
  /** The size of its heading, as the cards beside it have it. */
  readonly heading = input('sk-h2');
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LettersApi);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly now = signal<GetOwnSignatureResponse | undefined>(undefined);
  /** What she signs with, for whoever signs papers of the school; whoever signs nothing any more still finds the picture she stored, and that it is gone. */
  protected readonly there = computed(() => {
    const now = this.now();
    return now && (now.signs || now.picture.length > 0 || now.unreadable || this.busy() || this.saved())
      ? now
      : undefined;
  });
  protected readonly typed = signal<string | undefined>(undefined);
  private readonly chosen = signal<Uint8Array | undefined>(undefined);
  protected readonly remove = signal(false);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  protected readonly problem = signal('');
  protected readonly picture = computed(() => {
    const bytes = this.chosen() ?? (this.remove() ? undefined : this.now()?.picture);
    return bytes?.length ? shown(bytes) : '';
  });
  private key = crypto.randomUUID();

  constructor() {
    const watched = inject(Leave).watch({
      dirty: () => this.typed() !== undefined || !!this.chosen() || this.remove(),
      discard: () => this.clear(),
    });
    inject(DestroyRef).onDestroy(watched);
    void this.load();
  }

  private clear(): void {
    this.typed.set(undefined);
    this.chosen.set(undefined);
    this.remove.set(false);
  }

  protected async load(): Promise<void> {
    try {
      this.now.set(await this.api.signature());
      this.failed.set(false);
    } catch (error) {
      console.warn('the signature did not load', error);
      this.failed.set(true);
    }
  }

  private moved(): void {
    this.key = crypto.randomUUID();
    this.saved.set('');
    this.problem.set('');
  }

  protected type(text: string): void {
    this.moved();
    this.typed.set(text);
  }

  protected async choose(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    const small = await signatureFromFile(file, this.document);
    input.value = '';
    this.moved();
    if (!small) {
      this.problem.set(this.i18n.t('letters.signature.bad'));
      return;
    }
    this.chosen.set(small);
    this.remove.set(false);
  }

  protected drop(): void {
    this.moved();
    this.chosen.set(undefined);
    this.remove.set(true);
  }

  protected async save(): Promise<void> {
    const was = this.now();
    if (!was || this.busy()) return;
    this.busy.set(true);
    this.saved.set('');
    this.problem.set('');
    try {
      await this.api.saveSignature({
        idempotencyKey: this.key,
        function: was.leads ? (this.typed() ?? was.function) : '',
        picture: this.chosen() ?? new Uint8Array(),
        removePicture: this.remove(),
      });
      await this.load();
      this.clear();
      this.key = crypto.randomUUID();
      this.saved.set(this.i18n.t('letters.saved'));
    } catch (error) {
      console.warn('the signature was not saved', error);
      this.problem.set(this.i18n.t('letters.failed'));
    } finally {
      this.busy.set(false);
    }
  }
}
