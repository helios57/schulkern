import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { ConsentDecision } from '../../../gen/schulkern/comm/v1/announcements';
import { I18n } from '../../core/i18n/i18n';
import { zurichDateTime } from '../../core/people/labels';

/**
 * Who decided what about a consent (boards Consents and AnnouncementDetail; UJ-04.S5, E54): every guardian who may consent with her yes or
 * no, and whose no holds against the yes of another.
 */
@Component({
  selector: 'sk-decisions',
  template: `
    @if (decisions().length > 0) {
      <ul class="sk-cm-plain sk-sm" [attr.aria-label]="i18n.t('comm.decisions')">
        @for (d of decisions(); track $index) {
          <li class="sk-num" data-e2e="consents.decision">{{ text(d) }}</li>
        }
      </ul>
    }
    @if (against(); as name) {
      <p class="sk-sm sk-m0" data-e2e="consents.against">{{ i18n.t('comm.decisions.against', { name }) }}</p>
    }
  `,
  host: { class: 'sk-block' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Decisions {
  readonly decisions = input.required<readonly ConsentDecision[]>();
  protected readonly i18n = inject(I18n);
  /** The other guardian whose no holds although somebody said yes. */
  protected readonly against = computed(() => {
    const holding = this.decisions().filter((d) => d.holds);
    if (!holding.some((d) => d.agrees)) return '';
    return holding.find((d) => !d.agrees && !d.own)?.name ?? '';
  });

  /** "Du: Ja, 21.09.2026, 10:12", or for the office "Reto Wyss: Nein, … · vom Papier eingetragen von Andrea Keller («Ordner 3»)". */
  protected text(d: ConsentDecision): string {
    const name = d.own ? this.i18n.t('comm.decisions.you') : d.name;
    const answer = d.agrees ? 'comm.decisions.yes' : 'comm.decisions.no';
    const parts = [this.i18n.t(answer, { name, at: zurichDateTime(d.at) })];
    if (d.enteredBy) {
      const paper = this.i18n.t('comm.decisions.paper', { name: d.enteredBy });
      parts.push(d.note ? `${paper} («${d.note}»)` : paper);
    }
    if (d.waiting) parts.push(this.i18n.t('comm.decisions.waiting'));
    else if (!d.holds) parts.push(this.i18n.t('comm.decisions.old'));
    return parts.join(' · ');
  }
}

/** What the caller herself decided about the text that holds now: first what waits for the office, then what holds. */
export const ownDecision = (list: readonly ConsentDecision[]) =>
  list.find((d) => d.own && d.waiting) ?? list.find((d) => d.own && d.holds);

/** Her answer was for an older text, and she has not decided about this one. */
export const askedAgain = (list: readonly ConsentDecision[]) =>
  !ownDecision(list) && list.some((d) => d.own && !d.holds);
