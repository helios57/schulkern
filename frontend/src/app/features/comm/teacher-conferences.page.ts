import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import {
  ConferenceStudent,
  ConferenceWarning,
  TeacherConference,
  TeacherSlot,
} from '../../../gen/schulkern/comm/v1/conferences';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { I18n } from '../../core/i18n/i18n';
import { checked, numericDate, value } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { ConferenceForm } from './conference-form';
import { conferenceRefusal } from './conference-labels';
import { ConferencesApi } from './conferences.api';
import { audienceName, weekday, isStale } from './labels';
import { PostTabs } from './post-tabs';

/** What the sheet is about: the booking to cancel, or the free slot a family is entered in. */
interface Asked {
  what: 'cancel' | 'enter' | 'day';
  conference: TeacherConference;
  /** The slot; with a whole day the first one that is left. */
  slot: TeacherSlot;
}

/** The texts of the sheets. */
const ASK = {
  cancel: {
    title: 'comm.conferences.off.ask',
    tell: 'comm.conferences.off.tell',
    confirm: 'comm.conferences.off.confirm',
  },
  enter: {
    title: 'comm.conferences.enter.ask',
    tell: 'comm.conferences.enter.tell',
    confirm: 'comm.conferences.enter',
  },
  day: {
    title: 'comm.conferences.day.ask',
    tell: 'comm.conferences.day.tell',
    confirm: 'comm.conferences.day',
  },
} as const;

/**
 * *Elterngespräche* of a teacher, and of every teacher for the office (board Conferences, states *Lehrperson*; UJ-04.S42): the slots by day
 * with their bookings live, new slots, a conference cancelled with a message, and a family entered in a free slot.
 */
@Component({
  selector: 'sk-teacher-conferences-page',
  imports: [Button, Chip, ConferenceForm, Field, Icon, Input, PeopleSearch, PostTabs, RouterLink],
  templateUrl: './teacher-conferences.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TeacherConferencesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ConferencesApi);
  private readonly session = inject(SessionStore);
  /** The office keeps the slots of every teacher, so it reads whose they are. */
  protected readonly office = computed(() => this.session.view() !== Role.ROLE_TEACHER);
  protected readonly ASK = ASK;
  protected readonly value = value;
  protected readonly search = new ListSearch();
  protected readonly checked = checked;

  /** From a round: a date of its own for this child. */
  private readonly asks = inject(ActivatedRoute).snapshot.queryParamMap;
  protected readonly round = this.asks.get('round') ?? '';
  protected readonly child = this.asks.get('student') ?? '';

  protected readonly list = signal<TeacherConference[] | undefined>(undefined);
  /** The conferences with the families whom the search finds; a free slot has nobody to find. */
  protected readonly shown = computed(() =>
    (this.list() ?? [])
      .map((c) => ({
        c,
        slots: this.search.find(c.slots, (s) => (s.bookingId ? [s.studentName, ...s.guardianNames] : [])),
      }))
      .filter((x) => x.slots.length > 0 || !this.search.on()),
  );
  private readonly booked = (lists: readonly { slots: readonly { bookingId: string }[] }[]) =>
    lists.reduce((n, x) => n + x.slots.filter((s) => s.bookingId).length, 0);
  protected readonly found = computed(() => this.booked(this.shown()));
  protected readonly of = computed(() => this.booked(this.list() ?? []));
  protected readonly failed = signal(false);
  protected readonly creating = signal(this.child !== '');
  protected readonly asked = signal<Asked | undefined>(undefined);
  protected readonly message = signal('');
  protected readonly removeSlot = signal(true);
  protected readonly student = signal<ConferenceStudent | undefined>(undefined);
  protected readonly guardians = signal<readonly string[]>([]);
  protected readonly tried = signal(false);
  /** Why the family is not entered at once; the next click enters it. */
  protected readonly warned = signal('');
  protected readonly busy = signal(false);
  protected readonly error = signal('');

  constructor() {
    let latest = 0;
    effect(() => {
      this.api.changes();
      this.session.view();
      const call = ++latest;
      untracked(() => void this.load(() => call === latest));
    });
  }

  protected async load(current: () => boolean = () => true): Promise<void> {
    try {
      const list = await this.api.kept(this.session.view());
      if (!current()) return;
      this.list.set(list);
      this.failed.set(false);
    } catch {
      if (current()) this.failed.set(true);
    }
  }

  protected title(c: TeacherConference): string {
    const day = `${weekday(c.day, this.i18n.locale())}, ${numericDate(c.day)}`;
    return this.office() ? `${day} · ${c.teacherName}` : day;
  }

  /** What the sheet is about: "Leo Keller mit Mirjam Keller, Mittwoch, 07.10.2026, 16:00–16:30". */
  protected what(a: Asked): string {
    const day = this.title(a.conference);
    if (a.what === 'day') return day;
    const time = `${day}, ${a.slot.startsAt}–${a.slot.endsAt}`;
    if (a.what === 'enter') return time;
    const params = { student: a.slot.studentName, guardians: a.slot.guardianNames.join(', ') };
    return `${this.i18n.t('comm.conferences.off.who', params)} ${time}`;
  }

  protected meta(c: TeacherConference): string {
    const names = c.audienceName ? [c.audienceName] : [];
    const to = audienceName(this.i18n, c.audience!.kind, names, this.office() ? c.teacherName : '');
    return [to, c.roomName, this.i18n.t('comm.conferences.minutes', { n: c.minutes })].filter((t) => t).join(' · ');
  }

  protected count(c: TeacherConference): string {
    const n = c.slots.filter((s) => s.bookingId).length;
    return this.i18n.t('comm.conferences.count', { n, of: c.slots.length });
  }

  protected ask(what: Asked['what'], conference: TeacherConference, slot: TeacherSlot): void {
    this.message.set('');
    this.error.set('');
    this.removeSlot.set(true);
    this.student.set(undefined);
    this.guardians.set([]);
    this.tried.set(false);
    this.warned.set('');
    this.asked.set({ what, conference, slot });
  }

  /** The child chosen for a free slot: a household is ticked; of two households the teacher says herself who comes. */
  protected choose(id: string): void {
    const student = this.asked()!.conference.students.find((s) => s.studentId === id);
    this.student.set(student);
    this.guardians.set(student?.together ? student.guardians.map((g) => g.userId) : []);
    this.warned.set('');
  }

  protected tick(id: string, on: boolean): void {
    this.warned.set('');
    this.guardians.update((all) => (on ? [...all, id] : all.filter((x) => x !== id)));
  }

  protected confirm(): Promise<void> {
    const { what, slot, conference } = this.asked()!;
    this.tried.set(true);
    if (what === 'day')
      return this.send(async () => {
        await this.api.cancelDay(conference.teacherId, conference.day, this.message());
      });
    if (what === 'cancel') return this.send(() => this.api.cancel(slot, this.message(), this.removeSlot()));
    const student = this.student();
    if (!student || this.guardians().length === 0) return Promise.resolve();
    return this.enter(slot, student);
  }

  private async enter(slot: TeacherSlot, student: ConferenceStudent): Promise<void> {
    const anyway = this.warned() !== '';
    await this.send(async () => {
      const answer = await this.api.enter(
        slot.slotId,
        student.studentId,
        [...this.guardians()],
        this.message(),
        anyway,
      );
      if (answer.warning === ConferenceWarning.CONFERENCE_WARNING_UNSPECIFIED) return;
      this.warned.set(
        answer.names.length > 0
          ? this.i18n.t('comm.conferences.enter.busy', { names: answer.names.join(', '), time: slot.startsAt })
          : this.i18n.t('comm.conferences.enter.second', { student: student.name }),
      );
    }, anyway);
  }

  /** The first slot of the series that has not begun; undefined when there is nothing left to cancel. */
  protected left(c: TeacherConference): TeacherSlot | undefined {
    return c.slots.find((s) => !s.begun);
  }

  protected remove(slot: TeacherSlot): Promise<void> {
    return this.send(() => this.api.remove(slot.slotId));
  }

  private async send(call: () => Promise<void>, anyway = false): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      await call();
      if (!this.warned() || anyway) this.asked.set(undefined);
    } catch (error) {
      // The family moved it meanwhile: what she was asked is about a time that is gone, and the list shows the new one.
      if (isStale(error)) this.asked.set(undefined);
      this.error.set(conferenceRefusal(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
    await this.load();
  }

  protected published(): void {
    this.creating.set(false);
    void this.load();
  }
}
