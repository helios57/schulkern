import { ChangeDetectionStrategy, Component, computed, effect, inject, input, output, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  BookConferenceResponse,
  ConferenceAnswer,
  ConferenceWarning,
  FamilyBooking,
  FamilyConference,
  FamilySlot,
} from '../../../gen/schulkern/comm/v1/conferences';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate, value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { conferenceRefusal, dayAndTime } from './conference-labels';
import { ConferencesApi } from './conferences.api';
import { weekday } from './labels';

/** What the page says after a booking, while the booking stands. */
export interface Booked {
  text: string;
  bookingId: string;
}

let nextId = 0;

/**
 * The slots of a teacher for one child (board Conferences; UJ-04.S3, S10, E1, E9): pick a free one and book it. A conference at the same
 * time offers the next free slot, one of the other parent the joining, and a slot someone else just took the ones that are left.
 */
@Component({
  selector: 'sk-conference-card',
  imports: [Button, Field, Icon, Input],
  templateUrl: './conference-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ConferenceCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ConferencesApi);
  readonly conference = input.required<FamilyConference>();
  /** Her conference of this series that she moves: the card chooses its new slot. */
  readonly moving = input<FamilyBooking>();
  readonly stopped = output<void>();
  /** She has a conference now: the text that says so, and the booking it holds for. */
  readonly booked = input.required<(said: Booked) => unknown>();
  /** What the card shows is not true any more. */
  readonly outdated = output<void>();

  protected readonly value = value;
  protected readonly id = `cf-pick-${nextId++}`;
  protected readonly picked = signal('');
  protected readonly note = signal('');
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  /** The slot someone else took while she looked at it. */
  protected readonly lost = signal('');
  /** The teacher took it back; nobody booked it. */
  private readonly removed = signal(false);
  protected readonly asked = signal<BookConferenceResponse | undefined>(undefined);
  /** The conference of the other parent she joins, when her own at that time asks first. */
  protected readonly joining = signal('');

  protected readonly over = computed(() =>
    [this.conference().studentName, this.conference().className].filter((t) => t).join(' · '),
  );
  protected readonly info = computed(() => {
    const c = this.conference();
    const day = `${weekday(c.day, this.i18n.locale())}, ${numericDate(c.day)}`;
    return [day, c.roomName, this.i18n.t('comm.conferences.minutes', { n: c.minutes })].filter((t) => t).join(' · ');
  });
  private readonly free = computed(() => this.conference().slots.filter((s) => s.free));
  protected readonly full = computed(() => this.free().length === 0);
  /** The chosen slot while it is free, else none: a live change may take it. */
  protected readonly slot = computed(() => this.free().find((s) => s.slotId === this.picked()));
  protected readonly overlap = computed(() => this.asked()?.warning === ConferenceWarning.CONFERENCE_WARNING_OVERLAP);
  /** The conference of the other parent she is offered to join: when she wanted one of her own, and when there is no slot left for one. */
  protected readonly join = computed(() => {
    if (this.asked()?.warning === ConferenceWarning.CONFERENCE_WARNING_CHILD_BOOKED) return this.asked()!.other;
    return this.full() && !this.asked() && !this.moving() ? this.conference().theirs : undefined;
  });
  protected readonly lostText = computed(() => {
    if (!this.lost()) return '';
    const left = this.free().slice(0, 2);
    const key0 = this.removed() ? 'comm.conferences.lost.removed' : 'comm.conferences.lost';
    const taken = this.i18n.t(key0, { time: this.lost() });
    if (left.length === 0) return `${taken} ${this.i18n.t('comm.conferences.full')}`;
    const key = left.length === 1 ? 'comm.conferences.lost.one' : 'comm.conferences.lost.two';
    return `${taken} ${this.i18n.t(key, { a: left[0]!.startsAt, b: left[1]?.startsAt ?? '' })}`;
  });
  /** The round these slots belong to; undefined for those a teacher offers by herself. */
  protected readonly round = computed(() => this.conference().round);
  /** What the family said instead of choosing a slot. */
  protected readonly answered = computed<I18nKey | undefined>(() => {
    const answer = this.round()?.answer;
    if (answer === ConferenceAnswer.CONFERENCE_ANSWER_OTHER) return 'rounds.family.said.other';
    return answer === ConferenceAnswer.CONFERENCE_ANSWER_NONE ? 'rounds.family.said.none' : undefined;
  });
  protected readonly roundText = computed(() => {
    const r = this.round();
    if (!r) return '';
    const day = numericDate(r.until);
    if (r.over) return this.i18n.t('rounds.family.over');
    if (!r.forAll) return this.i18n.t('rounds.family.free', { day });
    const until = this.i18n.t('rounds.family.until', { day });
    return r.assign ? `${until} ${this.i18n.t('rounds.family.assign')}` : until;
  });
  protected readonly ANSWER = ConferenceAnswer;

  protected readonly gone = computed(() => {
    const off = this.conference().cancelled;
    if (!off) return '';
    const when = `${numericDate(off.day)}, ${off.startsAt}`;
    return this.i18n.t('comm.conferences.gone', { name: off.byName, when });
  });

  /** What she can do after a cancellation: choose another slot, or wait for the next day with slots; a full one says so itself. */
  protected readonly goneNext = computed(() => {
    if (this.conference().slots.length === 0) return this.i18n.t('comm.conferences.gone.none');
    return this.full() ? '' : this.i18n.t('comm.conferences.gone.next');
  });

  /** "Leo bei Lukas Meier, 16:00–16:30". */
  protected readonly other = computed(() => {
    const o = this.asked()?.other;
    if (!o) return '';
    const title = this.i18n.t('comm.conferences.with', { student: o.studentName, teacher: o.teacherName });
    return `${title}, ${dayAndTime(o, this.i18n.locale())}–${o.endsAt}`;
  });

  constructor() {
    // A live change may take the slot she chose or the one that was suggested: she reads it, with what is left.
    let chosen: FamilySlot | undefined;
    effect(() => {
      const free = this.free();
      const picked = this.picked();
      const next = this.asked()?.next;
      if (this.busy()) return;
      const gone = [picked === chosen?.slotId ? chosen : undefined, next].find(
        (s) => s && !free.some((f) => f.slotId === s.slotId),
      );
      chosen = free.find((s) => s.slotId === picked);
      if (!gone) return;
      if (gone !== next) this.picked.set('');
      this.asked.set(undefined);
      this.removed.set(!this.conference().slots.some((s) => s.slotId === gone.slotId));
      this.lost.set(gone.startsAt);
    });
  }

  protected pick(slot: FamilySlot): void {
    this.picked.set(slot.slotId);
    this.asked.set(undefined);
    this.error.set('');
    this.lost.set('');
    this.joining.set('');
  }

  /** The arrow keys move the choice, as in every radio group. */
  protected move(event: KeyboardEvent): void {
    const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[event.key];
    const free = this.free();
    if (!step || free.length === 0) return;
    event.preventDefault();
    const at = free.findIndex((s) => s.slotId === this.picked());
    const next = free[(Math.max(at, 0) + (at < 0 ? 0 : step) + free.length) % free.length]!;
    this.pick(next);
    const group = event.currentTarget as HTMLElement;
    queueMicrotask(() => group.querySelector<HTMLElement>(`[data-slot="${next.slotId}"]`)?.focus());
  }

  protected tab(slot: FamilySlot): number {
    return slot.slotId === (this.slot() ?? this.free()[0])?.slotId ? 0 : -1;
  }

  protected takeNext(): Promise<void> {
    const next = this.asked()!.next!;
    this.pick(next);
    return this.book(false);
  }

  protected async book(anyway: boolean): Promise<void> {
    const slot = this.slot();
    if (!slot || this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      const c = this.conference();
      const old = this.moving();
      const answer = old
        ? await this.api.move(old.bookingId, slot.slotId, anyway)
        : await this.api.book(slot.slotId, c.studentId, this.note(), anyway);
      if (answer.warning !== ConferenceWarning.CONFERENCE_WARNING_UNSPECIFIED) this.asked.set(answer);
      else {
        const b = answer.booking!;
        const key = old ? 'comm.conferences.moved' : 'comm.conferences.booked';
        this.finish(b.bookingId, this.i18n.t(key, { ...this.names(), when: this.time(b) }));
      }
    } catch (error) {
      if (error instanceof GrpcError && error.code === GrpcStatus.ALREADY_EXISTS) {
        this.removed.set(false);
        this.lost.set(slot.startsAt);
        this.picked.set('');
      } else {
        this.error.set(conferenceRefusal(this.i18n, error));
      }
      this.asked.set(undefined);
      this.outdated.emit();
    } finally {
      this.busy.set(false);
    }
  }

  protected async joinIn(anyway: boolean): Promise<void> {
    const other = anyway ? this.joinable : (this.asked()?.other ?? this.conference().theirs);
    if (!other || this.busy()) return;
    this.busy.set(true);
    try {
      const answer = await this.api.join(other.bookingId, anyway);
      if (answer.warning !== ConferenceWarning.CONFERENCE_WARNING_UNSPECIFIED) {
        this.joinable = other;
        this.joining.set(other.startsAt);
        this.asked.set({ booking: undefined, warning: answer.warning, other: answer.other, next: undefined });
        return;
      }
      // They may have moved it since she looked: the answer says when it is.
      const b = answer.booking!;
      this.finish(b.bookingId, this.i18n.t('comm.conferences.joined', { ...this.names(), time: b.startsAt }));
    } catch (error) {
      this.error.set(conferenceRefusal(this.i18n, error));
      this.asked.set(undefined);
      this.outdated.emit();
    } finally {
      this.busy.set(false);
    }
  }

  /** Tells the school what the family wants instead of a slot, or takes it back. */
  protected async answer(answer: ConferenceAnswer): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      const { seriesId, studentId } = this.conference();
      await this.api.answer(seriesId, studentId, answer, answer ? this.note() : '');
    } catch (error) {
      this.error.set(conferenceRefusal(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
    this.outdated.emit();
  }

  private joinable: FamilyBooking | undefined;

  private names() {
    return { student: this.conference().studentName, teacher: this.conference().teacherName };
  }

  private time(b: { day: FamilyConference['day']; startsAt: string }): string {
    return dayAndTime(b, this.i18n.locale());
  }

  private finish(bookingId: string, text: string): void {
    this.asked.set(undefined);
    // A function, no output: the live change may take this card from the page before the answer, and then an output is lost.
    this.booked()({ text, bookingId });
  }
}
