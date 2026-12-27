import { ChangeDetectionStrategy, Component } from '@angular/core';
import { cardTexts } from '../lazy-card';
import { Leave, LeaveQuestion } from '../leave';
import { LettersApi } from './letters.api';
import { lettersDictionary } from './letters.i18n';
import { SignatureCard } from './signature-card';

/** *Meine Unterschrift* on the page of the own account (board Account; slice 9B.51; REQ-CUST-COMM-031; UJ-11.S71): for whoever leads the school or coaches a child; anybody else sees nothing. It brings its texts along. */
@Component({
  selector: 'sk-own-signature',
  imports: [LeaveQuestion, SignatureCard],
  providers: [Leave, LettersApi],
  template: `
    @if (ready()) {
      <sk-leave class="sk-own-leave" />
      <sk-signature-card heading="sk-h3" />
    }
  `,
  host: { class: 'sk-own-signature' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OwnSignature {
  protected readonly ready = cardTexts(['letters', lettersDictionary]);
}
