import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  model,
  signal,
  untracked,
} from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Person, RoleTerm } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { EffectLine } from '../../ui/effect-line';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { StepUpCancelled } from '../auth/step-up';
import { I18n, I18nKey } from '../i18n/i18n';
import { ROLE_KEYS } from '../shell/shell';
import { STAFF_ROLES, checked, numericDate, parseDate } from './labels';
import { PeopleApi } from './people.api';

/** The days of a chosen role as typed; empty for none. */
export interface TypedDays {
  readonly from: string;
  readonly until: string;
}

/** The roles only a school admin gives, takes or dates (REQ-CUST-GOV-066). */
const ADMIN_ONLY: readonly Role[] = [Role.ROLE_SCHOOL_ADMIN, Role.ROLE_FINANCE_ADMIN, Role.ROLE_DPO_AUDITOR];

/** What the page says about each role. */
const HINTS: Partial<Record<Role, I18nKey>> = {
  [Role.ROLE_TEACHER]: 'people.role.teacherHint',
  [Role.ROLE_SECRETARY]: 'people.role.secretaryHint',
  [Role.ROLE_CARE_STAFF]: 'people.role.careHint',
  [Role.ROLE_KITCHEN_STAFF]: 'people.role.kitchenHint',
  [Role.ROLE_BUS_DRIVER]: 'people.role.busHint',
  [Role.ROLE_FINANCE_ADMIN]: 'people.role.financeHint',
  [Role.ROLE_SCHOOL_ADMIN]: 'people.role.adminHint',
  [Role.ROLE_DPO_AUDITOR]: 'people.role.dpoHint',
};

/** What the server refuses about the form, by its message. */
const REFUSED: Readonly<Record<string, I18nKey>> = {
  from: 'people.roles.error.from',
  until: 'people.roles.error.until',
  roles_gap: 'people.roles.error.gap',
  last_admin: 'people.roles.error.lastAdmin',
  admin_role: 'people.roles.error.adminRole',
  not_admin: 'people.roles.error.adminRole',
};

/** The typed roles for the server; the key of what is wrong with a day. */
export function termsOf(chosen: ReadonlyMap<Role, TypedDays>): RoleTerm[] | I18nKey {
  const out: RoleTerm[] = [];
  for (const role of STAFF_ROLES) {
    const days = chosen.get(role);
    if (!days) continue;
    const from = parseDate(days.from);
    const until = parseDate(days.until);
    if (days.from.trim() && !from) return 'people.roles.error.from';
    if (days.until.trim() && !until) return 'people.roles.error.until';
    out.push({ role, from, until });
  }
  return out;
}

/**
 * *Rollen* on the page of a staff member (board PersonDetail; REQ-CUST-GOV-066; UJ-01.S11, UJ-11.S61, E60, E62): the roles she has with their days, and
 * the form for the office. The form keeps what is typed until it is saved or closed, whatever arrives live; when somebody else changed the roles
 * meanwhile, saving says so and offers the new state.
 */
@Component({
  selector: 'sk-staff-roles',
  imports: [Button, Chip, DateDots, EffectLine, Field, Icon, Input],
  templateUrl: './staff-roles.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StaffRoles {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);
  readonly person = input.required<Person>();
  /** Who looks: the school admin gives every role, the secretary all but three. */
  readonly admin = input(false);
  readonly office = input(false);
  /** Her own page: nobody changes her own roles. */
  readonly own = input(false);
  /** She left; saving hires her again. */
  readonly left = input(false);
  /** The form is open. */
  readonly open = model(false);

  protected readonly all = STAFF_ROLES;
  protected readonly checked = checked;
  protected readonly admins = Role.ROLE_SCHOOL_ADMIN;
  protected readonly name = computed(() => `${this.person().firstName} ${this.person().lastName}`);
  protected readonly draft = signal<ReadonlyMap<Role, TypedDays> | null>(null);
  protected readonly busy = signal(false);
  protected readonly stale = signal(false);
  protected readonly problem = signal<I18nKey | null>(null);
  /** The state of the roles the form was opened with. */
  private seen = '';
  private key = '';

  /** She would lose the role as a teacher, now or later, and coaches or leads a class. */
  protected readonly leavesChildren = computed(() => {
    const p = this.person();
    const days = this.draft()?.get(Role.ROLE_TEACHER);
    const ends = !days || days.until.trim() !== '';
    return ends && p.roles.includes(Role.ROLE_TEACHER) && (p.coachees > 0 || p.classTeacherOf.length > 0);
  });

  /** Every chosen role has a last day: her access ends after it. */
  protected readonly allEnd = computed(() => {
    const chosen = [...(this.draft()?.values() ?? [])];
    return chosen.length > 0 && chosen.every((d) => d.until.trim() !== '');
  });

  constructor() {
    effect(() => {
      const open = this.open();
      untracked(() => (open ? this.start() : this.draft.set(null)));
    });
  }

  /** Opens the form with the roles as they are now. */
  protected start(): void {
    const p = this.person();
    this.seen = p.rolesState;
    this.key = crypto.randomUUID();
    this.stale.set(false);
    this.problem.set(null);
    this.draft.set(
      new Map(p.roleTerms.map((t) => [t.role, { from: numericDate(t.from), until: numericDate(t.until) }] as const)),
    );
  }

  protected mayGive(role: Role): boolean {
    return this.admin() || !ADMIN_ONLY.includes(role);
  }

  protected toggle(role: Role, on: boolean): void {
    const next = new Map(this.draft() ?? []);
    if (on) next.set(role, { from: '', until: '' });
    else next.delete(role);
    this.changed(next);
  }

  protected set(role: Role, days: TypedDays): void {
    this.changed(new Map(this.draft() ?? []).set(role, days));
  }

  private changed(next: ReadonlyMap<Role, TypedDays>): void {
    this.draft.set(next);
    this.problem.set(null);
    this.key = crypto.randomUUID();
  }

  protected label(role: Role): string {
    const key = ROLE_KEYS[role];
    return key ? this.i18n.t(key) : '';
  }

  protected hint(role: Role): string {
    const p = this.person();
    if (role === Role.ROLE_TEACHER && (p.coachees > 0 || p.classTeacherOf.length > 0)) {
      const parts: string[] = [];
      if (p.coachees > 0) parts.push(this.i18n.t('people.role.coachOf', { n: p.coachees }));
      if (p.classTeacherOf.length > 0)
        parts.push(this.i18n.t('people.staff.classTeacher', { classes: p.classTeacherOf.join(', ') }));
      return parts.join(' · ');
    }
    const key = HINTS[role];
    return key ? this.i18n.t(key) : '';
  }

  /** "ab 01.02.2027 bis 31.03.2027"; empty for a role without a day. */
  protected daysOf(t: RoleTerm): string {
    const [from, until] = [numericDate(t.from), numericDate(t.until)];
    if (from && until) return this.i18n.t('people.role.span', { from, until });
    if (from) return this.i18n.t('people.role.from', { from });
    return until ? this.i18n.t('people.role.until', { until }) : '';
  }

  /** Saves the whole set; the list shows it once the change arrives live. *Abbrechen* in the step-up keeps the form (UJ-11.E12). */
  protected async save(): Promise<void> {
    const chosen = this.draft();
    if (!chosen || chosen.size === 0 || this.busy()) return;
    const terms = termsOf(chosen);
    if (typeof terms === 'string') {
      this.problem.set(terms);
      return;
    }
    this.busy.set(true);
    this.problem.set(null);
    try {
      await this.api.setRoles({
        idempotencyKey: this.key,
        id: this.person().id,
        roles: [],
        terms,
        seen: this.seen,
      });
      this.open.set(false);
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      console.warn('the roles were not saved', error);
      if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED) this.stale.set(true);
      else this.problem.set(refusal(error));
    } finally {
      this.busy.set(false);
    }
  }
}

function refusal(error: unknown): I18nKey {
  return (error instanceof GrpcError && REFUSED[error.message]) || 'people.person.actionFailed';
}
