import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { MyChild } from '../../../../gen/schulkern/core/v1/family';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { Epoch } from '../../../../gen/schulkern/epochs/v1/catalog';
import { EnrolledBy } from '../../../../gen/schulkern/epochs/v1/enrolment_rules';
import { coachMessage } from '../../../core/coach-message';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { Icon } from '../../../ui/icon';
import { windowOver } from './plan';

/** What a page knows of its reader. */
export interface PlanReader {
  /** She changes the plan as far as the rule of the level goes; false for whoever only reads it. */
  canAct: boolean;
  /** The coach confirmed the plan (`bound`). */
  bound: boolean;
  /** Staff act for the student. */
  staff: boolean;
  /** Staff who enrol after the window too (the coach, her deputy, the school admin). */
  decides?: boolean;
  /** The child a guardian looks at. */
  child?: MyChild | undefined;
}

/**
 * The window is over and the page says whom to ask, for all four pages: the whole family, whoever of it enrolled until then (nobody of
 * it does now, REQ-CUST-ACAD-008), and staff who do not decide. Not for an information-only link, and not for whoever is told
 * already that the coach confirmed the plan.
 */
export function asksWhom(epoch: Pick<Epoch, 'state' | 'enrolmentClosed'> | undefined, reader: PlanReader): boolean {
  if (!windowOver(epoch) || reader.child?.infoOnly) return false;
  return reader.staff ? reader.canAct && !reader.decides : !(reader.canAct && reader.bound);
}

/**
 * Who enrols, instead of the buttons on a plan the reader only reads (issue 423; REQ-CUST-ACAD-085; UJ-02.S101, S103; boards Planner,
 * Browse, OfferingInfo and SelfModule): *Das Einschreiben macht der Coach* or *… macht Nora selbst*, with *Nachricht an den Coach* while the
 * school has messages. With `closed` it says instead that the window is over and whom to ask: the coach, the office where she has none,
 * and the secretary, who enrols nobody then either, the coach or the school admin (REQ-CUST-ACAD-008; UJ-02.E6).
 */
@Component({
  selector: 'sk-who-enrols',
  imports: [Icon, RouterLink],
  template: `
    <div class="sk-notice-line" role="status" [attr.data-e2e]="closed() ? 'plan.closed' : 'plan.readonly'">
      <sk-icon [name]="closed() ? 'clock' : 'info'" /><span>{{ text() }}</span>
    </div>
    @if (message(); as m) {
      <div class="sk-actions">
        <a [routerLink]="m.link" [queryParams]="m.params" class="sk-btn" data-e2e="plan.message"
          ><sk-icon name="send" />{{ i18n.t('plan.readonly.message') }}</a
        >
      </div>
    }
  `,
  host: { class: 'sk-vstack sk-vstack--tight' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WhoEnrols {
  protected readonly i18n = inject(I18n);
  private readonly session = inject(SessionStore);

  /** Who enrols the student, as the server says. */
  readonly by = input(EnrolledBy.ENROLLED_BY_UNSPECIFIED);
  /** The account of her coach; empty for none. */
  readonly coach = input('');
  /** The name of her coach, which the closed window names. */
  readonly coachName = input('');
  /** The child a guardian looks at; undefined on the student's own plan. */
  readonly child = input<MyChild | undefined>();
  /** The name of the student staff look at who may not act for her; empty for the family. */
  readonly behalf = input('');

  /** The window is over, and the reader asks somebody else now (`asksWhom`). */
  readonly closed = input(false);

  protected readonly text = computed(() => {
    if (this.closed()) {
      const coach = this.coachName();
      if (this.session.view() === Role.ROLE_SECRETARY)
        return this.i18n.t(coach ? 'plan.closed.staff' : 'plan.closed.admin', { coach });
      return this.i18n.t(coach ? 'plan.closed.coach' : 'plan.closed.office', { coach });
    }
    if (this.behalf()) return this.i18n.t('plan.readonly.login', { name: this.behalf() });
    const name = this.child()?.firstName ?? '';
    if (this.child()?.infoOnly) return this.i18n.t('plan.readonly.info', { name });
    switch (this.by()) {
      case EnrolledBy.ENROLLED_BY_STUDENT:
        return this.i18n.t('plan.readonly.self', { name });
      case EnrolledBy.ENROLLED_BY_GUARDIAN:
        return this.i18n.t('plan.readonly.parents');
      default:
        return this.i18n.t('plan.readonly.coach');
    }
  });
  protected readonly message = computed(() =>
    this.behalf() || this.child()?.infoOnly
      ? undefined
      : coachMessage(this.session, this.child()?.studentId ?? '', this.coach()),
  );
}
