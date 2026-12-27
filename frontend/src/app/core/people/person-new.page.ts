import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { NewGuardian, SchoolClass, StaffRef } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { BackLink } from '../back-link';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { School } from '../school';
import { I18n, I18nKey } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { ROLE_KEYS } from '../shell/shell';
import { GRADES, offeredLanguages, STAFF_ROLES, checked, gradePick, parseDate, plausibleEmail, value } from './labels';
import { LettersApi } from '../letters/letters.api';
import { TrialNote, injectTrial } from '../letters/trial-prefill';
import { StepUpCancelled } from '../auth/step-up';
import { PeopleApi } from './people.api';

type Mode = 'student' | 'staff';

/** The fields of the form that need a correction, with the text of each. */
interface FormErrors {
  firstName?: I18nKey;
  lastName?: I18nKey;
  birth?: I18nKey;
  entered?: I18nKey;
  email?: I18nKey;
  grade?: I18nKey;
  classId?: I18nKey;
  roles?: I18nKey;
}

interface GuardianErrors {
  gFirst?: I18nKey;
  gLast?: I18nKey;
  gEmail?: I18nKey;
}

/**
 * Adding a person by hand (board PersonEdit, new; UJ-17.S7, S9): a student with grade, class, coach
 * (the class teacher by default) and guardians, or, for the school admin, a staff member with roles.
 * Nothing is sent on saving: invitations go out with a wave (slice 1A.7). A guardian whose email the
 * school knows is linked, not duplicated (the server decides).
 */
@Component({
  selector: 'sk-person-new-page',
  imports: [DateDots, RouterLink, Button, Field, Input, Icon, BackLink, TrialNote],
  providers: [LettersApi],
  templateUrl: './person-new.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PersonNewPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);
  private readonly router = inject(Router);
  private readonly session = inject(SessionStore);

  protected readonly grades = GRADES;
  private readonly school = inject(School);
  /** The languages the school offers (slice 5A.3); a new person starts with the default one. */
  protected readonly languages = computed(() => offeredLanguages(this.school.locales()));
  protected readonly staffRoles = STAFF_ROLES;
  protected readonly value = value;
  protected readonly checked = checked;
  /** Only the school admin adds staff and links guardians (PROFILES §3). */
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);

  protected readonly mode = signal<Mode>('student');
  protected readonly classes = signal<readonly SchoolClass[]>([]);
  /** Who can be a coach: a setting of the school (REQ-CUST-GOV-065). */
  protected readonly coaches = signal<readonly StaffRef[]>([]);

  protected readonly firstName = signal('');
  protected readonly lastName = signal('');
  protected readonly birth = signal('');
  /** The first day at the school: asked for who came for a trial, because no letter may guess it. */
  protected readonly entered = signal('');
  protected readonly locale = signal<string>(this.school.defaultLocale());
  protected readonly email = signal('');
  protected readonly grade = signal('');
  protected readonly classId = signal('');
  protected readonly coach = signal('');
  protected readonly roles = signal<readonly Role[]>([]);

  protected readonly guardians = signal<readonly NewGuardian[]>([]);
  protected readonly gFirst = signal('');
  protected readonly gLast = signal('');
  protected readonly gEmail = signal('');
  /** The office says that the address of the trial is this guardian's: nobody gets it without that. */
  protected readonly gAddress = signal(false);
  protected readonly gTried = signal(false);

  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly serverError = signal<ServerError | null>(null);
  /** One key per form: a repeated click or a retry after a lost answer adds the person once. */
  private readonly key = crypto.randomUUID();

  /** She came for a trial before: her name stands in the form, her letters come along. */
  protected readonly trial = injectTrial((child) => {
    this.firstName.set(child.firstName);
    this.lastName.set(child.lastName);
  });

  protected readonly errors = computed(() => {
    const staff = this.mode() === 'staff';
    const e: FormErrors = {};
    if (!this.firstName().trim()) e.firstName = 'people.error.firstName';
    if (!this.lastName().trim()) e.lastName = 'people.error.lastName';
    if (staff) {
      if (!plausibleEmail(this.email())) e.email = 'people.error.email';
      if (this.roles().length === 0) e.roles = 'people.error.roles';
    } else {
      if (this.birth().trim() && !parseDate(this.birth())) e.birth = 'people.error.date';
      if (this.email().trim() && !plausibleEmail(this.email())) e.email = 'people.error.email';
      if (this.trial.id() && !parseDate(this.entered())) e.entered = 'people.error.entered';
      if (!this.grade()) e.grade = 'people.error.gradeMissing';
      if (!this.classId()) e.classId = 'people.error.class';
    }
    return e;
  });
  /** The new guardian's fields: both names and a plausible email, once anything is typed. */
  protected readonly guardianErrors = computed(() => {
    const e: GuardianErrors = {};
    if (!this.gFirst().trim()) e.gFirst = 'people.error.firstName';
    if (!this.gLast().trim()) e.gLast = 'people.error.lastName';
    if (!plausibleEmail(this.gEmail())) e.gEmail = 'people.error.email';
    return e;
  });
  protected readonly guardianStarted = computed(
    () => !!(this.gFirst().trim() || this.gLast().trim() || this.gEmail().trim()),
  );

  /** The status line: what still needs a look, by field label. */
  protected readonly problems = computed(() => {
    const labels: Record<keyof FormErrors, I18nKey> = {
      firstName: 'people.field.firstName',
      lastName: 'people.field.lastName',
      birth: 'people.field.birthDate',
      entered: 'people.report.enteredOn',
      email: 'people.field.email',
      grade: 'people.field.grade',
      classId: 'people.field.class',
      roles: 'people.field.roles',
    };
    const list = (Object.keys(this.errors()) as (keyof FormErrors)[]).map((k) => this.i18n.t(labels[k]));
    if (this.guardianStarted() && Object.keys(this.guardianErrors()).length > 0)
      list.push(this.i18n.t('people.field.newGuardian'));
    return list;
  });

  constructor() {
    void this.api.classes().then(
      (answer) => {
        this.classes.set(answer.classes);
        this.coaches.set(answer.teachers.filter((t) => t.mayCoach));
      },
      (error: unknown) => console.warn('the classes did not load', error),
    );
  }

  protected setMode(mode: Mode): void {
    this.mode.set(mode);
    this.tried.set(false);
    this.serverError.set(null);
  }

  /** "9 · OS 7": the number with the label, so the two Kindergarten years can be told apart. */
  protected gradeLabel(grade: number): string {
    return gradePick(this.i18n, grade);
  }

  protected roleLabel(role: Role): string {
    const key = ROLE_KEYS[role];
    return key ? this.i18n.t(key) : '';
  }

  protected toggleRole(role: Role, on: boolean): void {
    this.roles.update((roles) => (on ? [...roles.filter((r) => r !== role), role] : roles.filter((r) => r !== role)));
  }

  /** The class teacher of the chosen class: the coach without an own choice. */
  protected readonly classTeacher = computed(
    () => this.classes().find((c) => c.id === this.classId())?.classTeacherName ?? '',
  );

  /** The person a pickup restriction may name: the warning stands until another person is typed or she is saved anyway. */
  protected readonly warned = signal('');
  protected readonly typed = computed(() => [this.firstName(), this.lastName(), this.email()].join('\n'));

  /** Adds the typed guardian to the list; false when a field needs a correction. */
  protected addGuardian(): boolean {
    this.gTried.set(true);
    if (Object.keys(this.guardianErrors()).length > 0) return false;
    const email = this.gEmail().trim().toLowerCase();
    if (!this.guardians().some((g) => g.email.toLowerCase() === email)) {
      this.guardians.update((list) => [
        ...list,
        { firstName: this.gFirst().trim(), lastName: this.gLast().trim(), email, trialAddress: this.gAddress() },
      ]);
    }
    this.clearGuardian();
    return true;
  }

  protected clearGuardian(): void {
    this.gFirst.set('');
    this.gLast.set('');
    this.gEmail.set('');
    this.gAddress.set(false);
    this.gTried.set(false);
  }

  protected removeGuardian(email: string): void {
    this.guardians.update((list) => list.filter((g) => g.email !== email));
  }

  /** Saves; anyway: the warning that a pickup restriction may name the person was read. */
  protected async save(anyway = false): Promise<void> {
    if (this.saving() || (this.mode() === 'student' && this.trial.waits())) return;
    this.tried.set(true);
    this.serverError.set(null);
    // A guardian typed but not added yet is added with the person.
    if (this.mode() === 'student' && this.guardianStarted() && !this.addGuardian()) return;
    if (Object.keys(this.errors()).length > 0) return;
    this.saving.set(true);
    try {
      const id =
        this.mode() === 'staff'
          ? await this.api.createStaff({
              idempotencyKey: this.key,
              firstName: this.firstName().trim(),
              lastName: this.lastName().trim(),
              email: this.email().trim(),
              locale: this.locale(),
              roles: [...this.roles()],
              restrictedPersonConfirmed: anyway,
            })
          : await this.api.createStudent({
              idempotencyKey: this.key,
              firstName: this.firstName().trim(),
              lastName: this.lastName().trim(),
              birthDate: this.birth().trim() ? parseDate(this.birth()) : undefined,
              locale: this.locale(),
              email: this.email().trim(),
              grade: Number(this.grade()),
              classId: this.classId(),
              coachUserId: this.coach(),
              guardians: [...this.guardians()],
              trialChildId: this.trial.id(),
              enteredOn: this.trial.id() ? parseDate(this.entered()) : undefined,
            });
      await this.router.navigate(['/people', id], { replaceUrl: true });
    } catch (error) {
      // Abbrechen in the step-up prompt: nothing saved, the form keeps its input.
      if (error instanceof StepUpCancelled) return;
      console.warn('saving the person failed', error);
      if (error instanceof GrpcError && error.message === 'restricted_person') {
        this.warned.set(this.typed());
        return;
      }
      if (error instanceof GrpcError && error.message === 'entered_on') {
        this.serverError.set({ key: 'people.error.enteredYear' });
        return;
      }
      this.serverError.set(this.trial.lost(error) ? { key: 'people.new.trialGone' } : serverErrorOf(error));
    } finally {
      this.saving.set(false);
    }
  }
}

/** A refusal of the server as the form shows it. */
interface ServerError {
  key: I18nKey;
  params?: Readonly<Record<string, string>>;
  /** The person whose page is the way forward. */
  personId?: string;
}

/** The demo's mail domain refusal names its domain (FAILED_PRECONDITION "mail_domain:<domain>"). */
function serverErrorOf(error: unknown): ServerError {
  if (error instanceof GrpcError && error.code === GrpcStatus.ALREADY_EXISTS) {
    // Somebody who was of the staff and left: she is hired again on her page.
    return error.message.startsWith('email_left:')
      ? { key: 'people.error.emailLeft', personId: error.message.slice('email_left:'.length) }
      : { key: 'people.error.emailTaken' };
  }
  if (
    error instanceof GrpcError &&
    error.code === GrpcStatus.FAILED_PRECONDITION &&
    error.message.startsWith('mail_domain:')
  ) {
    return { key: 'people.error.mailDomain', params: { domain: error.message.slice('mail_domain:'.length) } };
  }
  return { key: 'people.error.save' };
}
