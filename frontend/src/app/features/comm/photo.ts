import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { I18n } from '../../core/i18n/i18n';
import { Icon } from '../../ui/icon';
import { Files } from './files';

/**
 * One photo of a letter, read with the session like every file; a click opens it alone. A photo that is no longer there (a consent was
 * revoked meanwhile) shows only its frame.
 */
@Component({
  selector: 'sk-comm-photo',
  imports: [Icon],
  template: `
    @if (url(); as u) {
      <a [href]="u" target="_blank" rel="noopener" [attr.aria-label]="i18n.t('comm.photo.open', { name: label() })">
        <!-- eslint-disable-next-line @angular-eslint/template/prefer-ngsrc -- the directive takes no blob: address -->
        <img [src]="u" [alt]="label()" data-e2e="comm.photo.image" />
      </a>
    } @else {
      <span class="sk-cm-frame"><sk-icon name="image" /></span>
    }
  `,
  host: { class: 'sk-cm-photo' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CommPhoto {
  readonly file = input.required<string>();
  readonly label = input.required<string>();
  protected readonly i18n = inject(I18n);
  private readonly files = inject(Files);
  protected readonly url = signal('');

  constructor() {
    let latest = 0;
    effect(() => {
      const id = this.file();
      const call = ++latest;
      untracked(() => {
        this.show('');
        this.files.blob(id).then(
          (data) => call === latest && this.show(URL.createObjectURL(data)),
          () => undefined,
        );
      });
    });
    inject(DestroyRef).onDestroy(() => {
      latest++;
      this.show('');
    });
  }

  private show(object: string): void {
    if (this.url()) URL.revokeObjectURL(this.url());
    this.url.set(object);
  }
}
