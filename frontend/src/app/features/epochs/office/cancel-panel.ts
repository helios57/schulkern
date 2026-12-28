import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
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
 * and *Nicht absagen*, which changes nothing. A teacher's cancel of an offering with enrolments is a request to the school
 * admin (slice 2D.5, UJ-14.E4): the reason is required, the button reads *Anfrage senden*, and nothing is cancelled.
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
  /** The caller is not the school admin: with enrolments her cancel goes to the school admin as a request. */
  protected readonly request = computed(() => this.session.view() !== Role.ROLE_SCHOOL_ADMIN);

  readonly offering = input.required<Offering>();
  /** The question above the consequences: "Töpfern wirklich absagen?" (Enrolments), none on the offering's page. */
  readonly ask = input('');
  /** Opens the confirmation at once (the page's own *Angebot absagen* was the click). */
  readonly autoOpen = input(false);
  /** Told the offering as cancelled. No output: the live change may take this panel from the page before the answer, and then an output is lost. */
  readonly cancelled = input.required<(offering: Offering) => unknown>();
  /** The cancel was sent to the school admin as a request. */
  readonly requested = output<void>();

  protected readonly open = signal(false);
  protected readonly enrolments = signal(0);
  /** The server's word that the cancel goes the way of an offering with enrolments; the count may be 0 then (REQ-CUST-SAFE-012). */
  private readonly held = signal(false);
  protected readonly started = signal(false);
  protected readonly reason = signal('');
  protected readonly reasonMissing = signal(false);
  protected readonly message = signal('');
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  /** The request is sent: the panel says so and offers nothing more. */
  protected readonly sent = signal(false);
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

  /** A request needs a reason. */
  protected readonly asking = computed(() => this.request() && this.held());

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
      this.held.set(preview.held);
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
    this.reasonMissing.set((this.started() || this.asking()) && reason === '');
    if (this.reasonMissing()) return;
    this.busy.set(true);
    const cancelled = this.cancelled();
    try {
      const answer = await this.api.cancelWith(this.key, this.offering().id, {
        overrideReason: reason,
        message: this.message().trim(),
      });
      if (answer.requested) {
        this.open.set(false);
        this.failed.set(false);
        this.sent.set(true);
        this.requested.emit();
        return;
      }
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
