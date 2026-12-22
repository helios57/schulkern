import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { MyChild } from '../../../../gen/schulkern/core/v1/family';
import { EnrolledBy } from '../../../../gen/schulkern/epochs/v1/enrolment_rules';
import { coachMessage } from '../../../core/coach-message';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { Icon } from '../../../ui/icon';

/**
 * Who enrols, instead of the buttons on a plan the reader only reads (issue #423; REQ-CUST-ACAD-085; UJ-02.S101, S103; boards Planner,
 * Browse, OfferingInfo and SelfModule): *Das Einschreiben macht der Coach* or *… macht Nora selbst*, with *Nachricht an den Coach* while the
 * school has messages.
 */
@Component({
  selector: 'sk-who-enrols',
  imports: [Icon, RouterLink],
  template: `
    <div class="sk-notice-line" role="status" data-e2e="plan.readonly">
      <sk-icon name="info" /><span>{{ text() }}</span>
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
  readonly by = input.required<EnrolledBy>();
  /** The account of her coach; empty for none. */
  readonly coach = input('');
  /** The child a guardian looks at; undefined on the student's own plan. */
  readonly child = input<MyChild | undefined>();
  /** The name of the student staff look at who may not act for her; empty for the family. */
  readonly behalf = input('');

  protected readonly text = computed(() => {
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
