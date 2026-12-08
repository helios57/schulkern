import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import {
  ListPeopleResponse,
  PersonKind,
  PersonRow,
  PersonStatus,
  SchoolClass,
  SiteRef,
} from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { ROLE_KEYS } from '../shell/shell';
import { STATUS, STATUS_FILTER, Text, flagKeys, gradeText, value } from './labels';
import { PeopleApi } from './people.api';

/** The rows a page shows first and adds per click (UJ-17.S2). */
export const PAGE = 10;

/** The three groups with their tab, columns and address (?kind=). */
const GROUPS = [
  {
    kind: PersonKind.PERSON_KIND_STUDENT,
    param: 'students',
    label: 'people.group.students',
    c2: 'people.col.class',
    c3: 'people.col.coach',
  },
  {
    kind: PersonKind.PERSON_KIND_GUARDIAN,
    param: 'guardians',
    label: 'people.group.guardians',
    c2: 'people.col.children',
    c3: 'people.col.rights',
  },
  {
    kind: PersonKind.PERSON_KIND_STAFF,
    param: 'staff',
    label: 'people.group.staff',
    c2: 'people.col.roles',
    c3: 'people.col.secondFactor',
  },
] as const satisfies readonly { kind: PersonKind; param: string; label: I18nKey; c2: I18nKey; c3: I18nKey }[];

/** The status filter in the address (?status=invited). */
const STATUS_PARAMS: Readonly<Record<string, PersonStatus>> = {
  active: PersonStatus.PERSON_STATUS_ACTIVE,
  invited: PersonStatus.PERSON_STATUS_INVITED,
  notInvited: PersonStatus.PERSON_STATUS_NOT_INVITED,
  noLogin: PersonStatus.PERSON_STATUS_NO_LOGIN,
  locked: PersonStatus.PERSON_STATUS_LOCKED,
};

/**
 * The people list (board People, UJ-17.S2, S3): students, guardians and staff, sorted by last name,
 * 10 rows and 10 more per click, with search and the class, site (from two sites on) and status filters,
 * which combine. Every
 * row has its status and its source. The list loads again when the people change (live).
 */
@Component({
  selector: 'sk-people-page',
  imports: [RouterLink, Button, Chip, Icon],
  templateUrl: './people.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PeoplePage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);

  protected readonly groups = GROUPS;
  protected readonly statuses = STATUS_FILTER;
  protected readonly status = STATUS;
  protected readonly value = value;

  protected readonly group = signal<(typeof GROUPS)[number]>(GROUPS[0]);
  protected readonly query = signal('');
  protected readonly classId = signal('');
  /** The site of the students' classes (slice 1B.2); offered from two sites on. */
  protected readonly siteId = signal('');
  protected readonly statusFilter = signal<PersonStatus>(PersonStatus.PERSON_STATUS_UNSPECIFIED);
  protected readonly limit = signal(PAGE);

  protected readonly classes = signal<readonly SchoolClass[]>([]);
  protected readonly sites = signal<readonly SiteRef[]>([]);
  protected readonly answer = signal<ListPeopleResponse | null>(null);
  protected readonly failed = signal(false);

  protected readonly students = computed(() => this.group().kind === PersonKind.PERSON_KIND_STUDENT);
  protected readonly filtered = computed(
    () =>
      this.query().trim() !== '' ||
      this.statusFilter() !== PersonStatus.PERSON_STATUS_UNSPECIFIED ||
      (this.students() && (this.classId() !== '' || this.siteId() !== '')),
  );
  protected readonly total = computed(() => {
    const a = this.answer();
    if (!a) return 0;
    const kind = this.group().kind;
    return kind === PersonKind.PERSON_KIND_STUDENT
      ? a.students
      : kind === PersonKind.PERSON_KIND_GUARDIAN
        ? a.guardians
        : a.staff;
  });
  protected readonly countText = computed((): Text => {
    const a = this.answer();
    if (!a) return { key: 'people.list.loading' };
    const hits: Text = {
      key: a.matched === 1 ? 'people.list.hits.one' : 'people.list.hits.other',
      params: { n: a.matched },
    };
    const shown: Text = { key: 'people.list.shown', params: { shown: a.rows.length, total: this.total() } };
    return this.filtered() ? hits : shown;
  });

  constructor() {
    const params = inject(ActivatedRoute).snapshot.queryParamMap;
    const fromAddress = GROUPS.find((g) => g.param === params.get('kind'));
    if (fromAddress) this.group.set(fromAddress);
    this.statusFilter.set(STATUS_PARAMS[params.get('status') ?? ''] ?? PersonStatus.PERSON_STATUS_UNSPECIFIED);

    void this.api.classes().then(
      (answer) => {
        this.classes.set(answer.classes);
        this.sites.set(answer.sites);
      },
      (error: unknown) => console.warn('the classes did not load', error),
    );
    let latest = 0;
    effect(() => {
      this.api.changes();
      const request = {
        kind: this.group().kind,
        query: this.query(),
        classId: this.students() ? this.classId() : '',
        siteId: this.students() ? this.siteId() : '',
        status: this.statusFilter(),
        limit: this.limit(),
      };
      const call = ++latest;
      untracked(() =>
        this.api.list(request).then(
          (answer) => {
            if (call !== latest) return;
            this.answer.set(answer);
            this.failed.set(false);
          },
          (error: unknown) => {
            console.warn('the people list did not load', error);
            if (call === latest) this.failed.set(true);
          },
        ),
      );
    });
  }

  protected pick(group: (typeof GROUPS)[number]): void {
    this.group.set(group);
    this.query.set('');
    this.classId.set('');
    this.siteId.set('');
    this.statusFilter.set(PersonStatus.PERSON_STATUS_UNSPECIFIED);
    this.limit.set(PAGE);
  }

  protected search(value: string): void {
    this.query.set(value);
    this.limit.set(PAGE);
  }

  protected chooseClass(value: string): void {
    this.classId.set(value);
    this.limit.set(PAGE);
  }

  protected chooseSite(value: string): void {
    this.siteId.set(value);
    this.limit.set(PAGE);
  }

  protected chooseStatus(value: string): void {
    this.statusFilter.set(Number(value) as PersonStatus);
    this.limit.set(PAGE);
  }

  protected reset(): void {
    this.query.set('');
    this.classId.set('');
    this.siteId.set('');
    this.statusFilter.set(PersonStatus.PERSON_STATUS_UNSPECIFIED);
    this.limit.set(PAGE);
  }

  protected more(): void {
    this.limit.update((n) => n + PAGE);
  }

  /** The second line under the name. */
  protected sub(row: PersonRow): string {
    if (row.kind === PersonKind.PERSON_KIND_STUDENT) {
      const grade = gradeText(row.grade);
      return this.i18n.t(grade.key, grade.params);
    }
    if (row.kind === PersonKind.PERSON_KIND_STAFF && row.classTeacherOf.length > 0)
      return this.i18n.t('people.staff.classTeacher', { classes: row.classTeacherOf.join(', ') });
    return row.email;
  }

  /** The second column: class, children or roles. */
  protected c2(row: PersonRow): string {
    switch (row.kind) {
      case PersonKind.PERSON_KIND_STUDENT:
        return row.className;
      case PersonKind.PERSON_KIND_GUARDIAN:
        return row.children.map((c) => c.name).join(', ');
      default: {
        const roles = row.roles.map((r) => this.roleLabel(r)).join(', ');
        return row.coachees > 0 ? this.i18n.t('people.staff.rolesCoach', { roles, n: row.coachees }) : roles;
      }
    }
  }

  /** The third column: coach, rights or second factor. */
  protected c3(row: PersonRow): string {
    switch (row.kind) {
      case PersonKind.PERSON_KIND_STUDENT:
        return row.coachName;
      case PersonKind.PERSON_KIND_GUARDIAN: {
        const granted = new Set<I18nKey>();
        for (const child of row.children) for (const key of flagKeys(child.flags).granted) granted.add(key);
        return [...granted].map((key) => this.i18n.t(key)).join(', ');
      }
      default:
        return this.i18n.t(row.secondFactor ? 'people.secondFactor.set' : 'people.secondFactor.missing');
    }
  }

  protected roleLabel(role: Role): string {
    const key = ROLE_KEYS[role];
    return key ? this.i18n.t(key) : '';
  }
}
