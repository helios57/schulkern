import { ChangeDetectionStrategy, Component, OnInit, computed, inject, input, output, signal } from '@angular/core';
import { AudienceKind } from '../../../gen/schulkern/comm/v1/announcements';
import { GetConferenceFormResponse } from '../../../gen/schulkern/comm/v1/conferences';
import { I18n } from '../../core/i18n/i18n';
import { checked, parseDate, value } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { conferenceRefusal, slotTimes } from './conference-labels';
import { ConferencesApi } from './conferences.api';
import { parseTime } from './draft';
import { AUDIENCE_CHOICE, weekday } from './labels';

/** What the form holds while it is open: every field as typed. */
interface Draft {
  audience: AudienceKind;
  ids: readonly string[];
  group: string;
  day: string;
  room: string;
  first: string;
  count: string;
  minutes: string;
  pause: string;
  separate: boolean;
  message: string;
  round: string;
}

const number = (text: string) => (/^\d{1,3}$/.test(text.trim()) ? Number(text) : NaN);

/** *Termine aufschalten* (board Conferences; UJ-04.S42): for whom, when, how long, and what will be offered before it is. */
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
  readonly published = output<void>();
  readonly cancelled = output<void>();

  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly choice = AUDIENCE_CHOICE;
  protected readonly form = signal<GetConferenceFormResponse | undefined>(undefined);
  protected readonly teacher = signal('');
  protected readonly search = signal('');
  protected readonly draft = signal<Draft>({
    audience: AudienceKind.AUDIENCE_KIND_UNSPECIFIED,
    ids: [],
    group: '',
    day: '',
    room: '',
    first: '16:00',
    count: '6',
    minutes: '30',
    pause: '0',
    separate: true,
    message: '',
    round: '',
  });
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  protected readonly error = signal('');

  protected readonly dayName = computed(() => weekday(parseDate(this.draft().day), this.i18n.locale()));
  protected readonly times = computed(() => {
    const d = this.draft();
    return slotTimes(parseTime(d.first), number(d.count), number(d.minutes), number(d.pause));
  });
  /** What there is to tick: the classes or the offerings. */
  protected readonly options = computed(() => {
    const [kind, f] = [this.draft().audience, this.form()];
    if (kind === AudienceKind.AUDIENCE_KIND_CLASSES) return f?.classes ?? [];
    return kind === AudienceKind.AUDIENCE_KIND_OFFERING ? (f?.offerings ?? []) : [];
  });
  protected readonly group = computed(() => this.draft().audience === AudienceKind.AUDIENCE_KIND_GROUP);
  protected readonly members = computed(() =>
    (this.form()?.students ?? []).filter((s) => this.draft().ids.includes(s.id)),
  );
  protected readonly found = computed(() => {
    const q = this.search().trim().toLowerCase();
    if (!q) return [];
    const ids = this.draft().ids;
    return (this.form()?.students ?? [])
      .filter((s) => !ids.includes(s.id) && s.name.toLowerCase().includes(q))
      .slice(0, 6);
  });
  protected readonly bad = computed(() => {
    const d = this.draft();
    const named = d.audience !== AudienceKind.AUDIENCE_KIND_COACHEES;
    return {
      audience: named && d.ids.length === 0,
      group: this.group() && !d.group.trim(),
      day: !parseDate(d.day),
      times: this.times().length === 0,
    };
  });

  ngOnInit(): void {
    void this.load();
  }

  protected async load(): Promise<void> {
    try {
      const form = await this.api.form(this.teacher(), this.session.view());
      this.form.set(form);
      this.search.set('');
      this.set({ separate: form.separateParents });
      this.audience(form.kinds[0] ?? AudienceKind.AUDIENCE_KIND_UNSPECIFIED);
      const child = form.students.find((s) => s.id === this.student());
      if (child) this.audience(AudienceKind.AUDIENCE_KIND_GROUP);
      if (child) this.set({ ids: [child.id], group: child.name, count: '1', first: '17:00' });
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

  protected audience(kind: AudienceKind): void {
    this.set({ audience: kind, ids: [] });
    // The one class or offering there is needs no choice.
    const only = this.options();
    if (only.length === 1) this.set({ ids: [only[0]!.id] });
  }

  protected toggle(id: string, on: boolean): void {
    const ids = this.draft().ids.filter((x) => x !== id);
    this.set({ ids: on ? [...ids, id] : ids });
    this.search.set('');
  }

  protected async publish(event: Event): Promise<void> {
    event.preventDefault();
    this.tried.set(true);
    const d = this.draft();
    if (this.busy() || Object.values(this.bad()).some((b) => b)) return;
    this.busy.set(true);
    this.error.set('');
    try {
      await this.api.publish({
        teacherId: this.teacher(),
        audience: { kind: d.audience, ids: [...d.ids], groupName: this.group() ? d.group.trim() : '' },
        day: parseDate(d.day),
        first: parseTime(d.first)!,
        count: number(d.count),
        minutes: number(d.minutes),
        pause: number(d.pause),
        roomId: d.room,
        separateParents: d.separate,
        message: d.message,
        roundId: d.round,
      });
      this.published.emit();
    } catch (error) {
      this.error.set(conferenceRefusal(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
  }
}
