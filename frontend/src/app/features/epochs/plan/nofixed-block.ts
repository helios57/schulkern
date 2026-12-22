import { OwnText } from './own-text';
import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { Enrolment, EnrolmentStatus } from '../../../../gen/schulkern/epochs/v1/plans';
import { SelfModuleState } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { colourOf } from '../teacher/offering-labels';
import { kindName } from '../teacher/labels';
import { PlanModel, offeringTitle, tenths, trialChip } from './plan';
import { stateKey } from './self-module';

/** One card of the block: a module of the plan without a fixed time, or a self module without a window. */
export interface NoFixedCard {
  id: string;
  title: string;
  link: string;
  ws: string;
  kind: string;
  teachers: string;
  colour: number;
  /** The name of its time grid when it is another one than the student's (REQ-CUST-ACAD-065): the frame. */
  grid?: string;
  /** The module does not count in the evaluation: its hours are in no sum. */
  excluded?: boolean;
  chip?: { key: I18nKey; tone: 'ok' | 'warn' };
  /** The enrolment a card can remove; none for a self module. */
  held?: { enrolment: Enrolment; offering: Offering };
}

/** The WS of the plan that have no fixed time and count, in tenths (a trial counts nothing yet, a module that does not count never). */
export function noFixedTenths(m: PlanModel): number {
  const own = m.noFixedTime
    .filter(
      (n) =>
        (n.enrolment.status === EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED ||
          n.enrolment.status === EnrolmentStatus.ENROLMENT_STATUS_REQUESTED) &&
        !n.enrolment.trial &&
        !n.offering.excludedFromEvaluation,
    )
    .reduce((sum, n) => sum + n.offering.workloadTenths, 0);
  const self = m.selfNoFixed.reduce((sum, s) => sum + (s.fields?.workloadTenths ?? 0), 0);
  return own + self;
}

/**
 * The block *Ohne feste Zeit* above the week grid (slice 2F.9a, REQ-CUST-ACAD-053; UJ-15.S48): one card per module of
 * the plan that holds no time window, shaped like the cards of the grid, a trial marked *Schnuppern*; nothing when
 * there is none. The planner, *Meine Woche* (student and guardian) and the coach's plan show the same block; the planner
 * makes it `editable` (links, *Entfernen*, the self modules that wait for a decision). On a phone it stands before the days.
 */
@Component({
  selector: 'sk-nofixed-block',
  imports: [Chip, Icon, OwnText, RouterLink],
  templateUrl: './nofixed-block.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NoFixedBlock {
  protected readonly i18n = inject(I18n);
  readonly model = input.required<PlanModel>();
  /** The planner: titles link to the offering, self modules that wait for a decision are listed, *Entfernen* may show. */
  readonly editable = input(false);
  readonly canRemove = input(false);
  readonly busy = input(false);
  readonly removed = output<{ enrolment: Enrolment; offering: Offering }>();

  private readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));

  protected readonly cards = computed<NoFixedCard[]>(() => {
    const m = this.model();
    const ws = (t: number) => (t > 0 ? this.i18n.t('plan.ws', { n: tenths(t, this.decimal()) }) : '');
    return [
      ...m.noFixedTime.map((n) => ({
        id: n.offering.id,
        title: offeringTitle(n.offering),
        link: `/plan/offerings/${n.offering.id}`,
        ws: ws(n.offering.workloadTenths),
        kind: n.offering.typeLabel || kindName(this.i18n, n.offering.moduleKind),
        teachers: n.offering.teacherNames.join(', '),
        colour: colourOf(n.offering),
        grid: n.offering.otherGrid ? n.offering.gridName : '',
        excluded: n.offering.excludedFromEvaluation,
        chip:
          trialChip(n.enrolment) ??
          (n.enrolment.status === EnrolmentStatus.ENROLMENT_STATUS_PENDING
            ? { key: 'plan.waiting' as const, tone: 'warn' as const }
            : undefined),
        held: n,
      })),
      ...(this.editable() ? m.selfOutside : m.selfNoFixed).map((s) => ({
        id: s.id,
        title: s.fields?.title ?? '',
        link: `/plan/self-module/${s.id}`,
        ws: ws(s.fields?.workloadTenths ?? 0),
        kind: s.typeLabel || this.i18n.t('plan.self.tag'),
        teachers: '',
        colour: s.typeColour || 0,
        chip: this.editable()
          ? {
              key: stateKey(s),
              tone: s.state === SelfModuleState.SELF_MODULE_STATE_APPROVED ? ('ok' as const) : ('warn' as const),
            }
          : undefined,
        held: undefined,
      })),
    ];
  });

  protected removable(c: NoFixedCard): boolean {
    return this.editable() && this.canRemove() && !!c.held && !c.held.offering.series?.wholeYear;
  }
}
