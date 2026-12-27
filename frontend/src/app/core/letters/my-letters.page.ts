import { ChangeDetectionStrategy, Component, DOCUMENT, effect, inject, signal, untracked } from '@angular/core';
import { Letter } from '../../../gen/schulkern/core/v1/letters';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { numericDate } from '../people/labels';
import { saveFile } from '../save-file';
import { whyNot } from './child-letters.page';
import { LettersApi } from './letters.api';

/** *Briefe der Schule* of a guardian (boards MyLetters, MyLettersPhone; slice 9B.49; REQ-CUST-COMM-034; UJ-19.S53): what was sent to her about her children, the latest first. Live. */
@Component({
  selector: 'sk-my-letters-page',
  imports: [Button, Icon],
  template: `
    <header class="sk-pagehead">
      <h1 class="sk-h1">{{ i18n.t('letters.mine') }}</h1>
    </header>
    <p class="sk-m0">{{ i18n.t('letters.mine.lead') }}</p>
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="letters.unloaded">{{ i18n.t('letters.unloaded') }}</p>
      <button skButton class="sk-self-start" (click)="load()">{{ i18n.t('letters.retry') }}</button>
    }
    @if (problem(); as text) {
      <p class="sk-error sk-m0" role="alert" data-e2e="letters.failed">{{ text }}</p>
    }
    @if (letters(); as all) {
      <ul class="sk-lt-list">
        @for (l of all; track l.id) {
          <li class="sk-card" data-e2e="letters.mine.letter">
            <div class="sk-min0">
              <h2 class="sk-h3 sk-m0 sk-wrap-anywhere">{{ l.title }}</h2>
              <span class="sk-sm sk-muted sk-num sk-block">{{ l.childName }} · {{ numericDate(l.datedOn) }}</span>
            </div>
            <div class="sk-actions">
              <button
                skButton
                variant="primary"
                [disabled]="busy()"
                [attr.aria-label]="[i18n.t('letters.open'), l.title].join(': ')"
                (click)="open(l)"
                data-e2e="letters.open"
              >
                <sk-icon name="download" />{{ i18n.t('letters.open') }}
              </button>
            </div>
          </li>
        }
      </ul>
      @if (all.length === 0) {
        <p class="sk-empty" data-e2e="letters.mine.none">{{ i18n.t('letters.mine.none') }}</p>
      }
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MyLettersPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LettersApi);
  private readonly document = inject(DOCUMENT);
  protected readonly numericDate = numericDate;
  protected readonly letters = signal<readonly Letter[] | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly problem = signal('');
  protected readonly busy = signal(false);
  private latest = 0;

  constructor() {
    effect(() => {
      this.api.changed();
      untracked(() => void this.load());
    });
  }

  protected async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const letters = await this.api.mine();
      if (mine !== this.latest) return;
      this.letters.set(letters);
      this.failed.set(false);
    } catch (error) {
      console.warn('the letters did not load', error);
      if (mine === this.latest) this.failed.set(true);
    }
  }

  protected async open(l: Letter): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.problem.set('');
    try {
      saveFile(this.document, await this.api.open(l.id));
    } catch (error) {
      console.warn('the letter did not open', error);
      this.problem.set(whyNot(this.i18n, error, 'letters.failed'));
    } finally {
      this.busy.set(false);
    }
  }
}
