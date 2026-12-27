import { ChangeDetectionStrategy, Component, effect, inject, input, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { Letter } from '../../../gen/schulkern/core/v1/letters';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { cardTexts } from '../lazy-card';
import { numericDate } from '../people/labels';
import { officeView } from '../people/office';
import { SessionStore } from '../rpc/session.store';
import { LettersApi } from './letters.api';
import { lettersDictionary } from './letters.i18n';

/** *Briefe* on the page of a child (board PersonDetail; slice 9B.49; UJ-19.S51): the latest letters for the office and the way to all of them and to a new one. For anybody else, and about
 * the reader's own child, there is no card. Live. */
@Component({
  selector: 'sk-letters-card',
  imports: [Icon, RouterLink],
  providers: [LettersApi],
  template: `
    @if (ready() && letters(); as all) {
      <section class="sk-card sk-vstack" aria-labelledby="lt-card" data-e2e="lettersCard">
        <h2 class="sk-h3 sk-m0" id="lt-card">{{ i18n.t('letters.title') }}</h2>
        @for (l of all.slice(0, 3); track l.id) {
          <div class="sk-min0" data-e2e="lettersCard.letter">
            <span class="sk-block sk-wrap-anywhere">{{ l.title }}</span>
            <span class="sk-xs sk-muted sk-num">{{ numericDate(l.datedOn) }}</span>
          </div>
        } @empty {
          <p class="sk-sm sk-muted sk-m0">{{ i18n.t('letters.card.none') }}</p>
        }
        <a class="sk-row" [routerLink]="['/letters/of', studentId()]" data-e2e="lettersCard.open">
          <span class="sk-grow sk-strong">{{ i18n.t('letters.card.all') }}</span>
          <sk-icon name="chevron" />
        </a>
        <a class="sk-row" [routerLink]="['/letters/of', studentId(), 'new']" data-e2e="lettersCard.write">
          <span class="sk-grow sk-strong">{{ i18n.t('letters.write') }}</span>
          <sk-icon name="chevron" />
        </a>
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LettersCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LettersApi);
  private readonly session = inject(SessionStore);
  readonly studentId = input.required<string>();
  protected readonly numericDate = numericDate;
  protected readonly ready = cardTexts(['letters', lettersDictionary]);
  protected readonly letters = signal<readonly Letter[] | undefined>(undefined);
  private latest = 0;

  constructor() {
    let shown = '';
    effect(() => {
      const id = this.studentId();
      const office = officeView(this.session.view());
      this.api.changed();
      untracked(() => {
        if (shown !== id || !office) this.letters.set(undefined);
        shown = id;
        if (office) void this.load(id);
      });
    });
  }

  private async load(studentId: string): Promise<void> {
    const mine = ++this.latest;
    try {
      const answer = await this.api.of({ studentId, trialChildId: '' });
      if (mine === this.latest) this.letters.set(answer.letters);
    } catch (error) {
      if (mine !== this.latest) return;
      this.letters.set(undefined);
      console.warn('the letters of a child did not load', error);
    }
  }
}
