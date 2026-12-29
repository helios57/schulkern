import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { MyChild } from '../../../../gen/schulkern/core/v1/family';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { EnrolledBy } from '../../../../gen/schulkern/epochs/v1/enrolment_rules';
import { coachMessage } from '../../../core/coach-message';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { Icon } from '../../../ui/icon';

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
  /** The child a guardian looks at; undefined on the student's own plan. */
  readonly child = input<MyChild | undefined>();
  /** The name of the student staff look at who may not act for her; empty for the family. */
  readonly behalf = input('');

  /** The window is over, and the reader, who changed the plan until then, asks somebody else now. */
  readonly closed = input(false);

  protected readonly text = computed(() => {
    if (this.closed()) {
      if (this.session.view() === Role.ROLE_SECRETARY) return this.i18n.t('plan.closed.staff');
      return this.i18n.t(this.coach() ? 'plan.closed.coach' : 'plan.closed.office');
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
