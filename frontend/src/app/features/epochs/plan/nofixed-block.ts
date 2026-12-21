import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { EnrolmentStatus } from '../../../../gen/schulkern/epochs/v1/plans';
import { I18n } from '../../../core/i18n/i18n';
import { colourOf } from '../teacher/offering-labels';
import { kindName } from '../teacher/labels';
import { PlanModel, offeringTitle, tenths } from './plan';

/** One card of the block: a module of the plan without a fixed time, or an approved self module. */
export interface NoFixedCard {
  id: string;
  title: string;
  ws: string;
  meta: string;
  kind: string;
  colour: number;
  trial: boolean;
}

/** The WS of the plan that have no fixed time and count, in tenths (a trial counts nothing yet). */
export function noFixedTenths(m: PlanModel): number {
  const own = m.noFixedTime
    .filter((n) => n.enrolment.status === EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED && !n.enrolment.trial)
    .reduce((sum, n) => sum + n.offering.workloadTenths, 0);
  const self = m.selfNoFixed.reduce((sum, s) => sum + (s.fields?.workloadTenths ?? 0), 0);
  return own + self;
}

/**
 * The block *Ohne feste Zeit* above the week grid (slice W179, REQ-CUST-ACAD-053; UJ-15.S48): one card per module of
 * the plan that holds no time window, shaped like the cards of the grid, a trial marked *Schnuppern*. The planner, *Meine
 * Woche* (student and guardian) and the coach's plan show the same block; on a phone it stands before the days.
 */
@Component({
  selector: 'sk-nofixed-block',
  templateUrl: './nofixed-block.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NoFixedBlock {
  protected readonly i18n = inject(I18n);
  readonly model = input.required<PlanModel>();

  private readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));

  protected readonly cards = computed<NoFixedCard[]>(() => {
    const m = this.model();
    const ws = (t: number) => (t > 0 ? this.i18n.t('plan.ws', { n: tenths(t, this.decimal()) }) : '');
    return [
      ...m.noFixedTime.map((n) => ({
        id: n.offering.id,
        title: offeringTitle(n.offering),
        ws: ws(n.offering.workloadTenths),
        meta: [ws(n.offering.workloadTenths), n.offering.teacherNames.join(', ')].filter(Boolean).join(' · '),
        kind: n.offering.typeLabel || kindName(this.i18n, n.offering.moduleKind),
        colour: colourOf(n.offering),
        trial: n.enrolment.trial,
      })),
      ...m.selfNoFixed.map((s) => ({
        id: s.id,
        title: s.fields?.title ?? '',
        ws: ws(s.fields?.workloadTenths ?? 0),
        meta: ws(s.fields?.workloadTenths ?? 0),
        kind: s.typeLabel || this.i18n.t('plan.self.tag'),
        colour: s.typeColour || 0,
        trial: false,
      })),
    ];
  });
}
