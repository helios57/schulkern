import { afterNextRender, ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { SessionStore } from '../../../core/rpc/session.store';
import { Button } from '../../../ui/button';
import { Icon } from '../../../ui/icon';
import { ModulesApi } from '../teacher/modules.api';
import { slotText } from '../teacher/offering-labels';
import { cancelConsequences } from './enrolments';

/** The soft rule of a cancel after the epoch started (PROTO-CONTRACTS §4). */
const EPOCH_STARTED = 'EPOCH_STARTED';

/**
 * *Angebot absagen* of the school admin (boards OfferingDetail and Enrolments; slice 2D.3, UJ-17.S40, E18): the
 * confirmation lists what the cancel does (from the server's preview: the enrolments it ends, and the warning
 * *Die Epoche läuft bereits.* once the epoch started, which needs a reason), an optional message, *Ja, absagen*
 * and *Nicht absagen*, which changes nothing. A teacher does not cancel an offering with enrolments
 * (UJ-14.E4): the panel says whom of the school admins she talks to.
 */
@Component({
  selector: 'sk-cancel-panel',
  imports: [Button, Icon],
  templateUrl: './cancel-panel.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CancelPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ModulesApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;

  readonly offering = input.required<Offering>();
  /** The question above the consequences: "Töpfern wirklich absagen?" (Enrolments), none on the offering's page. */
  readonly ask = input('');
  /** Opens the confirmation at once (the page's own *Angebot absagen* was the click). */
  readonly autoOpen = input(false);
  /** Told the offering as cancelled. No output: the live change may take this panel from the page before the answer, and then an output is lost. */
  readonly cancelled = input.required<(offering: Offering) => unknown>();
  protected readonly open = signal(false);
  protected readonly enrolments = signal(0);
  /** The offering has enrolments and the caller may not cancel it then; the count may be 0 (REQ-CUST-SAFE-012). */
  protected readonly refused = signal(false);
  /** Whom she talks to: the school admins. */
  protected readonly deciders = signal('');
  protected readonly started = signal(false);
  protected readonly reason = signal('');
  protected readonly reasonMissing = signal(false);
  protected readonly message = signal('');
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  /** A key per opened confirmation: a repeated click or a retry cancels once. */
  private key = crypto.randomUUID();
  constructor() {
    afterNextRender(() => {
      if (this.autoOpen()) void this.toggle();
    });
  }

  /** The IDs of the panel and its fields, one set per offering (the enrolments page holds several panels). */
  protected readonly ids = computed(() => {
    const id = this.offering().id;
    return { panel: `cancel-${id}`, reason: `cancel-reason-${id}`, message: `cancel-msg-${id}` };
  });
  protected readonly consequences = computed(() =>
    cancelConsequences(
      this.i18n,
      this.enrolments(),
      slotText(this.i18n, this.offering()),
      this.offering().teacherNames.join(', '),
    ),
  );

  /** Opens the confirmation with the server's preview, or closes it: *Nicht absagen* leaves everything as it is. */
  protected async toggle(): Promise<void> {
    if (this.open()) {
      this.open.set(false);
      return;
    }
    this.key = crypto.randomUUID();
    this.reason.set('');
    this.reasonMissing.set(false);
    this.message.set('');
    this.failed.set(false);
    try {
      const preview = await this.api.cancelWith(crypto.randomUUID(), this.offering().id, { preview: true });
      this.enrolments.set(preview.enrolments);
      this.refused.set(preview.held && this.session.view() !== Role.ROLE_SCHOOL_ADMIN);
      this.deciders.set(preview.deciderNames.join(', '));
      this.started.set(preview.warnings.includes(EPOCH_STARTED));
      this.open.set(true);
    } catch (error) {
      console.warn('the cancel could not be prepared', error);
      this.failed.set(true);
    }
  }

  /** *Ja, absagen*: after the start only with a reason; nothing is cancelled without one. */
  protected async confirm(): Promise<void> {
    if (this.busy()) return;
    const reason = this.reason().trim();
    this.reasonMissing.set(this.started() && reason === '');
    if (this.reasonMissing()) return;
    this.busy.set(true);
    const cancelled = this.cancelled();
    try {
      const answer = await this.api.cancelWith(this.key, this.offering().id, {
        overrideReason: reason,
        message: this.message().trim(),
      });
      if (answer.warnings.includes(EPOCH_STARTED)) {
        // The epoch started while the confirmation was open: the reason is asked for now.
        this.started.set(true);
        this.reasonMissing.set(true);
        this.key = crypto.randomUUID();
        return;
      }
      this.open.set(false);
      this.failed.set(false);
      if (answer.offering) cancelled(answer.offering);
    } catch (error) {
      console.warn('the offering was not cancelled', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
