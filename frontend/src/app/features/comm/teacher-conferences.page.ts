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
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { ConferenceForm } from './conference-form';
import { conferenceRefusal } from './conference-labels';
import { ConferencesApi } from './conferences.api';
import { weekday, isStale } from './labels';
import { PostTabs } from './post-tabs';

/** What the sheet is about: the booking to cancel, or the free appointment a family is entered in. */
interface Asked {
  what: 'cancel' | 'enter';
  conference: TeacherConference;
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
} as const;

/**
 * *Elterngespräche* of a teacher, and of every teacher for the office (board Conferences, states *Lehrperson*; UJ-04.S42): the appointments
 * by day with their bookings live, a new one, a conference cancelled with a message, and a family entered in a free one.
 */
@Component({
  selector: 'sk-teacher-conferences-page',
  imports: [Button, ConferenceForm, Field, Icon, Input, PeopleSearch, PostTabs, RouterLink],
  templateUrl: './teacher-conferences.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TeacherConferencesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ConferencesApi);
  private readonly session = inject(SessionStore);
  /** The office keeps the appointments of every teacher, so it reads whose they are. */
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
  /** The appointments with the families whom the search finds, by day; the office reads each teacher's own. */
  protected readonly shown = computed(() => {
    const days = new Map<string, TeacherConference[]>();
    for (const c of this.search.find(this.list() ?? [], (c) => [
      c.student!.name,
      ...c.student!.guardians.map((g) => g.name),
    ])) {
      const title = this.title(c);
      days.set(title, [...(days.get(title) ?? []), c]);
    }
    return [...days].map(([title, conferences]) => ({ title, conferences }));
  });
  protected readonly found = computed(() => this.shown().reduce((n, x) => n + x.conferences.length, 0));
  protected readonly failed = signal(false);
  protected readonly creating = signal(this.child !== '');
  protected readonly asked = signal<Asked | undefined>(undefined);
  protected readonly message = signal('');
  protected readonly removeSlot = signal(true);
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
    const time = `${this.title(a.conference)}, ${a.slot.startsAt}–${a.slot.endsAt}`;
    const student = a.conference.student!.name;
    if (a.what === 'enter') return `${student}, ${time}`;
    const params = { student, guardians: a.slot.guardianNames.join(', ') };
    return `${this.i18n.t('comm.conferences.off.who', params)} ${time}`;
  }

  /** When an appointment ends, and its room: "bis 16:30 · Zimmer 3". */
  protected until(c: TeacherConference): string {
    return [this.i18n.t('comm.conferences.until', { time: c.slot!.endsAt }), c.roomName].filter((t) => t).join(' · ');
  }

  protected ask(what: Asked['what'], conference: TeacherConference): void {
    this.message.set('');
    this.error.set('');
    this.removeSlot.set(true);
    // A household is ticked; of two households the teacher says herself who comes.
    const student = conference.student!;
    this.guardians.set(student.together ? student.guardians.map((g) => g.userId) : []);
    this.tried.set(false);
    this.warned.set('');
    this.asked.set({ what, conference, slot: conference.slot! });
  }

  protected tick(id: string, on: boolean): void {
    this.warned.set('');
    this.guardians.update((all) => (on ? [...all, id] : all.filter((x) => x !== id)));
  }

  protected confirm(): Promise<void> {
    const { what, slot, conference } = this.asked()!;
    this.tried.set(true);
    if (what === 'cancel') return this.send(() => this.api.cancel(slot, this.message(), this.removeSlot()));
    if (this.guardians().length === 0) return Promise.resolve();
    return this.enter(slot, conference.student!);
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

  protected offered(): void {
    this.creating.set(false);
    void this.load();
  }
}
