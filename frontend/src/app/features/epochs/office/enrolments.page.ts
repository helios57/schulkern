import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Epoch } from '../../../../gen/schulkern/epochs/v1/catalog';
import { PlanReminder, StudentWithoutPlan } from '../../../../gen/schulkern/epochs/v1/enrolments';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { ModulesApi } from '../teacher/modules.api';
import { slotText } from '../teacher/offering-labels';
import { EnrolmentsApi } from './enrolments.api';
import { percent, placesState, reminderText } from './enrolments';
import { STATE_LOOK, rangeText } from './epochs';

/**
 * The enrolments of an epoch for the office (board Enrolments; slice 2B.6, UJ-02.S9, UJ-17.S32): the
 * limited offerings with their requests, places and waitlist, and the state of each one (*Ziehung
 * nötig*, *Reicht für alle*, *Unter Mindestgrösse*, after the draw *8 Plätze vergeben · 3 auf der
 * Warteliste*). The draw runs by itself at window close; there is nothing to start. Live.
 */
@Component({
  selector: 'sk-enrolments-page',
  imports: [RouterLink, Button, Chip, Icon],
  templateUrl: './enrolments.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EnrolmentsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EnrolmentsApi);
  private readonly modules = inject(ModulesApi);
  private readonly session = inject(SessionStore);
  private readonly epochId = inject(ActivatedRoute).snapshot.queryParamMap.get('epoch') ?? '';

  protected readonly look = STATE_LOOK;
  protected readonly rangeText = rangeText;
  protected readonly placesState = placesState;
  protected readonly percent = percent;
  protected readonly slotText = (o: Offering) => slotText(this.i18n, o);

  protected readonly epoch = signal<Epoch | undefined>(undefined);
  protected readonly students = signal(0);
  protected readonly offerings = signal<readonly Offering[]>([]);
  protected readonly confirmed = signal(0);
  protected readonly submitted = signal(0);
  protected readonly without = signal<readonly StudentWithoutPlan[]>([]);
  protected readonly overbooked = signal(0);
  protected readonly drafts = signal(0);
  /** The newest reminder of the epoch (UJ-02.S5) and the state of the button. */
  protected readonly reminder = signal<PlanReminder | undefined>(undefined);
  protected readonly reminding = signal(false);
  protected readonly remindFailed = signal(false);
  /** A key per intent: a repeated click or a retry after a lost answer sends once. */
  private remindKey = crypto.randomUUID();
  /** The epoch the key belongs to: a reminder of another epoch is another command. */
  private remindEpoch = '';
  /** Only the school admin sends the reminder; the secretary reads the overview (PROFILES §3). */
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  /** Students a reminder reaches (no plan or a draft) and coaches with submitted plans. */
  protected readonly toRemind = computed(() => this.without().length + this.drafts());
  protected readonly canRemind = computed(() => this.toRemind() + this.submitted() > 0);
  protected readonly reminderLine = computed(() => {
    const r = this.reminder();
    return r ? reminderText(this.i18n, r) : this.i18n.t('epochs.enrol.remind.note');
  });
  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);

  constructor() {
    // An offering changed somewhere (a request, the draw, a place given): the cards follow.
    effect(() => {
      this.modules.changes();
      void untracked(() => this.load());
    });
  }

  private async load(): Promise<void> {
    try {
      const answer = await this.api.overview(this.epochId);
      this.epoch.set(answer.epoch);
      this.students.set(answer.studentCount);
      this.offerings.set(answer.offerings);
      this.confirmed.set(answer.plansConfirmed);
      this.submitted.set(answer.plansSubmitted);
      this.without.set(answer.withoutPlan);
      this.overbooked.set(answer.overbooked);
      this.drafts.set(answer.plansDraft);
      this.reminder.set(answer.reminder);
      this.failed.set(false);
    } catch (error) {
      console.warn('the enrolments did not load', error);
      this.failed.set(true);
    } finally {
      this.loaded.set(true);
    }
  }

  /** *Erinnerung an … ohne Plan*: sends the neutral reminder once; the overview notes when. */
  protected async remind(): Promise<void> {
    const epoch = this.epoch();
    if (!epoch || this.reminding()) return;
    this.reminding.set(true);
    this.remindFailed.set(false);
    if (this.remindEpoch !== epoch.id) {
      this.remindKey = crypto.randomUUID();
      this.remindEpoch = epoch.id;
    }
    try {
      this.reminder.set(await this.api.remind(this.remindKey, epoch.id));
      this.remindKey = crypto.randomUUID();
    } catch (error) {
      console.warn('the reminder was not sent', error);
      this.remindFailed.set(true);
    } finally {
      this.reminding.set(false);
    }
  }

  /** "OS 8, Coach Petra Lang" of a student without a plan. */
  protected whoText(w: StudentWithoutPlan): string {
    return this.i18n.t(w.coachName ? 'epochs.enrol.without.line' : 'epochs.enrol.without.line.nocoach', {
      class: w.className,
      coach: w.coachName,
    });
  }

  protected percentOf(n: number, of: number): number {
    return percent(n, of);
  }

  protected title(o: Offering): string {
    const group = o.fields?.groupLabel ?? '';
    return group ? `${o.moduleTitle} · ${group}` : o.moduleTitle;
  }
}
