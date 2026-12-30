import { ChangeDetectionStrategy, Component, OnInit, computed, inject, input, output, signal } from '@angular/core';
import { GetConferenceFormResponse } from '../../../gen/schulkern/comm/v1/conferences';
import { I18n } from '../../core/i18n/i18n';
import { parseDate, value } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { conferenceRefusal } from './conference-labels';
import { ConferencesApi } from './conferences.api';
import { parseTime } from './draft';
import { weekday } from './labels';

/** What the form holds while it is open: every field as typed. */
interface Draft {
  student: string;
  day: string;
  room: string;
  at: string;
  minutes: string;
  message: string;
  round: string;
}

/** *Termin anbieten* (board Conferences; UJ-04.S42): one appointment for one child, when, how long and where. */
@Component({
  selector: 'sk-conference-form',
  imports: [Button, DateDots, Field, Icon, Input],
  templateUrl: './conference-form.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ConferenceForm implements OnInit {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ConferencesApi);
  private readonly session = inject(SessionStore);
  /** The office chooses the teacher first. */
  readonly office = input(false);
  /** The round and the child of a family that asked for another date: the form is about her alone. */
  readonly round = input('');
  readonly student = input('');
  readonly offered = output<void>();
  readonly cancelled = output<void>();

  protected readonly value = value;
  protected readonly form = signal<GetConferenceFormResponse | undefined>(undefined);
  protected readonly teacher = signal('');
  protected readonly draft = signal<Draft>({
    student: '',
    day: '',
    room: '',
    at: '16:00',
    minutes: '30',
    message: '',
    round: '',
  });
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  protected readonly error = signal('');

  protected readonly dayName = computed(() => weekday(parseDate(this.draft().day), this.i18n.locale()));
  protected readonly bad = computed(() => {
    const d = this.draft();
    const minutes = Number(d.minutes);
    return {
      student: !d.student,
      day: !parseDate(d.day),
      at: !parseTime(d.at),
      minutes: !(Number.isInteger(minutes) && minutes >= 5 && minutes <= 240),
    };
  });

  ngOnInit(): void {
    void this.load();
  }

  protected async load(): Promise<void> {
    try {
      const form = await this.api.form(this.teacher(), this.session.view());
      this.form.set(form);
      this.set({ student: form.students.find((s) => s.id === this.student())?.id ?? '' });
      if (form.rounds.some((r) => r.id === this.round())) this.set({ round: this.round() });
      this.failed.set(false);
    } catch {
      this.failed.set(true);
    }
  }

  protected chooseTeacher(id: string): void {
    this.teacher.set(id);
    void this.load();
  }

  protected set(change: Partial<Draft>): void {
    this.draft.update((d) => ({ ...d, ...change }));
  }

  protected async offer(event: Event): Promise<void> {
    event.preventDefault();
    this.tried.set(true);
    const d = this.draft();
    if (this.busy() || Object.values(this.bad()).some((b) => b)) return;
    this.busy.set(true);
    this.error.set('');
    try {
      await this.api.offer({
        teacherId: this.teacher(),
        studentId: d.student,
        day: parseDate(d.day),
        startsAt: parseTime(d.at)!,
        minutes: Number(d.minutes),
        roomId: d.room,
        message: d.message,
        roundId: d.round,
      });
      this.offered.emit();
    } catch (error) {
      this.error.set(conferenceRefusal(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
  }
}
