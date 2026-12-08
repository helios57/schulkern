import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { SaveSchoolSettingsRequest } from '../../../gen/schulkern/core/v1/settings';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { zurichTime } from '../format/zurich-time';
import { I18n, I18nKey } from '../i18n/i18n';
import { checked, value } from '../people/labels';
import { CalendarDraft, CalendarErrors, checkCalendar, draftOf, holidayDates, yearDates, yearLabel } from './calendar';
import { SettingsApi } from './settings.api';

type Section = 'school' | 'calendar' | 'signIn';

/** The grades the login can start from (HarmoS): 5. to 9. Klasse; 9 is OS 7, the default. */
export const LOGIN_GRADES: readonly number[] = [7, 8, 9, 10, 11];

/** The first grade of the Oberstufe (OS 7). */
const OS_START = 9;

interface SchoolDraft {
  name: string;
  shortName: string;
  privacyUrl: string;
}

interface SchoolErrors {
  name?: I18nKey;
  shortName?: I18nKey;
  privacyUrl?: I18nKey;
}

interface SignInDraft {
  microsoft: boolean;
  google: boolean;
  grade: number;
}

/** A refusal of the server as the form shows it. */
interface ServerError {
  key: I18nKey;
  params?: Readonly<Record<string, string>>;
}

/**
 * The school settings (board SettingsSchool, slice 1B.1; UJ-17.S19, S20, S22): the school's name,
 * short name and privacy notice; the school year with its holidays; the sign-in methods and the grade
 * from which students get their own login. Each card is read first and edited after *Bearbeiten*; one
 * card is edited at a time, *Abbrechen* drops the edit, *Speichern* saves that section and says when.
 * The languages, rooms, subjects, workload bands and the links to the time windows, the theme and the
 * audit trail join with their slices.
 */
@Component({
  selector: 'sk-settings-page',
  imports: [Button, Chip, Field, Icon, Input],
  templateUrl: './settings.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SettingsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SettingsApi);

  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly grades = LOGIN_GRADES;
  protected readonly holidayDates = holidayDates;

  protected readonly settings = this.api.settings;
  protected readonly failed = signal(false);
  protected readonly year = computed(() => yearLabel(this.settings()?.calendar));
  protected readonly yearDates = computed(() => yearDates(this.settings()?.calendar));
  /** The switchable sign-in methods and whether each is on (the sign-in link is always on). */
  protected readonly methods = computed(() => {
    const signIn = this.settings()?.signIn;
    const methods: readonly { key: I18nKey; on: boolean }[] = [
      { key: 'settings.signin.microsoft', on: !!signIn?.microsoft },
      { key: 'settings.signin.google', on: !!signIn?.google },
    ];
    return methods;
  });

  /** The card being edited; null while every card is read. */
  protected readonly editing = signal<Section | null>(null);
  /** The card saved last and when ("08:00"). */
  protected readonly saved = signal<{ section: Section; time: string } | null>(null);
  protected readonly saving = signal(false);
  protected readonly tried = signal(false);
  protected readonly serverError = signal<ServerError | null>(null);
  /** One key per opened form: a repeated click or a retry after a lost answer saves once. */
  private key = '';

  protected readonly school = signal<SchoolDraft>({ name: '', shortName: '', privacyUrl: '' });
  protected readonly calendar = signal<CalendarDraft>({ from: '', to: '', holidays: [] });
  protected readonly signIn = signal<SignInDraft>({ microsoft: false, google: false, grade: OS_START });
  private nextHoliday = 1;

  protected readonly schoolErrors = computed(() => {
    const d = this.school();
    const e: SchoolErrors = {};
    if (!d.name.trim()) e.name = 'settings.error.name';
    if (!d.shortName.trim()) e.shortName = 'settings.error.short';
    const url = d.privacyUrl.trim();
    if (url && (!url.startsWith('https://') || url.length <= 'https://'.length || /\s/.test(url)))
      e.privacyUrl = 'settings.error.privacy';
    return e;
  });
  protected readonly calendarCheck = computed(() => checkCalendar(this.calendar()));
  protected readonly calendarErrors = computed<CalendarErrors>(() => this.calendarCheck().errors);

  constructor() {
    this.api.load().catch((error: unknown) => {
      console.warn('the settings did not load', error);
      this.failed.set(true);
    });
  }

  protected gradeLabel(grade: number): string {
    return grade === OS_START
      ? this.i18n.t('settings.signin.grade.os', { n: grade - 2 })
      : this.i18n.t('settings.signin.grade.n', { n: grade - 2 });
  }

  protected open(section: Section): void {
    const s = this.settings();
    if (!s) return;
    this.key = crypto.randomUUID();
    this.tried.set(false);
    this.serverError.set(null);
    this.saved.set(null);
    if (section === 'school') {
      this.school.set({
        name: s.school?.name ?? '',
        shortName: s.school?.shortName ?? '',
        privacyUrl: s.school?.privacyUrl ?? '',
      });
    } else if (section === 'calendar') {
      const draft = draftOf(s.calendar);
      this.nextHoliday = draft.holidays.length + 1;
      this.calendar.set(draft);
    } else {
      this.signIn.set({
        microsoft: !!s.signIn?.microsoft,
        google: !!s.signIn?.google,
        grade: s.signIn?.loginGrade || OS_START,
      });
    }
    this.editing.set(section);
  }

  protected cancel(): void {
    this.editing.set(null);
    this.serverError.set(null);
  }

  protected setSchool(patch: Partial<SchoolDraft>): void {
    this.school.update((d) => ({ ...d, ...patch }));
  }

  protected setCalendar(patch: Partial<CalendarDraft>): void {
    this.calendar.update((d) => ({ ...d, ...patch }));
  }

  protected setHoliday(id: number, patch: Partial<{ name: string; from: string; to: string }>): void {
    this.calendar.update((d) => ({ ...d, holidays: d.holidays.map((h) => (h.id === id ? { ...h, ...patch } : h)) }));
  }

  protected addHoliday(): void {
    const id = this.nextHoliday++;
    this.calendar.update((d) => ({ ...d, holidays: [...d.holidays, { id, name: '', from: '', to: '' }] }));
  }

  protected removeHoliday(id: number): void {
    this.calendar.update((d) => ({ ...d, holidays: d.holidays.filter((h) => h.id !== id) }));
  }

  protected setSignIn(patch: Partial<SignInDraft>): void {
    this.signIn.update((d) => ({ ...d, ...patch }));
  }

  protected holidayLabel(name: string): string {
    return name.trim() || this.i18n.t('settings.calendar.holiday.new');
  }

  protected save(section: Section): Promise<void> {
    this.tried.set(true);
    this.serverError.set(null);
    if (section === 'school') {
      if (Object.keys(this.schoolErrors()).length > 0) return Promise.resolve();
      const d = this.school();
      return this.send(section, {
        idempotencyKey: this.key,
        section: {
          $case: 'school',
          school: { name: d.name.trim(), shortName: d.shortName.trim(), privacyUrl: d.privacyUrl.trim() },
        },
      });
    }
    if (section === 'calendar') {
      const calendar = this.calendarCheck().calendar;
      if (!calendar) return Promise.resolve();
      return this.send(section, { idempotencyKey: this.key, section: { $case: 'calendar', calendar } });
    }
    const d = this.signIn();
    return this.send(section, {
      idempotencyKey: this.key,
      section: { $case: 'signIn', signIn: { microsoft: d.microsoft, google: d.google, loginGrade: d.grade } },
    });
  }

  private async send(section: Section, request: SaveSchoolSettingsRequest): Promise<void> {
    if (this.saving()) return;
    this.saving.set(true);
    try {
      const answer = await this.api.save(request);
      this.editing.set(null);
      this.saved.set({ section, time: answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '' });
    } catch (error) {
      console.warn('saving the settings failed', error);
      this.serverError.set(serverErrorOf(error));
    } finally {
      this.saving.set(false);
    }
  }
}

/** The field the server named (INVALID_ARGUMENT), the demo's domain, or that it did not answer. */
function serverErrorOf(error: unknown): ServerError {
  if (error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT) {
    const keys: Readonly<Record<string, I18nKey>> = {
      name: 'settings.error.name',
      short_name: 'settings.error.short',
      privacy_url: 'settings.error.privacy',
      first_day: 'settings.error.yearOverlap',
      last_day: 'settings.error.yearOrder',
      holiday: 'settings.error.holiday',
      login_grade: 'settings.error.save',
    };
    return { key: keys[error.message] ?? 'settings.error.save' };
  }
  if (
    error instanceof GrpcError &&
    error.code === GrpcStatus.FAILED_PRECONDITION &&
    error.message.startsWith('link_domain:')
  ) {
    return { key: 'settings.error.linkDomain', params: { domain: error.message.slice('link_domain:'.length) } };
  }
  return { key: 'settings.error.save' };
}
