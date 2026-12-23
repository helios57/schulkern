import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  linkedSignal,
  signal,
  untracked,
} from '@angular/core';
import { Router, ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { map } from 'rxjs';
import { toSignal } from '@angular/core/rxjs-interop';
import {
  Address,
  Correction,
  GuardianFlags,
  Person,
  PersonKind,
  PlanStanding,
  PlanStandingState,
  PersonStatus,
  Phone,
  StudentStatistics,
} from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { BackLink } from '../back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { EffectLine } from '../../ui/effect-line';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { ROLE_KEYS } from '../shell/shell';
import {
  STAFF_ROLES,
  FIELD_KEYS,
  STATUS,
  flagKeys,
  gradeText,
  languageKey,
  numericDate,
  plausibleEmail,
  zurichDateTime,
  zurichDay,
} from './labels';
import { StepUpCancelled } from '../auth/step-up';
import { HealthSlot } from './health-slot';
import { PeopleApi } from './people.api';
import { CURRICULA, SEXES, addressLine, countryName, formatPhone, languageName, phoneKey } from './contact';
import { CoachRole } from './coach-role';
import { ContactPersons } from './contact-persons';
import { StaffApi } from './staff.api';
import { StaffExitPanel } from './staff-exit';
import { StaffRecoveryPanel } from './staff-recovery';
import { StudentLevelPanel } from './student-level';

/** What the person page says about each staff role it lists (board PersonDetail, *Rollen*). */
const ROLE_HINTS: Partial<Record<Role, I18nKey>> = {
  [Role.ROLE_TEACHER]: 'people.role.teacherHint',
  [Role.ROLE_SECRETARY]: 'people.role.secretaryHint',
  [Role.ROLE_SCHOOL_ADMIN]: 'people.role.adminHint',
};

/**
 * A person's page (board PersonDetail, UJ-17.S4–S10, S49): a student's master data with the local
 * corrections of imported fields (*Korrektur aufheben*), account and guardians with their rights
 * (the school admin edits the rights, links and unlinks guardians); a guardian's account and
 * children; a staff member's roles, master data and account. The school admin locks and unlocks an
 * account, and the office opens the recovery of a staff member who lost every second factor (slice 5C.2). It loads again when the people change (live).
 */
@Component({
  selector: 'sk-person-page',
  imports: [
    RouterLink,
    Button,
    Chip,
    Icon,
    EffectLine,
    CoachRole,
    ContactPersons,
    HealthSlot,
    StaffExitPanel,
    StaffRecoveryPanel,
    StudentLevelPanel,
    BackLink,
  ],
  providers: [StaffApi],
  templateUrl: './person.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PersonPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);
  private readonly session = inject(SessionStore);
  protected readonly staffApi = inject(StaffApi);
  protected readonly dayText = numericDate;
  /** Guardian links and rights and account locks are the school admin's (PROFILES §3). */
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  /** A command of the page is running; its buttons wait. */
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  /** The person on the page is the signed-in one: nobody changes her own roles. */
  protected readonly own = computed(() => this.person()?.id === this.session.me()?.userId);
  /** The office roles being edited (Rollen bearbeiten); null while the list is shown. */
  protected readonly editing = signal<ReadonlySet<Role> | null>(null);
  protected readonly staffRoles = STAFF_ROLES;
  protected readonly locked = computed(() => this.person()?.account?.status === PersonStatus.PERSON_STATUS_LOCKED);
  /** An open invitation the office can send again (*Erneut einladen*, UJ-17.S15). */
  protected readonly invited = computed(() => this.person()?.account?.status === PersonStatus.PERSON_STATUS_INVITED);
  /** The mail server refused the address (UJ-17.S16): the office corrects it here. */
  protected readonly undeliverable = computed(
    () => this.person()?.account?.status === PersonStatus.PERSON_STATUS_UNDELIVERABLE,
  );
  /** Shown after Erneut einladen: "Der neue Link gilt 7 Tage." */
  protected readonly reinvited = signal(false);
  /** The corrected address being typed, and why it was not saved (null when nothing is wrong). */
  protected readonly newEmail = signal('');
  protected readonly emailError = signal<{ key: I18nKey; params?: Record<string, string> } | null>(null);
  private readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    initialValue: '',
  });

  protected readonly person = signal<Person | null>(null);
  /** The student's plan of the current epoch: only a school with the epochs feature tells it (UJ-17.S52). */
  protected readonly plan = signal<PlanStanding | null>(null);
  protected readonly planState = computed(() => {
    switch (this.plan()?.state) {
      case PlanStandingState.PLAN_STANDING_STATE_DRAFT:
        return 'people.person.plan.draft';
      case PlanStandingState.PLAN_STANDING_STATE_SUBMITTED:
        return 'people.person.plan.submitted';
      case PlanStandingState.PLAN_STANDING_STATE_CONFIRMED:
        return 'people.person.plan.confirmed';
      default:
        return 'people.person.plan.none';
    }
  });
  /** The target band as the reader writes it: "22–24" (tenths of a WS), "28" for a fixed value. */
  protected readonly band = computed(() => {
    const plan = this.plan();
    if (!plan || plan.targetMinTenths === 0) return '';
    const text = (tenths: number) => {
      const s = tenths % 10 === 0 ? String(tenths / 10) : (tenths / 10).toFixed(1);
      return this.i18n.locale() === 'en' ? s : s.replace('.', ',');
    };
    return plan.targetMinTenths === plan.targetMaxTenths
      ? text(plan.targetMinTenths)
      : `${text(plan.targetMinTenths)}–${text(plan.targetMaxTenths)}`;
  });
  protected readonly missing = signal(false);
  protected readonly status = STATUS;

  protected readonly student = computed(() => this.person()?.kind === PersonKind.PERSON_KIND_STUDENT);
  protected readonly guardian = computed(() => this.person()?.kind === PersonKind.PERSON_KIND_GUARDIAN);
  protected readonly staff = computed(() => this.person()?.kind === PersonKind.PERSON_KIND_STAFF);
  /** What the page *Stufe ändern* hands over with the navigation. */
  private readonly handedOver = Number(inject(Router).currentNavigation()?.extras.state?.['levelStayed'] ?? 0);
  /** The enrolments that stay in the old time grid after a level was saved there: of that person, never of the next one. */
  protected readonly levelStayed = linkedSignal<string, number>({
    source: this.id,
    computation: (_, before) => (before ? 0 : this.handedOver),
  });
  /** A level changed or reset: the page loads again at once (the live event follows). */
  protected levelSaved(): void {
    this.api.changes.update((n) => n + 1);
  }

  /** *Wiederherstellung eröffnen*: for an active staff member but oneself, unless the reader's own is open already. */
  protected readonly canRecover = computed(
    () =>
      this.staff() &&
      !this.own() &&
      this.person()?.account?.status === PersonStatus.PERSON_STATUS_ACTIVE &&
      this.staffApi.form() === null &&
      (!this.staffApi.recoveryOpen() || (!this.admin() && !this.staffApi.recovery()?.openedByMe)),
  );

  /** *Austritt planen*: the school admin, for anybody of the staff but herself, while none is planned. */
  protected readonly canPlanExit = computed(
    () =>
      this.admin() &&
      this.staff() &&
      !this.own() &&
      !this.left() &&
      (this.staffApi.exit() === null || !this.staffApi.exitPlanned()) &&
      this.staffApi.form() === null,
  );
  /** She was of the staff and has no staff role now, also when she is a guardian here: she can be hired again. */
  protected readonly left = computed(
    () =>
      this.staff() && !(this.person()?.roles ?? []).some((r) => r !== Role.ROLE_GUARDIAN && r !== Role.ROLE_STUDENT_OS),
  );
  protected readonly active = computed(() => this.person()?.account?.status === PersonStatus.PERSON_STATUS_ACTIVE);

  /** A teacher's page leads to her coachees (Coachees ansehen, slice 1A.8). */
  protected readonly teacher = computed(() => this.staff() && (this.person()?.roles ?? []).includes(Role.ROLE_TEACHER));

  /** *Angaben für die Statistik* (UJ-17.S58): the five values; the AHV number only here. */
  protected stats(st: StudentStatistics | undefined): { key: I18nKey; value: string; e2e: string }[] {
    const locale = this.i18n.locale();
    const none = this.i18n.t('people.unknown');
    const sex = SEXES.find((x) => x.code === st?.sex);
    const curriculum = CURRICULA.find((x) => x.code === st?.curriculumStatus);
    return [
      { key: 'people.stats.sex', value: sex ? this.i18n.t(sex.key) : none, e2e: 'sex' },
      {
        key: 'people.stats.nationality',
        value: countryName(st?.nationality ?? '', locale) || none,
        e2e: 'nationality',
      },
      {
        key: 'people.stats.firstLanguage',
        value: languageName(st?.firstLanguage ?? '', locale) || none,
        e2e: 'firstLanguage',
      },
      { key: 'people.stats.ahv', value: st?.ahvNumber || none, e2e: 'ahv' },
      { key: 'people.stats.curriculum', value: curriculum ? this.i18n.t(curriculum.key) : none, e2e: 'curriculum' },
    ];
  }

  protected readonly numericDate = numericDate;

  /** The household's address in one line (the country when it is not Switzerland). */
  protected addressText(a: Address | undefined): string {
    return addressLine(a, (code) => countryName(code, this.i18n.locale()));
  }

  /** "Mobil +41 79 000 11 22". */
  protected phoneText(p: Phone): string {
    return `${this.i18n.t(phoneKey(p.kind))} ${formatPhone(p.number)}`;
  }

  protected readonly formatPhone = formatPhone;

  protected readonly kindKey = computed<I18nKey>(() =>
    this.student() ? 'people.kind.student' : this.guardian() ? 'people.kind.guardian' : 'people.kind.staff',
  );

  /** The office roles first, then any other role the person holds (kitchen, care, …). */
  protected readonly roles = computed(() => {
    const p = this.person();
    if (!p) return [];
    const held = new Set(p.roles);
    const rows = STAFF_ROLES.map((role) => ({ role, on: held.has(role) }));
    for (const role of p.roles) if (!STAFF_ROLES.includes(role)) rows.push({ role, on: true });
    return rows;
  });

  constructor() {
    // A link to a child or a guardian opens the next person on the same page: what was typed for the one before goes.
    effect(() => {
      this.id();
      untracked(() => {
        this.editing.set(null);
        this.newEmail.set('');
        this.emailError.set(null);
        this.reinvited.set(false);
        this.failed.set(false);
      });
    });
    let latest = 0;
    effect(() => {
      this.api.changes();
      const id = this.id();
      const call = ++latest;
      untracked(() =>
        this.api.personAndPlan(id).then(
          (answer) => {
            if (call !== latest) return;
            this.person.set(answer.person ?? null);
            this.plan.set(answer.plan ?? null);
            this.missing.set(!answer.person);
            this.loadStanding(answer.person);
          },
          (error: unknown) => {
            console.warn('the person did not load', error);
            if (call === latest) this.missing.set(true);
          },
        ),
      );
    });
  }

  /** What is under way for a staff member; nothing of it for anyone else. */
  private loadStanding(p: Person | undefined): void {
    if (p?.kind !== PersonKind.PERSON_KIND_STAFF) return this.staffApi.clear();
    this.staffApi.load(p.id).catch((error: unknown) => console.warn('the standing did not load', error));
  }

  /** The correction of a field, if any. */
  protected correction(p: Person, field: string): Correction | undefined {
    return p.corrections.find((c) => c.field === field);
  }

  protected fieldLabel(field: string): string {
    const key = FIELD_KEYS[field];
    return key ? this.i18n.t(key) : field;
  }

  /** A value as the page shows it: a date as dd.MM.yyyy, nothing as "keine". */
  protected shown(field: string, value: string): string {
    if (!value) return this.i18n.t('people.none');
    if (field === 'birth_date') return value.split('-').reverse().join('.');
    return value;
  }

  protected correctedBy(c: Correction): string {
    return this.i18n.t('people.correction.byText', {
      name: c.byName || this.i18n.t('people.audit.gone'),
      at: zurichDateTime(c.at),
    });
  }

  protected removeCorrection(p: Person, field: string): Promise<boolean> {
    return this.run(() => this.api.removeCorrection(p.id, field));
  }

  protected unlink(p: Person, guardianId: string): Promise<boolean> {
    return this.run(() => this.api.unlinkGuardian(p.id, guardianId));
  }

  protected setLocked(p: Person, locked: boolean): Promise<boolean> {
    return this.run(() => this.api.setLocked(p.id, locked));
  }

  /** Erneut einladen: a new link valid 7 days; the old one stops working (UJ-17.S15). */
  protected async reinvite(p: Person): Promise<void> {
    this.reinvited.set(false);
    await this.run(() => this.api.resend({ personId: p.id }).then(() => undefined));
    if (!this.failed()) this.reinvited.set(true);
  }

  /** Adresse korrigieren: the person is not yet invited again; the next wave reaches her (UJ-17.S16). */
  protected async correctEmail(p: Person): Promise<void> {
    const email = this.newEmail().trim();
    if (!plausibleEmail(email)) {
      this.emailError.set({ key: 'people.error.email' });
      return;
    }
    if (this.busy()) return;
    this.busy.set(true);
    this.emailError.set(null);
    try {
      await this.api.correctEmail(p.id, email);
      this.newEmail.set('');
    } catch (error) {
      console.warn('the address was not corrected', error);
      this.emailError.set(emailErrorOf(error));
    } finally {
      this.busy.set(false);
    }
  }

  /** The invitation's wave with its dates (UJ-17.S15). */
  protected waveText(p: Person): string {
    const a = p.account;
    if (!a || a.wave === 0) return this.i18n.t('people.account.noWave');
    const params = { n: a.wave, sent: zurichDay(a.invitedAt), accepted: zurichDay(a.acceptedAt) };
    return this.i18n.t(a.acceptedAt ? 'people.account.waveAccepted' : 'people.account.waveSent', params);
  }

  protected typed(event: Event): string {
    return (event.target as HTMLInputElement).value;
  }

  /** Rollen bearbeiten: the office roles the person holds, as checkboxes. */
  protected editRoles(p: Person): void {
    this.failed.set(false);
    this.editing.set(new Set(p.roles.filter((r) => STAFF_ROLES.includes(r))));
  }

  protected toggleRole(role: Role, on: boolean): void {
    const next = new Set(this.editing() ?? []);
    if (on) next.add(role);
    else next.delete(role);
    this.editing.set(next);
  }

  protected checked(event: Event): boolean {
    return (event.target as HTMLInputElement).checked;
  }

  /**
   * Saves the roles (UJ-01.S11): the person's open sessions end, and she is told by email. The list
   * shows the new roles once the change arrives live.
   */
  protected async saveRoles(p: Person): Promise<void> {
    const chosen = this.editing();
    if (!chosen || chosen.size === 0) return;
    const roles = STAFF_ROLES.filter((r) => chosen.has(r));
    // Abbrechen in the step-up prompt saves nothing and keeps the form with its input (UJ-11.E12).
    if (await this.run(() => this.api.setRoles(p.id, roles))) this.editing.set(null);
  }

  /** Runs a command of the page; the page follows the change live (PeopleChanged). True when it ran. */
  private async run(command: () => Promise<void>): Promise<boolean> {
    if (this.busy()) return false;
    this.busy.set(true);
    this.failed.set(false);
    try {
      await command();
      return true;
    } catch (error) {
      if (!(error instanceof StepUpCancelled)) {
        console.warn('the change failed', error);
        this.failed.set(true);
      }
      return false;
    } finally {
      this.busy.set(false);
    }
  }

  protected grade(p: Person): string {
    const g = gradeText(p.grade);
    return this.i18n.t(g.key, g.params);
  }

  protected birth(p: Person): string {
    return numericDate(p.birthDate) || this.i18n.t('people.unknown');
  }

  protected language(p: Person): string {
    return this.i18n.t(languageKey(p.locale));
  }

  /** The day the roster sync first missed the person. */
  protected missingDay(p: Person): string {
    return zurichDay(p.missingSince);
  }

  protected source(p: Person): string {
    if (p.imported) return this.i18n.t('people.source.importedOn', { date: zurichDay(p.lastSyncedAt) });
    if (p.createdByName)
      return this.i18n.t('people.source.manualBy', { name: p.createdByName, date: zurichDay(p.createdAt) });
    return this.i18n.t('people.source.manual');
  }

  protected lastSignIn(p: Person): string {
    return p.account?.lastSignInAt ? zurichDateTime(p.account.lastSignInAt) : this.i18n.t('people.account.never');
  }

  protected secondFactor(p: Person): string {
    const a = p.account;
    if (a?.secondFactor) return this.i18n.t('people.secondFactor.set');
    return this.i18n.t(
      a?.secondFactorRequired ? 'people.secondFactor.requiredMissing' : 'people.secondFactor.voluntary',
    );
  }

  protected rights(flags: GuardianFlags | undefined): { granted: string[]; denied: string } {
    const { granted, denied } = flagKeys(flags);
    return { granted: granted.map((k) => this.i18n.t(k)), denied: denied.map((k) => this.i18n.t(k)).join(', ') };
  }

  protected roleLabel(role: Role): string {
    const key = ROLE_KEYS[role];
    return key ? this.i18n.t(key) : '';
  }

  protected roleHint(role: Role, p: Person): string {
    if (role === Role.ROLE_TEACHER && (p.coachees > 0 || p.classTeacherOf.length > 0)) {
      const parts: string[] = [];
      if (p.coachees > 0) parts.push(this.i18n.t('people.role.coachOf', { n: p.coachees }));
      if (p.classTeacherOf.length > 0)
        parts.push(this.i18n.t('people.staff.classTeacher', { classes: p.classTeacherOf.join(', ') }));
      return parts.join(' · ');
    }
    const key = ROLE_HINTS[role];
    return key ? this.i18n.t(key) : '';
  }
}

/** Why a corrected address was not saved: taken, outside the demo's domain, bad, or no answer. */
function emailErrorOf(error: unknown): { key: I18nKey; params?: Record<string, string> } {
  if (error instanceof GrpcError) {
    if (error.code === GrpcStatus.ALREADY_EXISTS) return { key: 'people.error.emailTaken' };
    if (error.code === GrpcStatus.INVALID_ARGUMENT) return { key: 'people.error.email' };
    if (error.code === GrpcStatus.FAILED_PRECONDITION && error.message.startsWith('mail_domain:'))
      return { key: 'people.error.mailDomain', params: { domain: error.message.slice('mail_domain:'.length) } };
  }
  return { key: 'people.person.actionFailed' };
}
