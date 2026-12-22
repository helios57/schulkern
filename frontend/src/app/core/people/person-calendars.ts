import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { CalendarGroup, PersonCalendar } from '../../../gen/schulkern/core/v1/calendars';
import { Button } from '../../ui/button';
import { EffectLine } from '../../ui/effect-line';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { zurichDay } from '../format/zurich-time';
import { I18n, I18nKey } from '../i18n/i18n';
import { gradeText, value } from '../people/labels';
import { PersonCalendarsApi } from './person-calendars.api';

/** How many people the list shows at once; the search finds the others. */
const SHOWN = 6;

const GROUPS: readonly { value: CalendarGroup; id: string; key: I18nKey }[] = [
  { value: CalendarGroup.CALENDAR_GROUP_TEACHERS, id: 'teachers', key: 'people.calendars.teachers' },
  { value: CalendarGroup.CALENDAR_GROUP_STUDENTS, id: 'students', key: 'people.calendars.students' },
];

/** The people whose name holds every word of the search, in the order of the list. */
export function matching(people: readonly PersonCalendar[], search: string): readonly PersonCalendar[] {
  const words = search.toLocaleLowerCase('de-CH').split(/\s+/).filter(Boolean);
  return people.filter((p) => words.every((w) => p.name.toLocaleLowerCase('de-CH').includes(w)));
}

/**
 * *Kalender* on the office's *Exporte* (slice 5A.4; REQ-CUST-COMM-009; UJ-17.S44; board Exports): the calendar of a teacher or
 * a student as a file, or as a subscription link that is shown only when it is made. A renewed link ends the old one, and the
 * person, or the child's family, is told.
 */
@Component({
  selector: 'sk-person-calendars',
  imports: [Button, EffectLine, Field, Icon, Input],
  providers: [PersonCalendarsApi],
  templateUrl: './person-calendars.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PersonCalendars {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PersonCalendarsApi);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly groups = GROUPS;

  protected readonly group = signal(CalendarGroup.CALENDAR_GROUP_TEACHERS);
  protected readonly search = signal('');
  private readonly people = signal<readonly PersonCalendar[]>([]);
  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);
  /** A demo visitor gets no links: the visitors share the personas. */
  protected readonly demo = signal(false);
  protected readonly busy = signal(false);
  /** The person whose link panel is open. */
  protected readonly open = signal('');
  /** The new link, kept only while its panel is open: it is never returned again. */
  protected readonly link = signal('');
  /** What was done last, next to the person it was done for. */
  protected readonly note = signal<{ id: string; text: string; bad?: boolean } | null>(null);

  protected readonly students = computed(() => this.group() === CalendarGroup.CALENDAR_GROUP_STUDENTS);
  private readonly found = computed(() => matching(this.people(), this.search()));
  protected readonly rows = computed(() => this.found().slice(0, SHOWN));
  protected readonly total = computed(() => this.found().length);

  constructor() {
    void this.load();
  }

  protected pick(group: CalendarGroup): void {
    if (group === this.group()) return;
    this.group.set(group);
    this.people.set([]);
    this.loaded.set(false);
    this.close();
    void this.load();
  }

  private async load(): Promise<void> {
    const group = this.group();
    this.failed.set(false);
    try {
      const answer = await this.api.list(group);
      if (group !== this.group()) return; // another group was picked meanwhile
      this.people.set(answer.people);
      this.demo.set(answer.demo);
      this.loaded.set(true);
    } catch (error) {
      console.warn('the calendars did not load', error);
      if (group === this.group()) this.failed.set(true);
    }
  }

  /** The class and grade of a student, or that she left; then the active link, or that a locked account gets none. */
  protected meta(p: PersonCalendar): string {
    const grade = gradeText(p.grade);
    const parts: string[] = [];
    if (this.students() && p.enrolled) parts.push(p.className, this.i18n.t(grade.key, grade.params));
    if (this.students() && !p.enrolled) parts.push(this.i18n.t('people.calendars.left'));
    if (p.locked) parts.push(this.i18n.t('people.calendars.locked'));
    else if (p.active) parts.push(this.i18n.t('people.calendars.active'));
    return parts.filter(Boolean).join(' · ');
  }

  protected since(p: PersonCalendar): string {
    return p.since ? zurichDay(p.since.toISOString()) : '';
  }

  protected toggle(p: PersonCalendar): void {
    const again = this.open() === p.personId;
    this.close();
    if (!again) this.open.set(p.personId);
  }

  private close(): void {
    this.open.set('');
    this.link.set('');
    this.note.set(null);
  }

  protected async download(p: PersonCalendar): Promise<void> {
    await this.run(p, async () => {
      const file = await this.api.file(this.group(), p.personId);
      const url = URL.createObjectURL(new Blob([file.data.slice()], { type: file.contentType }));
      const a = this.document.createElement('a');
      a.href = url;
      a.download = file.fileName;
      a.click();
      URL.revokeObjectURL(url);
      return 'people.calendars.downloaded';
    });
  }

  protected async make(p: PersonCalendar): Promise<void> {
    await this.run(p, async () => {
      const renew = p.active;
      const answer = await this.api.link(this.group(), p.personId, renew);
      this.people.update((list) => list.map((x) => (x.personId === p.personId ? answer.person : x)));
      this.open.set(p.personId);
      this.link.set(this.document.location.origin + answer.path);
      return renew ? 'people.calendars.renewed' : 'people.calendars.created';
    });
  }

  protected async copy(p: PersonCalendar): Promise<void> {
    try {
      await navigator.clipboard.writeText(this.link());
      this.note.set({ id: p.personId, text: this.i18n.t('people.calendars.copied') });
    } catch {
      this.note.set({ id: p.personId, text: this.i18n.t('people.calendars.copy.failed'), bad: true });
    }
  }

  /** Runs a call with the buttons off and says next to the person what came of it. */
  private async run(p: PersonCalendar, call: () => Promise<I18nKey>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.note.set(null);
    try {
      const done = await call();
      this.note.set({ id: p.personId, text: this.i18n.t(done, { name: p.name }) });
    } catch (error) {
      console.warn('the calendar of a person failed', error);
      this.note.set({ id: p.personId, text: this.i18n.t('people.calendars.failed'), bad: true });
      // Someone else may have made or renewed the link meanwhile.
      await this.load();
    } finally {
      this.busy.set(false);
    }
  }
}
