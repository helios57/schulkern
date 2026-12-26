import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import {
  FamilyBooking,
  FamilyConference,
  ListFamilyConferencesResponse,
  SiblingSlots,
} from '../../../gen/schulkern/comm/v1/conferences';
import { I18n } from '../../core/i18n/i18n';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { Booked, ConferenceCard } from './conference-card';
import { ConferencesApi } from './conferences.api';
import { conferenceRefusal, dayAndTime } from './conference-labels';
import { PostTabs } from './post-tabs';
import { SharedNotes } from './shared-notes';

/**
 * *Elterngespräche* of a guardian (board Conferences, states *Elternteil*; UJ-04.S3, S10, S42, E1, E9): her conferences, and per child and
 * teacher the slots she can book, live.
 */
@Component({
  selector: 'sk-family-conferences-page',
  imports: [Button, ConferenceCard, Icon, PostTabs, SharedNotes],
  templateUrl: './family-conferences.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FamilyConferencesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ConferencesApi);
  protected readonly data = signal<ListFamilyConferencesResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly busy = signal('');
  /** What the last action did; a booking's text goes when the booking does, by whomever it is cancelled. */
  private readonly said = signal<Booked | undefined>(undefined);
  protected readonly note = computed(() => {
    const said = this.said();
    if (!said) return '';
    const stands = !said.bookingId || this.data()?.bookings.some((b) => b.bookingId === said.bookingId);
    return stands ? said.text : '';
  });
  protected readonly error = signal('');
  /** The conference she moves: its series is open again. */
  protected readonly moving = signal('');
  protected readonly moved = computed(() => this.data()?.bookings.find((b) => b.bookingId === this.moving()));
  /** The slots still to choose: a child with a conference in the series needs none, unless it is moved. */
  protected readonly open = computed(() =>
    (this.data()?.conferences ?? []).filter((c) => (this.moved() ? this.of(this.moved()!, c) : !c.booked)),
  );

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  /** Counts the loads: only the answer of the last one is shown. */
  private loads = 0;

  protected async load(): Promise<void> {
    const call = ++this.loads;
    const current = () => call === this.loads;
    try {
      const data = await this.api.family();
      if (!current()) return;
      this.data.set(data);
      this.failed.set(false);
    } catch {
      if (current()) this.failed.set(true);
    }
  }

  protected of(b: FamilyBooking, c: FamilyConference): boolean {
    return b.seriesId === c.seriesId && b.studentId === c.studentId;
  }

  /** There is another slot to move to. */
  protected movable(b: FamilyBooking): boolean {
    return !!this.data()?.conferences.some((c) => this.of(b, c) && c.slots.some((s) => s.free));
  }

  protected title(b: FamilyBooking): string {
    return this.i18n.t('comm.conferences.with', { student: b.studentName, teacher: b.teacherName });
  }

  protected when(b: FamilyBooking): string {
    return `${dayAndTime(b, this.i18n.locale())}–${b.endsAt}`;
  }

  /** "Zimmer 3 · gemeinsam mit Reto Wyss". */
  protected where(b: FamilyBooking): string {
    const others = b.withNames.length
      ? this.i18n.t('comm.conferences.together', { names: b.withNames.join(', ') })
      : '';
    return [b.roomName, others].filter((t) => t).join(' · ');
  }

  protected readonly done = async (said: Booked): Promise<void> => {
    this.error.set('');
    this.said.set(said);
    this.moving.set('');
    await this.load();
  };

  /** "Lina 08:50 · Timo 09:15". */
  protected slotsText(s: SiblingSlots): string {
    return s.slots.map((x) => `${x.studentName} ${x.startsAt}`).join(' · ');
  }

  /** The button says to a screen reader which times it takes. */
  protected takeLabel(s: SiblingSlots): string {
    return `${this.i18n.t('rounds.family.together.take')}: ${this.slotsText(s)}`;
  }

  /** Signs the brothers and sisters up one after the other; when somebody was faster, the ones before stay and she reads what happened. */
  protected async take(s: SiblingSlots): Promise<void> {
    if (this.busy()) return;
    this.busy.set('together');
    this.error.set('');
    try {
      for (const x of s.slots) await this.api.book(x.slotId, x.studentId, '', false);
      const slots = this.slotsText(s);
      await this.done({ text: this.i18n.t('rounds.family.together.done', { slots }), bookingId: '' });
    } catch (error) {
      this.error.set(conferenceRefusal(this.i18n, error));
      await this.load();
    } finally {
      this.busy.set('');
    }
  }

  protected async cancel(b: FamilyBooking): Promise<void> {
    if (this.busy()) return;
    this.busy.set(b.bookingId);
    try {
      await this.api.cancel(b);
      const when = dayAndTime(b, this.i18n.locale());
      const text = this.i18n.t('comm.conferences.cancelled', { title: this.title(b), when });
      await this.done({ text, bookingId: '' });
    } catch (error) {
      this.said.set(undefined);
      this.error.set(conferenceRefusal(this.i18n, error));
      await this.load();
    } finally {
      this.busy.set('');
    }
  }
}
