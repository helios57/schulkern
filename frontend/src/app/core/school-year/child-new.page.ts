import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { ListYearStudentsResponse } from '../../../gen/schulkern/core/v1/school_year';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { injectOwnNavigation } from '../own-navigation';
import { GRADES, gradePick, offeredLanguages, checked, parseDate, plausibleEmail, value } from '../people/labels';
import { LettersApi } from '../letters/letters.api';
import { TrialNote, injectTrial } from '../letters/trial-prefill';
import { School } from '../school';
import { SchoolYearApi } from './school-year.api';

type FieldName = 'first' | 'last' | 'birth' | 'grade' | 'day' | 'gFirst' | 'gLast' | 'gEmail';

/** Which field the server means (INVALID_ARGUMENT names it). */
const SERVER: Readonly<Record<string, FieldName>> = {
  first_name: 'first',
  last_name: 'last',
  birth_date: 'birth',
  grade: 'grade',
  first_day: 'day',
  guardian_email: 'gEmail',
  guardian_name: 'gFirst',
};

/**
 * *Kind hinzufügen* in a school year in preparation (board YearStudents, slice 11A.2b; UJ-07.S28): a child who enters, with one guardian. She is only
 * in the new year, and nobody is told or invited.
 */
@Component({
  selector: 'sk-year-child-new-page',
  imports: [DateDots, RouterLink, BackLink, LeaveQuestion, Button, Field, Input, Icon, TrialNote],
  providers: [Leave, LettersApi],
  templateUrl: './child-new.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearChildNewPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SchoolYearApi);
  private readonly leave = inject(Leave);
  private readonly lead = injectOwnNavigation();
  private readonly school = inject(School);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly grades = GRADES;
  protected readonly languages = computed(() => offeredLanguages(this.school.locales()));

  protected readonly data = signal<ListYearStudentsResponse | null>(null);
  protected readonly failed = signal(false);

  protected readonly form = signal({
    first: '',
    last: '',
    birth: '',
    grade: '',
    day: '',
    classId: '',
    coach: '',
    locale: this.school.defaultLocale() as string,
    gFirst: '',
    gLast: '',
    gEmail: '',
    /** The office says that the address of the trial is the guardian's. */
    gAddress: false,
  });
  /** She came for a trial before: her name stands in the form, her letters come along. */
  protected readonly trial = injectTrial((child) =>
    this.form.update((f) => ({ ...f, first: child.firstName, last: child.lastName })),
  );
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  private readonly refused = signal<{ field: FieldName; key: I18nKey } | null>(null);
  protected readonly problem = signal('');
  /** One key per content: a repeated click or a retry after a lost answer adds the child once. */
  private key = crypto.randomUUID();
  private readonly typed = signal(false);

  private readonly missing = computed(() => {
    const f = this.form();
    const e: Partial<Record<FieldName, I18nKey>> = {};
    if (!f.first.trim()) e.first = 'people.error.firstName';
    if (!f.last.trim()) e.last = 'people.error.lastName';
    if (f.birth.trim() && !parseDate(f.birth)) e.birth = 'people.error.date';
    if (f.day.trim() && !parseDate(f.day)) e.day = 'people.error.date';
    if (this.trial.id() && !f.day.trim()) e.day = 'people.error.entered';
    if (!f.grade) e.grade = 'people.error.gradeMissing';
    if (f.gFirst.trim() || f.gLast.trim() || f.gEmail.trim()) {
      if (!f.gFirst.trim()) e.gFirst = 'people.error.firstName';
      if (!f.gLast.trim()) e.gLast = 'people.error.lastName';
      if (!plausibleEmail(f.gEmail)) e.gEmail = 'people.error.email';
    }
    return e;
  });
  /** What each field needs, once the person tried to save, or what the server refused. */
  protected readonly problems = computed((): Partial<Record<FieldName, string>> => {
    const e: Partial<Record<FieldName, I18nKey>> = this.tried() ? { ...this.missing() } : {};
    const refused = this.refused();
    if (refused) e[refused.field] = refused.key;
    return Object.fromEntries(Object.entries(e).map(([field, key]) => [field, this.i18n.t(key)]));
  });
  protected readonly later = computed(() => {
    const f = this.form();
    return f.gFirst.trim() || f.gLast.trim()
      ? this.i18n.t('schoolyear.new.later', { name: `${f.gFirst.trim()} ${f.gLast.trim()}`.trim() })
      : this.i18n.t('schoolyear.nobody');
  });

  /** Asks before something typed is lost. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  constructor() {
    inject(DestroyRef).onDestroy(this.leave.watch({ dirty: () => this.typed(), discard: () => this.typed.set(false) }));
    void this.api.students().then(
      (data) => this.data.set(data),
      (error: unknown) => {
        console.warn('the classes did not load', error);
        this.failed.set(true);
      },
    );
  }

  protected gradeLabel(grade: number): string {
    return gradePick(this.i18n, grade);
  }

  protected set(patch: Partial<ReturnType<typeof this.form>>): void {
    this.form.update((f) => ({ ...f, ...patch }));
    this.refused.set(null);
    this.typed.set(true);
    this.key = crypto.randomUUID();
  }

  protected async save(): Promise<void> {
    this.tried.set(true);
    this.problem.set('');
    if (this.saving() || this.trial.waits() || Object.keys(this.missing()).length > 0) return;
    this.saving.set(true);
    const f = this.form();
    try {
      await this.api.add({
        idempotencyKey: this.key,
        yearId: this.data()!.yearId,
        firstName: f.first.trim(),
        lastName: f.last.trim(),
        birthDate: parseDate(f.birth),
        grade: Number(f.grade),
        firstDay: parseDate(f.day),
        classId: f.classId,
        coachUserId: f.coach,
        locale: f.locale,
        guardianFirstName: f.gFirst.trim(),
        guardianLastName: f.gLast.trim(),
        guardianEmail: f.gEmail.trim(),
        trialChildId: this.trial.id(),
        guardianTrialAddress: !!this.trial.id() && f.gAddress && !!f.gEmail.trim(),
      });
      this.api.undo.set({
        text: this.i18n.t('schoolyear.new.saved', { name: `${f.first.trim()} ${f.last.trim()}` }),
        saves: [],
      });
      this.typed.set(false);
      await this.lead(() => ({ commands: ['/school-year/children'], extras: { replaceUrl: true } }));
    } catch (error) {
      console.warn('the child was not added', error);
      const field = error instanceof GrpcError ? SERVER[error.message] : undefined;
      if (error instanceof GrpcError && error.code === GrpcStatus.ALREADY_EXISTS)
        this.refused.set({ field: 'gEmail', key: 'schoolyear.new.emailTaken' });
      else if (field === 'day') this.refused.set({ field, key: 'schoolyear.new.dayOutside' });
      else if (field) this.refused.set({ field, key: 'schoolyear.new.check' });
      else this.problem.set(this.i18n.t(this.trial.lost(error) ? 'people.new.trialGone' : 'schoolyear.notSaved'));
    } finally {
      this.saving.set(false);
    }
  }
}
