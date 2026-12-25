import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { Epoch } from '../../../../gen/schulkern/epochs/v1/catalog';
import { PlanReminder, StudentWithoutPlan } from '../../../../gen/schulkern/epochs/v1/enrolments';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { FeedbackRoute } from '../../../core/feedback/feedback-route';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { BackLink } from '../../../core/back-link';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { ModulesApi } from '../teacher/modules.api';
import { slotText } from '../teacher/offering-labels';
import { EnrolmentsApi } from './enrolments.api';
import { CancelPanel } from './cancel-panel';
import {
  canRemind,
  percent,
  placesState,
  remindFigures,
  remindLabel,
  remindRefusal,
  reminderText,
  underFilled,
} from './enrolments';
import { STATE_LOOK, rangeText } from './epochs';

/**
 * The enrolments of an epoch for the office (board Enrolments; slice 2B.6, UJ-02.S9, UJ-17.S32): the
 * limited offerings with their requests, places and waitlist, and the state of each one (*Ziehung
 * nötig*, *Reicht für alle*, *Unter Mindestgrösse*, after the draw *8 Plätze vergeben · 3 auf der
 * Warteliste*). The draw runs by itself at window close; there is nothing to start. Live. The school admin cancels
 * an offering below its minimum here (slice 2D.3, UJ-17.S40). Every teacher reads it, without an action (slice 2D.12,
 * UJ-16.S32).
 */
@Component({
  selector: 'sk-enrolments-page',
  imports: [BackLink, Button, CancelPanel, Chip, Icon, PeopleSearch, RouterLink],
  templateUrl: './enrolments.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EnrolmentsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EnrolmentsApi);
  private readonly modules = inject(ModulesApi);
  private readonly session = inject(SessionStore);
  private readonly feedbackRoute = inject(FeedbackRoute);
  private readonly epochId = inject(ActivatedRoute).snapshot.queryParamMap.get('epoch') ?? '';

  protected readonly look = STATE_LOOK;
  protected readonly rangeText = rangeText;
  protected readonly placesState = placesState;
  protected readonly underFilled = underFilled;
  /** The line after a cancel: the offering leaves the list, everyone concerned is told. */
  protected readonly cancelledNote = signal('');
  protected readonly percent = percent;
  protected readonly slotText = (o: Offering) => slotText(this.i18n, o);

  protected readonly epoch = signal<Epoch | undefined>(undefined);
  protected readonly students = signal(0);
  protected readonly offerings = signal<readonly Offering[]>([]);
  protected readonly confirmed = signal(0);
  protected readonly submitted = signal(0);
  protected readonly without = signal<readonly StudentWithoutPlan[]>([]);
  protected readonly found = computed(() => this.search.find(this.without(), (w) => [w.name, this.whoText(w)]));
  protected readonly overbooked = signal(0);
  /** The newest reminder of the epoch (UJ-02.S5) and the state of the button. */
  protected readonly reminder = signal<PlanReminder | undefined>(undefined);
  protected readonly reminding = signal(false);
  protected readonly remindError = signal<I18nKey | ''>('');
  /** The students and the coaches a reminder would reach today (the server's count). */
  protected readonly toRemind = signal(0);
  private readonly coachesToTell = signal(0);
  protected readonly remindLabel = computed(() => remindLabel(this.i18n, this.toRemind(), this.coachesToTell()));
  /** A key per intent: a repeated click or a retry after a lost answer sends once. */
  private remindKey = crypto.randomUUID();
  /** The figures the last reminder went out for; the button stays off until they change. */
  private readonly sentFor = signal('');
  /** The epoch the key belongs to: a reminder of another epoch is another command. */
  private remindEpoch = '';
  /** Only the school admin sends the reminder; the secretary reads the overview (PROFILES §3). */
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN && !this.readOnly());
  /** A teacher or the secretary reads the overview (slice 2D.12, ADR-27): the server says so, the page shows no action. */
  protected readonly readOnly = signal(true);
  /** A teacher has no office catalog: her way back is her own modules, and an offering opens as hers. */
  protected readonly teacher = computed(() => this.session.view() === Role.ROLE_TEACHER);
  /** The reminder goes to an epoch whose window has opened and that is not over (the server refuses any other). */
  protected readonly canRemind = computed(
    () =>
      canRemind(this.epoch(), this.toRemind(), this.coachesToTell()) &&
      this.sentFor() !== remindFigures(this.epoch()?.id ?? '', this.toRemind(), this.coachesToTell()),
  );
  protected readonly reminderLine = computed(() => {
    const r = this.reminder();
    return r ? reminderText(this.i18n, r) : this.i18n.t('epochs.enrol.remind.note');
  });
  protected readonly loaded = signal(false);
  protected readonly search = new ListSearch();
  protected readonly failed = signal(false);
  /** Set when the page goes: a late answer must not name a route for a page that is gone. */
  private destroyed = false;

  constructor() {
    inject(DestroyRef).onDestroy(() => {
      this.destroyed = true;
      this.feedbackRoute.set(null);
    });
    // An offering changed somewhere (a request, the draw, a place given): the cards follow.
    effect(() => {
      this.modules.changes();
      void untracked(() => this.load());
    });
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.read());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async read(): Promise<void> {
    try {
      const answer = await this.api.overview(this.epochId);
      this.readOnly.set(answer.readOnly);
      this.epoch.set(answer.epoch);
      // The feedback of this page names the epoch by its number, not by the ID in the address (UJ-13.S10).
      if (!this.destroyed) this.feedbackRoute.set(answer.epoch ? `/epochs/${answer.epoch.number}/enrolments` : null);
      this.students.set(answer.studentCount);
      this.offerings.set(answer.offerings);
      this.confirmed.set(answer.plansConfirmed);
      this.submitted.set(answer.plansSubmitted);
      this.without.set(answer.withoutPlan);
      this.overbooked.set(answer.overbooked);
      this.reminder.set(answer.reminder);
      this.toRemind.set(answer.remindableStudents);
      this.coachesToTell.set(answer.remindableCoaches);
      if (
        this.sentFor() &&
        this.sentFor() !== remindFigures(answer.epoch?.id ?? '', answer.remindableStudents, answer.remindableCoaches)
      ) {
        this.sentFor.set('');
        this.remindKey = crypto.randomUUID();
      }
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
    this.remindError.set('');
    if (this.remindEpoch !== epoch.id) {
      this.remindKey = crypto.randomUUID();
      this.remindEpoch = epoch.id;
    }
    try {
      const figures = remindFigures(epoch.id, this.toRemind(), this.coachesToTell());
      this.reminder.set(await this.api.remind(this.remindKey, epoch.id));
      // The key stays: a second send of the same intent is answered, not repeated. Once the figures change the
      // button is on again with a new key.
      this.sentFor.set(figures);
      await this.load();
    } catch (error) {
      console.warn('the reminder was not sent', error);
      this.remindError.set(remindRefusal(error));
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

  /** "Töpfern wirklich absagen?". */
  protected ask(o: Offering): string {
    return this.i18n.t('epochs.cancel.ask', { title: this.title(o) });
  }

  protected readonly onCancelled = async (o: Offering): Promise<void> => {
    this.cancelledNote.set(this.i18n.t('epochs.cancel.done', { title: this.title(o) }));
    await this.load();
  };

  protected title(o: Offering): string {
    const group = o.fields?.groupLabel ?? '';
    return group ? `${o.moduleTitle} · ${group}` : o.moduleTitle;
  }
}
