import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { map } from 'rxjs';
import { toSignal } from '@angular/core/rxjs-interop';
import { GuardianFlags, Person, PersonKind } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { ROLE_KEYS } from '../shell/shell';
import {
  STAFF_ROLES,
  STATUS,
  flagKeys,
  gradeText,
  languageKey,
  numericDate,
  zurichDateTime,
  zurichDay,
} from './labels';
import { PeopleApi } from './people.api';

/** What the person page says about each staff role it lists (board PersonDetail, *Rollen*). */
const ROLE_HINTS: Partial<Record<Role, I18nKey>> = {
  [Role.ROLE_TEACHER]: 'people.role.teacherHint',
  [Role.ROLE_SECRETARY]: 'people.role.secretaryHint',
  [Role.ROLE_SCHOOL_ADMIN]: 'people.role.adminHint',
};

/**
 * A person's page (board PersonDetail, UJ-17.S4, S7, S9): a student's master data, account and
 * guardians with their rights; a guardian's account and children; a staff member's roles, master
 * data and account. Corrections, rights, locks and the coach change arrive with their slices. It
 * loads again when the people change (live).
 */
@Component({
  selector: 'sk-person-page',
  imports: [RouterLink, Button, Chip, Icon],
  templateUrl: './person.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PersonPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);
  private readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    initialValue: '',
  });

  protected readonly person = signal<Person | null>(null);
  protected readonly missing = signal(false);
  protected readonly status = STATUS;

  protected readonly student = computed(() => this.person()?.kind === PersonKind.PERSON_KIND_STUDENT);
  protected readonly guardian = computed(() => this.person()?.kind === PersonKind.PERSON_KIND_GUARDIAN);
  protected readonly staff = computed(() => this.person()?.kind === PersonKind.PERSON_KIND_STAFF);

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
    let latest = 0;
    effect(() => {
      this.api.changes();
      const id = this.id();
      const call = ++latest;
      untracked(() =>
        this.api.person(id).then(
          (person) => {
            if (call !== latest) return;
            this.person.set(person ?? null);
            this.missing.set(!person);
          },
          (error: unknown) => {
            console.warn('the person did not load', error);
            if (call === latest) this.missing.set(true);
          },
        ),
      );
    });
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
