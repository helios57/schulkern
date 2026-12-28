import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { DOCUMENT } from '@angular/common';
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
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { Button } from '../../ui/button';
import { Card } from '../../ui/card';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { PeopleTabs } from '../lists/people-tabs';
import { I18n, I18nKey } from '../i18n/i18n';
import { WayBack } from '../way-back';
import { ROLE_KEYS } from '../shell/shell';
import { STATUS, STATUS_FILTER, Text, flagKeys, gradeText, value } from './labels';
import { PeopleApi } from './people.api';
import { classListCsv } from './class-list';
import { slug } from './contact';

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
  undeliverable: PersonStatus.PERSON_STATUS_UNDELIVERABLE,
  left: PersonStatus.PERSON_STATUS_LEFT,
};

/**
 * The people list (board People, UJ-17.S2, S3): students, guardians and staff, sorted by last name,
 * 10 rows and 10 more per click, with search and the class, site (from two sites on) and status filters,
 * which combine. Every
 * row has its status and its source. The list loads again when the people change (live).
 */
@Component({
  selector: 'sk-people-page',
  imports: [Button, Card, Chip, Icon, PeopleSearch, PeopleTabs, RouterLink],
  templateUrl: './people.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PeoplePage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);
  private readonly document = inject(DOCUMENT);

  protected readonly groups = GROUPS;
  /** The statuses of the filter; *Ausgetreten* lists the former staff (UJ-11.S49). */
  protected readonly statuses = computed(() =>
    this.group().kind === PersonKind.PERSON_KIND_STAFF
      ? [...STATUS_FILTER, PersonStatus.PERSON_STATUS_LEFT]
      : STATUS_FILTER,
  );
  protected readonly status = STATUS;
  protected readonly value = value;
  protected readonly search = new ListSearch();

  protected readonly group = signal<(typeof GROUPS)[number]>(GROUPS[0]);
  protected readonly staffKind = PersonKind.PERSON_KIND_STAFF;
  protected readonly classId = signal('');
  /** The site of the students' classes (slice 1B.2); offered from two sites on. */
  protected readonly siteId = signal('');
  protected readonly statusFilter = signal<PersonStatus>(PersonStatus.PERSON_STATUS_UNSPECIFIED);
  protected readonly limit = signal(PAGE);

  /** The chosen rows by ID, with the status they had when chosen; kept while the list reloads. */
  protected readonly picked = signal<ReadonlyMap<string, PersonStatus>>(new Map());
  protected readonly inviting = signal(false);
  /** The toast after a send ("1 Einladung gesendet"); empty when none. */
  protected readonly sent = signal('');
  protected readonly inviteFailed = signal(false);

  /** Liste exportieren (UJ-17.S60) is running, or failed. */
  protected readonly exporting = signal(false);
  protected readonly exportFailed = signal(false);

  protected readonly classes = signal<readonly SchoolClass[]>([]);
  protected readonly sites = signal<readonly SiteRef[]>([]);
  protected readonly answer = signal<ListPeopleResponse | null>(null);
  protected readonly failed = signal(false);

  protected readonly students = computed(() => this.group().kind === PersonKind.PERSON_KIND_STUDENT);
  /** A choice beside the search narrows the list. */
  protected readonly chosen = computed(
    () =>
      this.statusFilter() !== PersonStatus.PERSON_STATUS_UNSPECIFIED ||
      (this.students() && (this.classId() !== '' || this.siteId() !== '')),
  );
  protected readonly filtered = computed(() => this.search.on() || this.chosen());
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

  /** How many chosen people can be invited: not yet invited, or invited and sent again. */
  protected readonly invitable = computed(
    () =>
      [...this.picked().values()].filter(
        (s) => s === PersonStatus.PERSON_STATUS_INVITED || s === PersonStatus.PERSON_STATUS_NOT_INVITED,
      ).length,
  );
  protected readonly allPicked = computed(() => {
    const rows = this.answer()?.rows ?? [];
    return rows.length > 0 && rows.every((r) => this.picked().has(r.id));
  });
  /** What the send does with the chosen people, by status. */
  protected readonly selectionHint = computed(() => {
    const statuses = [...this.picked().values()];
    const n = (s: PersonStatus) => statuses.filter((x) => x === s).length;
    const parts: string[] = [];
    const invite = this.invitable();
    if (invite > 0)
      parts.push(this.i18n.t(invite === 1 ? 'people.invite.hint.one' : 'people.invite.hint.other', { n: invite }));
    const active = n(PersonStatus.PERSON_STATUS_ACTIVE);
    if (active > 0) parts.push(this.i18n.t('people.invite.hint.active', { n: active }));
    const noLogin = n(PersonStatus.PERSON_STATUS_NO_LOGIN);
    if (noLogin > 0) parts.push(this.i18n.t('people.invite.hint.noLogin', { n: noLogin }));
    const locked = n(PersonStatus.PERSON_STATUS_LOCKED);
    if (locked > 0) parts.push(this.i18n.t('people.invite.hint.locked', { n: locked }));
    const undeliverable = n(PersonStatus.PERSON_STATUS_UNDELIVERABLE);
    if (undeliverable > 0) parts.push(this.i18n.t('people.invite.hint.undeliverable', { n: undeliverable }));
    return parts.join(' ');
  });

  constructor() {
    const params = inject(ActivatedRoute).snapshot.queryParamMap;
    const fromAddress = GROUPS.find((g) => g.param === params.get('kind'));
    if (fromAddress) this.group.set(fromAddress);
    this.statusFilter.set(STATUS_PARAMS[params.get('status') ?? ''] ?? PersonStatus.PERSON_STATUS_UNSPECIFIED);
    const wayBack = inject(WayBack);
    wayBack.keep('people.group', this.group);
    wayBack.keep('people.class', this.classId);
    wayBack.keep('people.site', this.siteId);
    wayBack.keep('people.status', this.statusFilter);
    wayBack.keep('people.limit', this.limit);

    void this.api.classes().then(
      (answer) => {
        this.classes.set(answer.classes);
        this.sites.set(answer.sites);
      },
      (error: unknown) => console.warn('the classes did not load', error),
    );
    // Another search begins with the first rows again.
    effect(() => {
      if (this.search.text()) untracked(() => this.limit.set(PAGE));
    });
    let latest = 0;
    effect(() => {
      this.api.changes();
      const request = {
        kind: this.group().kind,
        query: this.search.text(),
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

  protected toggle(row: PersonRow): void {
    const next = new Map(this.picked());
    if (next.has(row.id)) next.delete(row.id);
    else next.set(row.id, row.status);
    this.picked.set(next);
    this.sent.set('');
  }

  protected pickAll(): void {
    const rows = this.answer()?.rows ?? [];
    const next = new Map(this.picked());
    if (this.allPicked()) for (const r of rows) next.delete(r.id);
    else for (const r of rows) next.set(r.id, r.status);
    this.picked.set(next);
    this.sent.set('');
  }

  protected clearPicked(): void {
    this.picked.set(new Map());
    this.sent.set('');
  }

  /** Einladung senden: the chosen people who can be invited get their link; the selection empties. */
  protected async invite(): Promise<void> {
    if (this.inviting()) return;
    const ids = [...this.picked()]
      .filter(([, s]) => s === PersonStatus.PERSON_STATUS_INVITED || s === PersonStatus.PERSON_STATUS_NOT_INVITED)
      .map(([id]) => id);
    this.inviting.set(true);
    this.inviteFailed.set(false);
    try {
      const answer = await this.api.invite(ids);
      const parts = [
        this.i18n.t(answer.sent === 1 ? 'people.invite.sent.one' : 'people.invite.sent.other', { n: answer.sent }),
      ];
      if (answer.skipped.length > 0) parts.push(this.i18n.t('people.invite.skipped', { n: answer.skipped.length }));
      this.picked.set(new Map());
      this.sent.set(parts.join(' · '));
    } catch (error) {
      console.warn('the invitations were not sent', error);
      this.inviteFailed.set(true);
    } finally {
      this.inviting.set(false);
    }
  }

  /**
   * Liste exportieren: the class list of the students the filters select, as
   * klassenliste-<class>.csv; the server audits the export with the filter and the number of rows.
   */
  protected async exportList(): Promise<void> {
    if (this.exporting()) return;
    this.exporting.set(true);
    this.exportFailed.set(false);
    try {
      const answer = await this.api.exportClassList({
        query: this.search.text(),
        classId: this.classId(),
        status: this.statusFilter(),
        siteId: this.siteId(),
      });
      const className = this.classes().find((c) => c.id === this.classId())?.name ?? '';
      const base = this.i18n.t('people.export.file');
      const name = `${className ? `${base}-${slug(className)}` : base}.csv`;
      const url = URL.createObjectURL(
        new Blob([classListCsv(this.i18n, answer.rows)], { type: 'text/csv;charset=utf-8' }),
      );
      const link = this.document.createElement('a');
      link.href = url;
      link.download = name;
      link.click();
      URL.revokeObjectURL(url);
    } catch (error) {
      console.warn('the class list was not exported', error);
      this.exportFailed.set(true);
    } finally {
      this.exporting.set(false);
    }
  }

  protected pick(group: (typeof GROUPS)[number]): void {
    this.picked.set(new Map());
    this.sent.set('');
    this.group.set(group);
    // The word stays: whoever looks for a family goes from the children to the parents with the same name.
    this.classId.set('');
    this.siteId.set('');
    this.statusFilter.set(PersonStatus.PERSON_STATUS_UNSPECIFIED);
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
    this.search.text.set('');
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
