import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, Type, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { SyncRun } from '../../../gen/schulkern/core/v1/adapters';
import { AuditEntry, EnrolmentStanding, GetDashboardResponse, PersonKind } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { StaffHandover } from '../../../gen/schulkern/core/v1/staff';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { longDate } from '../format/local-date';
import { I18n, I18nKey } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { deviceChange } from './device-audit';
import { familyChange } from './family-audit';
import { mealChange } from './meal-audit';
import { yearChange, yearChoice } from './year-audit';
import { AuditText, drawn } from './audit-text';
import { dayTime, phases, range, running, share, unconfirmed } from './enrolment-card';
import { Text, zurichDateTime, zurichDay } from './labels';
import { OfficeTodos } from './office-todos';
import { PeopleApi } from './people.api';
import { ownerText } from '../requests/request';
import { ReportSlot } from './report-slot';
import { RosterApi, problemKey } from './roster.api';
import { itemsText } from './exit-items';

/**
 * The office's dashboard (board Dashboard, UJ-17.S1): what needs attention (open invitations, people
 * without an invitation), quick links and, for the school admin, the newest entries of the audit
 * trail, and the rows the newest roster sync did not take over (UJ-17.S13). It loads again when the
 * people change (live), with the addresses the mail server refused (slice 1A.7, UJ-17.S16). A
 * feature's open work joins with its slice.
 */
@Component({
  selector: 'sk-dashboard-page',
  imports: [NgComponentOutlet, RouterLink, Button, Chip, Icon, ReportSlot],
  templateUrl: './dashboard.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DashboardPage {
  protected readonly i18n = inject(I18n);
  private readonly session = inject(SessionStore);
  /** The way to the year reports while the feature learning is on (slice 6B.2; UJ-02.S92). */
  protected readonly yearReports = computed(() => this.session.features().includes('learning'));
  /** The statistics of the coaches (slice 2G.3), with the epochs feature; for the secretary there is no page behind the link. */
  protected readonly reports = computed(
    () => this.session.features().includes('epochs') && this.session.view() === Role.ROLE_SCHOOL_ADMIN,
  );
  private readonly api = inject(PeopleApi);
  private readonly roster = inject(RosterApi);

  protected readonly data = signal<GetDashboardResponse | null>(null);
  protected readonly failed = signal(false);
  /** The newest committed roster sync. */
  protected readonly sync = signal<SyncRun | null>(null);
  /** What nobody took over of somebody who left, for its row. */
  protected handoverItems(h: StaffHandover): string {
    return itemsText(this.i18n, h.open);
  }

  /** When a recovery was opened, for its row. */
  protected readonly openedAt = zurichDateTime;

  /** The school admin writes in the year reports of the children without a coach (slice 6B.7). */
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  /** The row about the import: shown while the newest sync left rows out. */
  protected readonly importIssue = computed(() => {
    const run = this.sync();
    const first = run?.issues[0];
    if (!run || !first) return null;
    return {
      title: this.i18n.t(run.errorCount === 1 ? 'people.dashboard.import.one' : 'people.dashboard.import.other', {
        n: run.errorCount,
      }),
      hint: this.i18n.t(first.line > 0 ? 'people.dashboard.import.hint' : 'people.dashboard.import.hintFile', {
        date: zurichDay(run.appliedAt),
        file: first.file,
        line: first.line,
        problem: this.i18n.t(problemKey(first.code), { column: first.column }),
      }),
    };
  });
  protected readonly today = computed(() => {
    const today = this.session.me()?.today;
    return today ? longDate(today, this.i18n.locale()) : '';
  });
  /** The row about invitations: shown while someone waits for one or has not accepted it. */
  protected readonly invitations = computed(() => {
    const d = this.data();
    if (!d || d.invitationsOpen + d.notInvited === 0) return null;
    return {
      title: {
        key:
          d.invitationsOpen === 1 ? 'people.dashboard.invitationsOpen.one' : 'people.dashboard.invitationsOpen.other',
        params: { n: d.invitationsOpen },
      } satisfies Text,
      hint: {
        key: d.notInvited === 1 ? 'people.dashboard.notInvited.one' : 'people.dashboard.notInvited.other',
        params: { n: d.notInvited },
      } satisfies Text,
    };
  });

  /** The epoch card of a school with the epochs feature (UJ-17.S26); nothing without it. */
  protected readonly epoch = computed(() => {
    const e = this.data()?.enrolment;
    if (!e) return null;
    const locale = this.i18n.locale();
    return {
      over: this.i18n.t('people.dashboard.epoch.over', { n: e.epochNumber, range: range(e.firstDay, e.lastDay) }),
      title: this.i18n.t(PHASE_TITLES[e.phase] ?? PHASE_TITLES[0]),
      until: e.phase === 1 ? this.i18n.t('people.dashboard.epoch.until', { when: closing(e, locale) }) : '',
      phases: phases(e, locale).map((p) => ({ ...p, name: this.i18n.t(p.name) })),
      confirmed: this.i18n.t('people.dashboard.epoch.confirmed', { n: e.confirmed, of: e.students }),
      percent: share(e),
      phaseLabel: this.i18n.t('people.dashboard.epoch.phases', { n: e.epochNumber }),
      running: running(e, this.i18n),
    };
  });
  /** The row about the plans that are not confirmed: while the window is open and until the epoch starts. */
  protected readonly plans = computed(() => {
    const e = this.data()?.enrolment;
    if (!e || (e.phase !== 1 && e.phase !== 2) || unconfirmed(e) === 0) return null;
    const locale = this.i18n.locale();
    const parts = [this.i18n.t('people.dashboard.plans.submitted', { n: e.submitted })];
    if (e.draft > 0) parts.push(this.i18n.t('people.dashboard.plans.draft', { n: e.draft }));
    parts.push(this.i18n.t('people.dashboard.plans.without', { n: e.withoutPlan }));
    const when = closing(e, locale);
    return {
      title: this.i18n.t('people.dashboard.plans.title', { n: unconfirmed(e) }),
      hint: `${parts.join(', ')} · ${this.i18n.t(e.phase === 1 ? 'people.dashboard.plans.closes' : 'people.dashboard.plans.closed', { when })}`,
    };
  });

  /** The row about the open requests to the owners of soft rules (slice 2D.4; UJ-17.S45): every one for the school admin, the secretary's own (slice 6C.1). */
  protected readonly requests = computed(() => {
    const d = this.data();
    if (!d || d.openRequests === 0) return null;
    const oldest = d.oldestRequest;
    return {
      title: this.i18n.t(d.openRequests === 1 ? 'requests.dashboard.one' : 'requests.dashboard.other', {
        n: d.openRequests,
      }),
      hint: oldest
        ? this.i18n.t('requests.dashboard.oldest', {
            owner: ownerText(this.i18n, oldest.ownerRole, oldest.ownerName ? [oldest.ownerName] : []),
          })
        : '',
    };
  });

  /** The open work of the rows that the enabled features add. */
  protected readonly todos = inject(OfficeTodos);
  /** The open requests for other half-days (milestone 5B; UJ-02.S1), a row of the feature schedules: the school admin's only. */
  protected readonly halfDaysRow = signal<Type<unknown> | null>(null);
  /** The to-dos after a revoked health consent (slice 6A.1; UJ-06.E5), a row of the feature health: the school admin's only. */
  protected readonly healthRow = signal<Type<unknown> | null>(null);

  /** The reports and printed lists of the emergency list (slice 9B.16; UJ-06.S81, S84), rows of the feature health: the office's. */
  protected readonly emergencyListRow = signal<Type<unknown> | null>(null);

  /** The undeliverable addresses (UJ-17.S16); 0 hides the row. */
  protected readonly undeliverable = computed(() => this.data()?.undeliverable ?? 0);

  constructor() {
    effect(() => {
      const mine = this.session.view() === Role.ROLE_SCHOOL_ADMIN && this.session.features().includes('schedules');
      if (!mine) this.halfDaysRow.set(null);
      else if (!untracked(this.halfDaysRow)) {
        void import('../../features/schedules/open-requests.row').then((m) =>
          this.halfDaysRow.set(m.OpenScheduleRequests),
        );
      }
    });
    effect(() => {
      const mine = this.session.view() === Role.ROLE_SCHOOL_ADMIN && this.session.features().includes('health');
      if (!mine) this.healthRow.set(null);
      else if (!untracked(this.healthRow)) {
        void import('../../features/health/open-flags.row').then((m) => this.healthRow.set(m.OpenSafetyFlags));
      }
    });
    effect(() => {
      if (!this.session.features().includes('health')) this.emergencyListRow.set(null);
      else if (!untracked(this.emergencyListRow)) {
        void import('../../features/health/list-tasks.row').then((m) =>
          this.emergencyListRow.set(m.EmergencyListTasks),
        );
      }
    });
    let latest = 0;
    effect(() => {
      this.api.changes();
      const call = ++latest;
      this.roster.latest().then(
        (run) => {
          if (call === latest) this.sync.set(run ?? null);
        },
        (error: unknown) => console.warn('the newest roster sync did not load', error),
      );
      this.api.dashboard().then(
        (d) => {
          if (call === latest) this.data.set(d);
        },
        (error: unknown) => {
          console.warn('the dashboard did not load', error);
          if (call === latest) this.failed.set(true);
        },
      );
    });
  }

  private readonly text = new AuditText(this.i18n);

  /** What an audit entry says, in the reader's language. */
  protected what(entry: AuditEntry): string {
    const name = this.text.named(entry.subjectName);
    const child = this.text.named(entry.relatedName);
    const field = this.text.field(entry);
    switch (entry.action) {
      case 'GUARDIAN_LINKED':
        return this.i18n.t('people.audit.guardianLinked', { name, child, rights: this.text.rights(entry.after) });
      case 'GUARDIAN_FLAGS_CHANGED':
        return this.i18n.t('people.audit.flagsChanged', { name, child, rights: this.text.rights(entry.after) });
      case 'GUARDIAN_UNLINKED':
        return this.i18n.t('people.audit.unlinked', { name, child });
      case 'FIELD_CORRECTED':
        return this.i18n.t('people.audit.fieldCorrected', {
          name,
          field,
          before: this.text.shown(entry.field, entry.before),
          after: this.text.shown(entry.field, entry.after),
        });
      case 'CORRECTION_REMOVED':
        return this.i18n.t('people.audit.correctionRemoved', { name, field });
      case 'PERSON_UPDATED':
        return this.i18n.t('people.audit.personUpdated', { name, field });
      case 'ACCOUNT_LOCKED':
        return this.i18n.t('people.audit.locked', { name });
      case 'ACCOUNT_UNLOCKED':
        return this.i18n.t('people.audit.unlocked', { name });
      case 'ADMIN_RECOVERED':
        return this.i18n.t('people.audit.recovered', { name });
      case 'RECOVERY_OPENED':
        return this.i18n.t('people.audit.recoveryOpened', { name });
      case 'RECOVERY_APPROVED':
        return this.i18n.t('people.audit.recoveryApproved', { name, opener: entry.before });
      case 'RECOVERY_DECLINED':
        return this.i18n.t('people.audit.recoveryDeclined', { name });
      case 'RECOVERY_WITHDRAWN':
        return this.i18n.t('people.audit.recoveryWithdrawn', { name });
      case 'EXIT_PLANNED':
        return this.i18n.t('people.audit.exitPlanned', { name });
      case 'EXIT_LIFTED':
        return this.i18n.t('people.audit.exitLifted', { name });
      case 'EXIT_DONE':
        return this.i18n.t('people.audit.exitDone', { name, successor: entry.before });
      case 'RECOVERY_ENDED':
        return this.i18n.t('people.audit.recoveryEnded', { name });
      case 'INVITATION_SENT':
        return this.i18n.t('people.audit.invited', { name });
      case 'COACH_CHANGED':
        return this.i18n.t('people.audit.coachChanged', { name, before: entry.before, after: entry.after });
      case 'STUDENT_LEVEL_SET':
        return this.i18n.t('people.audit.level', { name, before: entry.before, after: entry.after });
      case 'STUDENT_ENTERS':
        return this.i18n.t('people.audit.enters', { name, day: entry.after });
      case 'STUDENT_GRID_UNLOCKED':
        return this.i18n.t('people.audit.gridUnlocked', { name, grid: entry.after });
      case 'STUDENT_GRID_UNLOCK_REMOVED':
        return this.i18n.t('people.audit.gridUnlockRemoved', { name, grid: entry.before });
      case 'EMAIL_CORRECTED':
        return this.i18n.t('people.audit.emailCorrected', { name, before: entry.before, after: entry.after });
      case 'ROLES_CHANGED':
        return this.i18n.t('people.audit.rolesChanged', {
          name,
          before: this.text.roleNames(entry.before),
          after: this.text.roleNames(entry.after),
        });
      case 'SETTINGS_CHANGED':
        return this.text.settings(entry);
      case 'STATISTICS_CHANGED':
        return this.i18n.t('people.audit.statistics', { name, fields: this.text.statistics(entry.after) });
      case 'CONTACT_CHANGED':
        return this.i18n.t('people.audit.contact', { name, after: this.text.contact(entry.after) });
      case 'CLASS_LIST_EXPORTED':
        return this.i18n.t('people.audit.classList', { filter: this.text.classList(entry.after) });
      case 'PHONE_LIST_EXPORTED':
      case 'CLASS_LIST_PRINTED':
        return this.text.listExport(entry.after);
      case 'CONTACT_ROLE_SET':
        return this.text.contactRole(entry);
      case 'ENROLMENTS_EXPORTED':
        return this.i18n.t('people.audit.enrolmentsExported', this.text.enrolmentsExport(entry.after));
      case 'REPORT_EXPORTED':
        return `${name}: ${this.text.change(entry)}`;
      case 'OFFERING_RELEASED':
        return this.i18n.t('people.trail.change.offeringReleased', { module: entry.after });
      case 'OFFERING_CANCELLED':
        return this.i18n.t('people.trail.change.offeringCancelled', { module: entry.after });
      case 'OFFERING_CHANGED':
        return this.text.change(entry);
      case 'MODULE_DELETED':
        return this.i18n.t('people.trail.change.moduleDeleted', { module: entry.after });
      case 'MODULE_NOT_COUNTED':
      case 'MODULE_COUNTED':
        return this.text.change(entry);
      case 'MODULE_ARCHIVED':
        return this.i18n.t('people.trail.change.moduleArchived', { module: entry.after });
      case 'MODULE_RESTORED':
        return this.i18n.t('people.trail.change.moduleRestored', { module: entry.after });
      case 'DRAW_RUN':
        return this.i18n.t('people.trail.change.drawRun', drawn(entry.after));
      case 'ENROLLED_OVER_MAXIMUM':
        return this.i18n.t('people.trail.change.enrolledOverMaximum', { offering: entry.after });
      case 'ENROLLED_ON_BEHALF':
        return this.i18n.t(
          entry.before.startsWith('REJECTED')
            ? 'people.trail.change.enrolledOnBehalfRejected'
            : 'people.trail.change.enrolledOnBehalf',
          { offering: entry.after },
        );
      case 'REMOVED_ON_BEHALF':
        return this.i18n.t('people.trail.change.removedOnBehalf', { offering: entry.before });
      case 'SUBMITTED_ON_BEHALF':
        return this.i18n.t('people.trail.change.submittedOnBehalf', { epoch: entry.after });
      case 'ENROLMENT_ACCEPTED':
        return this.i18n.t('people.trail.change.enrolmentAccepted', { offering: entry.after });
      case 'ENROLMENT_REJECTED':
        return this.i18n.t('people.trail.change.enrolmentRejected', { offering: entry.after });
      case 'OVERRIDE_DECLINED':
        return this.i18n.t('people.trail.change.overrideDeclined', { offering: entry.after });
      case 'SCHEDULE_CHANGED':
        return this.i18n.t('people.audit.schedule', { name, change: this.text.schedule(entry) });
      case 'REGISTERED_LATE':
        return this.i18n.t(
          entry.after === 'registered' ? 'people.trail.change.registeredLate' : 'people.trail.change.signedOffLate',
          { event: entry.field },
        );
      case 'COACHING_CHANGED':
        if (!entry.before) return this.i18n.t('people.trail.change.coachingNew', { after: entry.after });
        if (!entry.after) return this.i18n.t('people.trail.change.coachingRemoved', { before: entry.before });
        return this.i18n.t('people.trail.change.coachingChanged', { before: entry.before, after: entry.after });
      case 'ENROLMENT_MOVED':
        return this.i18n.t('people.trail.change.enrolmentMoved', { before: entry.before, after: entry.after });
      case 'PLAN_CONFIRMED_OVERRIDE':
        return this.i18n.t('people.trail.change.planConfirmedOverride', {
          total: this.text.decimal(entry.before),
          min: this.text.decimal(entry.after),
        });
      case 'COMPLETION_RECORDED_LATE':
        return this.i18n.t('people.trail.change.completionLate', { offering: entry.after });
    }
    if (entry.action === 'PERSON_CREATED') {
      const key =
        entry.subjectKind === PersonKind.PERSON_KIND_STAFF
          ? 'people.audit.staffCreated'
          : entry.subjectKind === PersonKind.PERSON_KIND_GUARDIAN
            ? 'people.audit.guardianCreated'
            : 'people.audit.studentCreated';
      return this.i18n.t(key, { name });
    }
    const family = familyChange(this.i18n, entry);
    if (family) return `${entry.subjectName}: ${family}`;
    if (entry.action === 'YEAR_STUDENT_SET')
      return this.i18n.t('people.audit.year.student', { name, after: yearChoice(this.i18n, entry.after) });
    const year = yearChange(this.i18n, entry);
    if (year) return this.i18n.t('people.audit.year', { after: year });
    return mealChange(this.i18n, entry) ?? deviceChange(this.i18n, entry) ?? entry.action;
  }

  protected when(entry: AuditEntry): string {
    return this.text.when(entry);
  }
}

/**
 * The card's heading by phase: 0 the window is still to come, 1 open, 2 closed before the epoch starts; 3 and 4
 * (running, closing week) only when no later epoch is left to plan.
 */
const PHASE_TITLES: readonly I18nKey[] = [
  'people.dashboard.epoch.title.0',
  'people.dashboard.epoch.title.1',
  'people.dashboard.epoch.title.2',
  'people.dashboard.epoch.title.3',
  'people.dashboard.epoch.title.4',
];

/** "Fr, 09.10., 18:00": when the enrolment window of the card's epoch closes. */
function closing(e: EnrolmentStanding, locale: string): string {
  return dayTime(e.enrolmentLastDay, e.enrolmentClosesAt, locale);
}
