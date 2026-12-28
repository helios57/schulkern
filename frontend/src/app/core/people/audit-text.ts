import { AuditEntry, PersonKind, personStatusFromJSON } from '../../../gen/schulkern/core/v1/people';
import { roleFromJSON } from '../../../gen/schulkern/core/v1/session';
import { I18n, I18nKey } from '../i18n/i18n';
import { ROLE_KEYS } from '../shell/shell';
import { CURRICULA, PHONE_KINDS, SEXES, countryName, formatPhone, languageName } from './contact';
import { daysText } from '../requests/request';
import { PALETTE_NAMES } from '../settings/palette';
import { DAY_SHORT } from '../settings/time-windows';
import { FIELD_KEYS, STATUS, flagKeys, gradeLabel, gradeNames, numericDate, zurichDateTime } from './labels';
import { deputyDays } from './deputy-days';
import { dateChange } from './date-audit';
import { deviceChange } from './device-audit';
import { emergencyListChange } from './emergency-list-audit';
import { letterChange } from './letter-audit';
import { loginServiceChange } from './login-audit';
import { familyChange, linkExtras } from './family-audit';
import { mealChange } from './meal-audit';
import { yearChange, yearSetting } from './year-audit';

/** The fields of a student's statistics as the audit row names them (slice 1A.10). */
const STAT_FIELDS: Readonly<Record<string, I18nKey>> = {
  sex: 'people.stats.sex',
  nationality: 'people.stats.nationality',
  first_language: 'people.stats.firstLanguage',
  ahv_number: 'people.stats.ahv',
  curriculum_status: 'people.stats.curriculum',
};

/** The sections of the school settings as an audit entry names them (slices 1B.1, 1B.2). */
const SETTINGS_SECTIONS: Readonly<Record<string, I18nKey>> = {
  school: 'people.audit.settings.school',
  calendar: 'people.audit.settings.calendar',
  sign_in: 'people.audit.settings.sign_in',
  // Slice 5A.1: the school theme with its logo.
  theme: 'people.audit.settings.theme',
  // Slice 5A.3: the offered languages.
  languages: 'people.audit.settings.languages',
  noon: 'people.audit.settings.noon',
  // Slice 7B.1: noon and the midday around it.
  day_parts: 'people.audit.settings.day_parts',
  // Slice 7B.8: the kinds of visits and the time of their reminder.
  visits: 'people.audit.settings.visits',
  // Slice 6C.0: the lines of the bus, the groups of the care, the prepared broadcasts.
  bus_route: 'people.audit.settings.bus_route',
  care_offer: 'people.audit.settings.care_offer',
  broadcast_template: 'people.audit.settings.broadcast_template',
  // Slice 7B.5: who is told of a child missing after an alarm.
  missing_child: 'people.audit.settings.missing_child',
  roll_call: 'people.audit.settings.roll_call',
  // Slice 9B.2: the rights proposed for a guardian added by hand.
  new_guardian_flags: 'people.audit.settings.new_guardian_flags',
  time_windows: 'people.audit.settings.time_windows',
  // Slice 2A.1: the workload bands, and an epoch of the year (feature epochs).
  workload_bands: 'people.audit.settings.workload_bands',
  // Slice 2D.25: the workload bands of one level.
  level_workload_bands: 'people.audit.settings.level_workload_bands',
  // Slice 1D.16: the levels and the own grade labels.
  levels: 'people.audit.settings.levels',
  // Slice 3A.2: the lunch settings (feature meals).
  meals: 'people.audit.settings.meals',
  grade_labels: 'people.audit.settings.grade_labels',
  epoch: 'people.audit.settings.epoch',
  // Slice 8A.1: the settings of the communication (feature comm).
  comm: 'people.audit.settings.comm',
  // Slice 8A.3: a teacher's own quiet hours.
  quiet_hours: 'people.audit.settings.quiet_hours',
  // Slice 8A.4: a teacher's absence with her delegate, and what a family reads then.
  out_of_office: 'people.audit.settings.out_of_office',
  auto_replies: 'people.audit.settings.auto_replies',
};

/** The parts of a template of the year report as the audit trail names them (slice 6B.2). */
const YEAR_REPORT_PARTS: Readonly<Record<string, I18nKey>> = {
  created: 'people.audit.yearReport.created',
  title: 'people.audit.yearReport.title',
  guide: 'people.audit.yearReport.guide',
  enclosure: 'people.audit.yearReport.enclosure',
  section: 'people.audit.yearReport.section',
  block: 'people.audit.yearReport.block',
  sentence: 'people.audit.yearReport.sentence',
  order: 'people.audit.yearReport.order',
  team: 'people.audit.yearReport.team',
  visible_from: 'people.audit.yearReport.visibleFrom',
};

/** What goes with the reports of a template (slice 9B.52). */
const YEAR_REPORT_ENCLOSED: Readonly<Record<string, I18nKey>> = {
  false: 'people.audit.reminders.none',
  true: 'people.audit.yearReport.enclosure.overview',
  year: 'people.audit.yearReport.enclosure.year',
};

/** The lists of the settings (slice 1B.2): an entry added, renamed or removed. */
const LIST_ENTRIES: Readonly<Record<string, { added: I18nKey; renamed: I18nKey; removed: I18nKey }>> = {
  room: {
    added: 'people.audit.room.added',
    renamed: 'people.audit.room.renamed',
    removed: 'people.audit.room.removed',
  },
  subject: {
    added: 'people.audit.subject.added',
    renamed: 'people.audit.subject.renamed',
    removed: 'people.audit.subject.removed',
  },
  contact_role: {
    added: 'people.audit.role.added',
    renamed: 'people.audit.role.renamed',
    removed: 'people.audit.role.removed',
  },
  site: {
    added: 'people.audit.site.added',
    renamed: 'people.audit.site.renamed',
    removed: 'people.audit.site.removed',
  },
};

/** A class or a room moved to another site: its name and the site before or after. */
const MOVED: Readonly<Record<string, I18nKey>> = {
  class_site: 'people.audit.classSite',
  room_site: 'people.audit.roomSite',
  site_travel: 'people.audit.siteTravel',
};

/** The school's API access as the trail stores it (slice 1D.20). */
const API_ACCESS: Readonly<Record<string, I18nKey>> = {
  off: 'people.audit.apiAccess.off',
  staff: 'people.audit.apiAccess.staff',
  all: 'people.audit.apiAccess.all',
};

/** The name of each action of the trail (the chip of the Aktion column). */
const ACTIONS: Readonly<Record<string, I18nKey>> = {
  PERSON_CREATED: 'people.trail.action.PERSON_CREATED',
  PERSON_UPDATED: 'people.trail.action.PERSON_UPDATED',
  FIELD_CORRECTED: 'people.trail.action.FIELD_CORRECTED',
  CORRECTION_REMOVED: 'people.trail.action.CORRECTION_REMOVED',
  GUARDIAN_LINKED: 'people.trail.action.GUARDIAN_LINKED',
  GUARDIAN_FLAGS_CHANGED: 'people.trail.action.GUARDIAN_FLAGS_CHANGED',
  GUARDIAN_UNLINKED: 'people.trail.action.GUARDIAN_UNLINKED',
  PICKUP_RESTRICTION_RECORDED: 'people.trail.action.PICKUP_RESTRICTION',
  PICKUP_RESTRICTION_CHANGED: 'people.trail.action.PICKUP_RESTRICTION',
  PICKUP_RESTRICTION_ENDED: 'people.trail.action.PICKUP_RESTRICTION',
  FAMILY_CHECK_DONE: 'people.trail.action.FAMILY_CHECK_DONE',
  ACCOUNT_LOCKED: 'people.trail.action.ACCOUNT_LOCKED',
  ACCOUNT_UNLOCKED: 'people.trail.action.ACCOUNT_UNLOCKED',
  ADMIN_RECOVERED: 'people.trail.action.ADMIN_RECOVERED',
  RECOVERY_OPENED: 'people.trail.action.RECOVERY_OPENED',
  RECOVERY_APPROVED: 'people.trail.action.RECOVERY_APPROVED',
  RECOVERY_DECLINED: 'people.trail.action.RECOVERY_DECLINED',
  RECOVERY_WITHDRAWN: 'people.trail.action.RECOVERY_WITHDRAWN',
  RECOVERY_ENDED: 'people.trail.action.RECOVERY_ENDED',
  EXIT_PLANNED: 'people.trail.action.EXIT_PLANNED',
  EXIT_LIFTED: 'people.trail.action.EXIT_LIFTED',
  EXIT_DONE: 'people.trail.action.EXIT_DONE',
  INVITATION_SENT: 'people.trail.action.INVITATION_SENT',
  ROLES_CHANGED: 'people.trail.action.ROLES_CHANGED',
  COACH_CHANGED: 'people.trail.action.COACH_CHANGED',
  STUDENT_LEVEL_SET: 'people.trail.action.STUDENT_LEVEL_SET',
  STUDENT_ENTERS: 'people.trail.action.STUDENT_ENTERS',
  YEAR_STUDENT_SET: 'people.trail.action.YEAR_STUDENT_SET',
  YEAR_GROUP_MOVED: 'people.trail.action.YEAR_GROUP_MOVED',
  YEAR_CLASS_SET: 'people.trail.action.YEAR_CLASS_SET',
  YEAR_RESET: 'people.trail.action.YEAR_RESET',
  STUDENT_GRID_UNLOCKED: 'people.trail.action.STUDENT_GRID_UNLOCKED',
  STUDENT_GRID_UNLOCK_REMOVED: 'people.trail.action.STUDENT_GRID_UNLOCK_REMOVED',
  COACH_DEPUTY_SET: 'people.trail.action.COACH_DEPUTY_SET',
  BUS_RIDES_SET: 'people.trail.action.BUS_RIDES_SET',
  ABSENCE_CONFIRMED: 'people.trail.action.ABSENCE_CONFIRMED',
  ABSENCE_CHANGED: 'people.trail.action.ABSENCE_CHANGED',
  SETTINGS_CHANGED: 'people.trail.action.SETTINGS_CHANGED',
  // Slice 1D.20: a command made with a personal API key whose service wrote no row of its own.
  API_CALL: 'people.trail.action.API_CALL',
  STATISTICS_CHANGED: 'people.trail.action.STATISTICS_CHANGED',
  CONTACT_CHANGED: 'people.trail.action.CONTACT_CHANGED',
  CLASS_LIST_EXPORTED: 'people.trail.action.CLASS_LIST_EXPORTED',
  // Slice 9B.5: the telephone list and what a guardian is to a child.
  PHONE_LIST_EXPORTED: 'people.trail.action.PHONE_LIST_EXPORTED',
  LUNCH_WEEK_PRINTED: 'people.trail.action.LUNCH_WEEK_PRINTED',
  ATTENDANCE_WEEK_PRINTED: 'people.trail.action.ATTENDANCE_WEEK_PRINTED',
  CLASS_LIST_PRINTED: 'people.trail.action.CLASS_LIST_PRINTED',
  // Slice 9B.7: the coach list and the role coach.
  EMERGENCY_LIST_PRINTED: 'people.trail.action.EMERGENCY_LIST_PRINTED',
  EMERGENCY_LIST_SETTINGS_CHANGED: 'people.trail.action.EMERGENCY_LIST_SETTINGS_CHANGED',
  DIAGNOSES_PRINTED: 'people.trail.action.DIAGNOSES_PRINTED',
  FAMILY_FORM_CHANGED: 'people.trail.action.FAMILY_FORM_CHANGED',
  FAMILY_FORM_ANSWER_TAKEN: 'people.trail.action.FAMILY_FORM_ANSWER_TAKEN',
  PERMISSION_ANSWER_TAKEN: 'people.trail.action.PERMISSION_ANSWER_TAKEN',
  FAMILY_FORM_ENTERED: 'people.trail.action.FAMILY_FORM_ENTERED',
  DIAGNOSIS_SETTINGS_CHANGED: 'people.trail.action.DIAGNOSIS_SETTINGS_CHANGED',
  DOCUMENT_KIND_CHANGED: 'people.trail.action.DOCUMENT_KIND_CHANGED',
  STAFF_DOCUMENTS: 'people.trail.action.STAFF_DOCUMENTS',
  CHILD_LIST_SEEN: 'people.trail.action.CHILD_LIST_SEEN',
  CHILD_LIST_TEMPLATE: 'people.trail.action.CHILD_LIST_TEMPLATE',
  COACH_LIST_PRINTED: 'people.trail.action.COACH_LIST_PRINTED',
  NUMBER_LIST_PRINTED: 'people.trail.action.NUMBER_LIST_PRINTED',
  COACH_ROLE_SET: 'people.trail.action.COACH_ROLE_SET',
  CONTACT_ROLE_SET: 'people.trail.action.CONTACT_ROLE_SET',
  ENROLMENTS_EXPORTED: 'people.trail.action.ENROLMENTS_EXPORTED',
  // Slice 5A.4: the calendar of another person.
  CALENDAR_EXPORTED: 'people.trail.action.CALENDAR_EXPORTED',
  CALENDAR_LINK_CREATED: 'people.trail.action.CALENDAR_LINK_CREATED',
  CALENDAR_LINK_RENEWED: 'people.trail.action.CALENDAR_LINK_RENEWED',
  REPORT_EXPORTED: 'people.trail.action.REPORT_EXPORTED',
  // Slice 6B.3: the year report of a student as a version, and a correction of it.
  YEAR_REPORT_FINISHED: 'people.trail.action.YEAR_REPORT_FINISHED',
  YEAR_REPORT_CORRECTION: 'people.trail.action.YEAR_REPORT_CORRECTION',
  YEAR_REPORT_WITHDRAWN: 'people.trail.action.YEAR_REPORT_WITHDRAWN',
  OFFERING_RELEASED: 'people.trail.action.OFFERING_RELEASED',
  OFFERING_CANCELLED: 'people.trail.action.OFFERING_CANCELLED',
  OFFERING_CHANGED: 'people.trail.action.OFFERING_CHANGED',
  MODULE_DELETED: 'people.trail.action.MODULE_DELETED',
  MODULE_ARCHIVED: 'people.trail.action.MODULE_ARCHIVED',
  MODULE_NOT_COUNTED: 'people.trail.action.MODULE_NOT_COUNTED',
  MODULE_COUNTED: 'people.trail.action.MODULE_COUNTED',
  MODULE_RESTORED: 'people.trail.action.MODULE_RESTORED',
  DRAW_RUN: 'people.trail.action.DRAW_RUN',
  ENROLLED_OVER_MAXIMUM: 'people.trail.action.ENROLLED_OVER_MAXIMUM',
  ENROLLED_ON_BEHALF: 'people.trail.action.ENROLLED_ON_BEHALF',
  REMOVED_ON_BEHALF: 'people.trail.action.REMOVED_ON_BEHALF',
  SUBMITTED_ON_BEHALF: 'people.trail.action.SUBMITTED_ON_BEHALF',
  ENROLMENT_ACCEPTED: 'people.trail.action.ENROLMENT_ACCEPTED',
  ENROLMENT_REJECTED: 'people.trail.action.ENROLMENT_REJECTED',
  ENROLMENT_MOVED: 'people.trail.action.ENROLMENT_MOVED',
  OVERRIDE_DECLINED: 'people.trail.action.OVERRIDE_DECLINED',
  REGISTERED_LATE: 'people.trail.action.REGISTERED_LATE',
  CONSENT_CHANGED: 'people.trail.action.CONSENT_CHANGED',
  PLAN_CONFIRMED_OVERRIDE: 'people.trail.action.PLAN_CONFIRMED_OVERRIDE',
  COMPLETION_RECORDED_LATE: 'people.trail.action.COMPLETION_RECORDED_LATE',
  COACHING_CHANGED: 'people.trail.action.COACHING_CHANGED',
  SCHEDULE_CHANGED: 'people.trail.action.SCHEDULE_CHANGED',
  // The lunch (slice 3A.1).
  LETTER_CHANGED: 'people.trail.action.LETTER_CHANGED',
  LETTER_SETTINGS_CHANGED: 'people.trail.action.LETTER_SETTINGS_CHANGED',
  TRIAL_CHILD_CHANGED: 'people.trail.action.TRIAL_CHILD_CHANGED',
  COMMUNES_CHANGED: 'people.trail.action.COMMUNES_CHANGED',
  LOGIN_SERVICE_CHANGED: 'people.trail.action.LOGIN_SERVICE_CHANGED',
  SCHOOL_DATE_CHANGED: 'people.trail.action.SCHOOL_DATE_CHANGED',
  YEAR_PART_CHANGED: 'people.trail.action.YEAR_PART_CHANGED',
  STAFF_PLACES_CHANGED: 'people.trail.action.STAFF_PLACES_CHANGED',
  DEVICE_PAIRED: 'people.trail.action.DEVICE_PAIRED',
  DEVICE_REVOKED: 'people.trail.action.DEVICE_REVOKED',
  DEVICE_EXPIRED: 'people.trail.action.DEVICE_EXPIRED',
  DEVICE_DAYS_CHANGED: 'people.trail.action.DEVICE_DAYS_CHANGED',
  MEAL_LINES_EXPORTED: 'people.trail.action.MEAL_LINES_EXPORTED',
  MEAL_WAIVED: 'people.trail.action.MEAL_WAIVED',
  MEAL_DAY_CANCELLED: 'people.trail.action.MEAL_DAY_CANCELLED',
  MEAL_DAY_ADDED: 'people.trail.action.MEAL_DAY_ADDED',
  MEAL_GUEST_CANCELLED: 'people.trail.action.MEAL_GUEST_CANCELLED',
  MEAL_SUBSCRIBED: 'people.trail.action.MEAL_SUBSCRIBED',
  MEAL_SUBSCRIPTION_CHANGED: 'people.trail.action.MEAL_SUBSCRIPTION_CHANGED',
  MEAL_SUBSCRIPTION_ENDED: 'people.trail.action.MEAL_SUBSCRIPTION_ENDED',
  MEAL_REDUCTION_SET: 'people.trail.action.MEAL_REDUCTION_SET',
  STAFF_LUNCH_SAVED: 'people.trail.action.STAFF_LUNCH_SAVED',
};

/** The choices of the action filter: the overrides, then the actions in groups (UJ-17.S25). */
export interface ActionGroup {
  id: string;
  key: I18nKey;
  actions: readonly string[];
  overrides: boolean;
}

export const ACTION_GROUPS: readonly ActionGroup[] = [
  { id: 'override', key: 'people.trail.group.override', actions: [], overrides: true },
  {
    id: 'corrections',
    key: 'people.trail.group.corrections',
    actions: ['FIELD_CORRECTED', 'CORRECTION_REMOVED', 'PERSON_UPDATED', 'STATISTICS_CHANGED', 'CONTACT_CHANGED'],
    overrides: false,
  },
  { id: 'created', key: 'people.trail.group.created', actions: ['PERSON_CREATED', 'STUDENT_ENTERS'], overrides: false },
  {
    id: 'guardians',
    key: 'people.trail.group.guardians',
    actions: [
      'GUARDIAN_LINKED',
      'GUARDIAN_FLAGS_CHANGED',
      'GUARDIAN_UNLINKED',
      'CONTACT_ROLE_SET',
      'CONSENT_CHANGED',
      'PICKUP_RESTRICTION_RECORDED',
      'PICKUP_RESTRICTION_CHANGED',
      'PICKUP_RESTRICTION_ENDED',
      'FAMILY_CHECK_DONE',
    ],
    overrides: false,
  },
  {
    id: 'locks',
    key: 'people.trail.group.locks',
    actions: [
      'ACCOUNT_LOCKED',
      'ACCOUNT_UNLOCKED',
      'ADMIN_RECOVERED',
      'RECOVERY_OPENED',
      'RECOVERY_APPROVED',
      'RECOVERY_DECLINED',
      'RECOVERY_WITHDRAWN',
      'RECOVERY_ENDED',
      'EXIT_PLANNED',
      'EXIT_LIFTED',
      'EXIT_DONE',
    ],
    overrides: false,
  },
  { id: 'invitations', key: 'people.trail.group.invitations', actions: ['INVITATION_SENT'], overrides: false },
  { id: 'roles', key: 'people.trail.group.roles', actions: ['ROLES_CHANGED'], overrides: false },
  {
    id: 'coaches',
    key: 'people.trail.group.coaches',
    actions: [
      'COACH_CHANGED',
      'COACH_ROLE_SET',
      'STUDENT_LEVEL_SET',
      'STUDENT_GRID_UNLOCKED',
      'STUDENT_GRID_UNLOCK_REMOVED',
      'COACH_DEPUTY_SET',
    ],
    overrides: false,
  },
  {
    id: 'daily',
    key: 'people.trail.group.daily',
    actions: ['BUS_RIDES_SET', 'ABSENCE_CONFIRMED', 'ABSENCE_CHANGED'],
    overrides: false,
  },
  {
    id: 'schedules',
    key: 'people.trail.group.schedules',
    actions: ['SCHEDULE_CHANGED'],
    overrides: false,
  },
  {
    id: 'settings',
    key: 'people.trail.group.settings',
    actions: [
      'SETTINGS_CHANGED',
      'EMERGENCY_LIST_SETTINGS_CHANGED',
      'DIAGNOSIS_SETTINGS_CHANGED',
      'DOCUMENT_KIND_CHANGED',
      'STAFF_DOCUMENTS',
      'CHILD_LIST_SEEN',
      'CHILD_LIST_TEMPLATE',
      'FAMILY_FORM_CHANGED',
      'LETTER_CHANGED',
      'LETTER_SETTINGS_CHANGED',
      'TRIAL_CHILD_CHANGED',
      'COMMUNES_CHANGED',
      'LOGIN_SERVICE_CHANGED',
      'SCHOOL_DATE_CHANGED',
      'YEAR_PART_CHANGED',
      'STAFF_PLACES_CHANGED',
      'DEVICE_PAIRED',
      'DEVICE_REVOKED',
      'DEVICE_EXPIRED',
      'DEVICE_DAYS_CHANGED',
      'YEAR_STUDENT_SET',
      'YEAR_GROUP_MOVED',
      'YEAR_CLASS_SET',
      'YEAR_RESET',
    ],
    overrides: false,
  },
  {
    id: 'exports',
    key: 'people.trail.group.exports',
    actions: [
      'CLASS_LIST_EXPORTED',
      'PHONE_LIST_EXPORTED',
      'ATTENDANCE_WEEK_PRINTED',
      'LUNCH_WEEK_PRINTED',
      'CLASS_LIST_PRINTED',
      'COACH_LIST_PRINTED',
      'EMERGENCY_LIST_PRINTED',
      'DIAGNOSES_PRINTED',
      'NUMBER_LIST_PRINTED',
      'ENROLMENTS_EXPORTED',
      'CALENDAR_EXPORTED',
      'CALENDAR_LINK_CREATED',
      'CALENDAR_LINK_RENEWED',
      'REPORT_EXPORTED',
      'MEAL_LINES_EXPORTED',
    ],
    overrides: false,
  },
];

/** A class and its class teacher, as the trail stores them (slice 1D.17). */
function taught(value: string): { name: string; teacher: string } {
  try {
    const parsed = JSON.parse(value) as { name?: unknown; teacher?: unknown };
    return { name: String(parsed.name ?? ''), teacher: String(parsed.teacher ?? '') };
  } catch {
    return { name: '', teacher: value };
  }
}

function placed(value: string): { name: string; site: string } {
  try {
    const parsed = JSON.parse(value) as { name?: unknown; site?: unknown };
    return { name: String(parsed.name ?? ''), site: String(parsed.site ?? '') };
  } catch {
    return { name: '', site: value };
  }
}

/** The counts of a draw: {"offering":"…","requests":11,"confirmed":8,"waitlisted":3}. */
export function drawn(value: string): { offering: string; requests: number; confirmed: number; waitlisted: number } {
  try {
    const parsed = JSON.parse(value) as Record<string, unknown>;
    return {
      offering: String(parsed['offering'] ?? ''),
      requests: Number(parsed['requests'] ?? 0),
      confirmed: Number(parsed['confirmed'] ?? 0),
      waitlisted: Number(parsed['waitlisted'] ?? 0),
    };
  } catch {
    return { offering: value, requests: 0, confirmed: 0, waitlisted: 0 };
  }
}

/** The subject and colour of a colour change: {"name":"Werken","colour":2} (0 for none). */
function coloured(value: string): { name: string; colour: number } {
  try {
    const parsed = JSON.parse(value) as { name?: unknown; colour?: unknown };
    return { name: String(parsed.name ?? ''), colour: Number(parsed.colour ?? 0) };
  } catch {
    return { name: '', colour: 0 };
  }
}

/** The Modulformen by the code the trail stores; *Blockzeit* carries the school's own name (I18n.setStudyTimeName). */
const KINDS: Readonly<Record<string, I18nKey>> = {
  GUIDED: 'people.trail.kind.guided',
  GUIDED_TASKS: 'people.trail.kind.guidedTasks',
  TASKS: 'people.trail.kind.tasks',
  SELF: 'people.trail.kind.self',
  STUDY_TIME: 'people.trail.kind.studyTime',
  OFFER: 'people.trail.kind.offer',
};

/** An Art of a time grid as the audit trail stores it: {"label":"Input","kind":"GUIDED","colour":8} (slice 2D.11). */
function typed(value: string): { label: string; kind: string; colour: number; ownText: boolean } | null {
  try {
    const parsed = JSON.parse(value) as { label?: unknown; kind?: unknown; colour?: unknown; own_text?: unknown };
    return {
      label: String(parsed.label ?? ''),
      kind: String(parsed.kind ?? ''),
      colour: Number(parsed.colour ?? 0),
      ownText: parsed.own_text === true,
    };
  } catch {
    return null;
  }
}

/** The rules of a time grid as the audit trail stores them: {"grid":"Oberstufe Spielhausen","rules":["6 · Spielhausen"]} (slice 2D.17). */
function ruled(value: string): { grid: string; rules: string[] } {
  try {
    const parsed = JSON.parse(value) as { grid?: unknown; rules?: unknown };
    return { grid: String(parsed.grid ?? ''), rules: Array.isArray(parsed.rules) ? parsed.rules.map(String) : [] };
  } catch {
    return { grid: '', rules: [] };
  }
}

/** The coaching settings of a time grid as the audit trail stores them (slice 2F.9c). */
interface CoachingAudit {
  grid: string;
  enabled: boolean;
  windows: number;
  max: number;
  notify: boolean;
  /** The coaching windows beside the grid's: "2 12:15-12:45". */
  own: string[];
  colour: number;
}

/** The evaluations as the trail stores them (slice 2F.12), in words. */
const EVALUATIONS: Readonly<Record<string, I18nKey>> = {
  COMPLETION_SHEET: 'people.audit.evaluation.sheet',
  FEEDBACK: 'people.audit.evaluation.feedback',
  FEEDBACK_YEAR_REPORT: 'people.audit.evaluation.year',
};

/** The explanation of the module overview as the audit trail holds it; undefined for a value it cannot read. */
function explained(stored: string): { standard: boolean; title: string; body: string; percent: number } | undefined {
  try {
    const o = JSON.parse(stored) as { standard?: boolean; title?: string; body?: string; percent?: number };
    return { standard: !!o.standard, title: o.title ?? '', body: o.body ?? '', percent: o.percent ?? 0 };
  } catch {
    return undefined;
  }
}

/**
 * The levels of a change of the evaluations; none for a value it cannot read. A row names only what changed: the evaluation, whether the
 * reports list the modules that do not count (slice 2G.6), or both.
 */
function evaluated(value: string): { level: string; words: I18nKey[] }[] {
  try {
    const list = JSON.parse(value) as { level?: string; mode?: string; shows_excluded_modules?: boolean }[];
    return list.map((l) => {
      const words: I18nKey[] = l.mode ? [EVALUATIONS[l.mode] ?? 'people.audit.evaluation.sheet'] : [];
      if (l.shows_excluded_modules !== undefined)
        words.push(
          l.shows_excluded_modules ? 'people.audit.evaluation.excluded' : 'people.audit.evaluation.excludedNot',
        );
      return { level: String(l.level ?? ''), words };
    });
  } catch {
    return [];
  }
}

/** The reminders of open completions as the trail stores them (slice 2F.10); none for a value it cannot read. */
function reminded(value: string): { count: number; first: number; second: number; third: number } {
  try {
    const p = JSON.parse(value) as Partial<Record<'count' | 'first' | 'second' | 'third', number>>;
    return {
      count: Number(p.count ?? 0),
      first: Number(p.first ?? 0),
      second: Number(p.second ?? 0),
      third: Number(p.third ?? 0),
    };
  } catch {
    return { count: 0, first: 0, second: 0, third: 0 };
  }
}

function coached(value: string): CoachingAudit {
  try {
    const p = JSON.parse(value) as Partial<CoachingAudit>;
    return {
      grid: String(p.grid ?? ''),
      enabled: p.enabled === true,
      windows: Number(p.windows ?? 0),
      max: Number(p.max ?? 0),
      notify: p.notify !== false,
      own: Array.isArray(p.own) ? p.own.map(String) : [],
      colour: Number(p.colour ?? 0),
    };
  } catch {
    return { grid: '', enabled: false, windows: 0, max: 0, notify: true, own: [], colour: 0 };
  }
}

/** The settings of the anonymous surveys in an audit row (slice 2H.1). */
interface SurveysAudit {
  students: boolean;
  guardians: boolean;
  weeks: number;
  reminder: number;
  /** Who has not answered is shown by name. */
  names: boolean;
  texts: string[];
}

function surveyed(raw: string): SurveysAudit {
  try {
    const v = JSON.parse(raw) as Record<string, unknown>;
    return {
      students: v['students'] === true,
      guardians: v['guardians'] === true,
      weeks: Number(v['weeks']) || 0,
      reminder: Number(v['reminder_days']) || 0,
      names: v['show_missing'] === true,
      texts: Array.isArray(v['texts']) ? v['texts'].map(String) : [],
    };
  } catch {
    return { students: false, guardians: false, weeks: 0, reminder: 0, names: false, texts: [] };
  }
}

/** The questions of the reflection as the audit trail stores them (slice 2F.11). */
interface ReflectionAudit {
  scale: number;
  statements: number;
  questions: number;
  added: string[];
}

function reflected(value: string): ReflectionAudit {
  try {
    const p = JSON.parse(value) as Partial<ReflectionAudit>;
    return {
      scale: Number(p.scale ?? 0),
      statements: Number(p.statements ?? 0),
      questions: Number(p.questions ?? 0),
      added: Array.isArray(p.added) ? p.added.map(String) : [],
    };
  } catch {
    return { scale: 0, statements: 0, questions: 0, added: [] };
  }
}

/**
 * The texts of an audit entry in the reader's language: the dashboard's one-line summary (what) and
 * the columns of the full trail (board AuditTrail). The trail stores IDs, field names and values;
 * the names are read on the server when the trail is listed.
 */
export class AuditText {
  constructor(private readonly i18n: Pick<I18n, 't'> & { builtin?: I18n['builtin']; locale?: () => string }) {}

  private get locale(): string {
    return this.i18n.locale?.() ?? 'de-CH';
  }

  /** "14.5" as the reader writes it: "14,5" ("14.5" in English). */
  decimal(value: string): string {
    return this.locale === 'en' ? value : value.replace('.', ',');
  }

  /**
   * A statistics change ("sex=F; ahv_number=CHANGED") as "Geschlecht: weiblich, AHV-Nummer: geändert":
   * the trail never holds the AHV number, only that it changed.
   */
  statistics(value: string): string {
    const parts: string[] = [];
    for (const pair of value.split('; ')) {
      const [field, raw = ''] = pair.split('=');
      const key = STAT_FIELDS[field ?? ''];
      if (!key) continue;
      let shown: string;
      if (field === 'ahv_number') shown = this.i18n.t(raw ? 'people.stats.ahvChanged' : 'people.none');
      else if (!raw) shown = this.i18n.t('people.none');
      else if (field === 'sex') shown = this.i18n.t(SEXES.find((x) => x.code === raw)?.key ?? 'people.unknown');
      else if (field === 'curriculum_status')
        shown = this.i18n.t(CURRICULA.find((x) => x.code === raw)?.key ?? 'people.unknown');
      else if (field === 'nationality') shown = countryName(raw, this.locale);
      else shown = languageName(raw, this.locale);
      parts.push(`${this.i18n.t(key)}: ${shown}`);
    }
    return parts.join(', ');
  }

  /** A contact ("Seefeldstrasse 42, 8008 Zürich, CH · MOBILE +41790001122") with the kinds in words. */
  contact(value: string): string {
    if (!value) return this.i18n.t('people.none');
    return value
      .split(' · ')
      .map((part) => {
        const kind = PHONE_KINDS.find((k) => part.startsWith(k.field + ' '));
        return kind ? `${this.i18n.t(kind.key)} ${formatPhone(part.slice(kind.field.length + 1))}` : part;
      })
      .join(' · ');
  }

  /** The changed values of an offering ("time=2 13:30 15:45; room=Werkraum") in words: "Zeit Di 13:30–15:45, Raum Werkraum". */
  offeringValues(value: string): string {
    const labels: Record<string, I18nKey> = {
      time: 'people.trail.offering.time',
      room: 'people.trail.offering.room',
      teachers: 'people.trail.offering.teachers',
      max: 'people.trail.offering.max',
      kind: 'people.trail.offering.kind',
      hours: 'people.trail.offering.hours',
      priority: 'people.trail.offering.priority',
    };
    const days: readonly I18nKey[] = [
      'people.trail.offering.day.1',
      'people.trail.offering.day.2',
      'people.trail.offering.day.3',
      'people.trail.offering.day.4',
      'people.trail.offering.day.5',
    ];
    return value
      .split('; ')
      .filter(Boolean)
      .map((part) => {
        const at = part.indexOf('=');
        const key = part.slice(0, at);
        const text = part.slice(at + 1);
        const [day, from, to] = text.split(' ');
        const shown = !text
          ? this.i18n.t('people.trail.offering.none')
          : key === 'time' && days[Number(day) - 1]
            ? `${this.i18n.t(days[Number(day) - 1])} ${from}–${to}`
            : key === 'priority'
              ? this.grades(text)
              : key === 'kind' && KINDS[text]
                ? this.i18n.t(KINDS[text])
                : text;
        return `${labels[key] ? this.i18n.t(labels[key]) : key} ${shown}`;
      })
      .join(', ');
  }

  /** "10,11" as the school reads its grades. */
  private grades(list: string): string {
    return gradeNames(this.i18n, list.split(',').map(Number)).join(', ');
  }

  /** The filter of a class list export and its rows: "Klasse OS 7/8 · 12 Zeilen". */
  classList(value: string): string {
    let f: { class?: string; site?: string; searched?: boolean; query?: string; status?: string; rows?: number } = {};
    try {
      f = JSON.parse(value) as typeof f;
    } catch {
      // An entry the page cannot read shows its count only.
    }
    const parts: string[] = [];
    if (f.class) parts.push(this.i18n.t('people.export.audit.class', { name: f.class }));
    if (f.site) parts.push(this.i18n.t('people.export.audit.site', { name: f.site }));
    // An older entry holds the word itself, which is shown no more (REQ-CUST-GOV-078).
    if (f.searched || f.query) parts.push(this.i18n.t('people.export.audit.searched'));
    const look = f.status ? STATUS[personStatusFromJSON('PERSON_STATUS_' + f.status)] : undefined;
    if (look) parts.push(this.i18n.t(look.key));
    if (parts.length === 0) parts.push(this.i18n.t('people.export.audit.all'));
    const n = f.rows ?? 0;
    parts.push(this.i18n.t(n === 1 ? 'people.export.audit.rows.one' : 'people.export.audit.rows.other', { n }));
    return parts.join(' · ');
  }

  /** The week of a site printed for the emergency folder (slice 7B.3) or from the lunch list (slice 7B.7): "Spielhausen · Woche vom 11.01.2027". */
  attendanceWeek(value: string): string {
    let f: { site?: string; week?: string; searched?: boolean } = {};
    try {
      f = JSON.parse(value) as typeof f;
    } catch {
      // An entry the page cannot read shows the week without its day.
    }
    const week = this.i18n.t('people.audit.list.week', { date: (f.week ?? '').split('-').reverse().join('.') });
    return [f.site, week, this.searched(f.searched)].filter((x) => !!x).join(' · ');
  }

  /** The report a school admin downloaded, stored as "epoch=2" or "year=2026-27", or of a coach's group as "group-epoch=2" (slices 2G.2, 2G.4). */
  /** A download of a list of the children (slice 9B.5): "Spielhausen · Mittelstufe · 1 von 9 Kindern". */
  listExport(value: string, title?: I18nKey): string {
    let f: { site?: string; level?: string; year?: string; children?: number; of?: number; coach?: boolean } = {};
    try {
      f = JSON.parse(value) as typeof f;
    } catch {
      // An entry the page cannot read shows its count only.
    }
    const [n, of] = [f.children ?? 0, f.of ?? 0];
    const where = [f.site, f.level].filter((x) => !!x).join(' · ') || this.i18n.t('people.audit.list.everywhere');
    const key: I18nKey =
      n < of
        ? n === 1
          ? 'people.audit.list.foundOne'
          : 'people.audit.list.found'
        : n === 1
          ? 'people.audit.list.one'
          : 'people.audit.list.children';
    const parts = [
      where,
      f.year ?? '',
      this.i18n.t(key, { n, of }),
      f.coach ? this.i18n.t('people.audit.list.coach') : '',
    ];
    const what = parts.filter(Boolean).join(' · ');
    if (title) return this.i18n.t(title, { what });
    return this.i18n.t(f.year === undefined ? 'people.audit.list.phones' : 'people.audit.list.classes', { what });
  }

  /** What a guardian is to a child now, and what she was; an emergency contact is not named. */
  contactRole(entry: AuditEntry): string {
    if (entry.subjectKind === PersonKind.PERSON_KIND_STUDENT)
      return this.i18n.t('people.audit.contactRole.cleared', { child: entry.subjectName, before: entry.before });
    const key = !entry.after
      ? 'people.audit.contactRole.gone'
      : entry.before
        ? 'people.audit.contactRole.changed'
        : 'people.audit.contactRole.set';
    const { before, after } = entry;
    return this.i18n.t(key, { person: entry.subjectName, child: entry.relatedName, before, after });
  }

  /** *mit Suche*: a file holds only whom a search of the page found; for what it was stands nowhere. */
  private searched(on: boolean | undefined): string {
    return on ? this.i18n.t('people.export.audit.searched') : '';
  }

  private reportExport(stored: string): string {
    const [what, value, how] = stored.split('=');
    return [this.report(what!, value ?? ''), this.searched(how === 'searched')].filter(Boolean).join(' · ');
  }

  private report(what: string, value: string): string {
    if (what === 'school-epoch') return this.i18n.t('people.trail.change.reportExported.school', { epoch: value });
    if (what === 'school-year')
      return this.i18n.t('people.trail.change.reportExported.schoolYear', { year: value.replace('-', '/') });
    if (what === 'year-report')
      return this.i18n.t('people.trail.change.reportExported.yearReport', { year: value.replace('-', '/') });
    if (what === 'group-epoch') return this.i18n.t('people.trail.change.reportExported.group', { epoch: value });
    if (what === 'group-year')
      return this.i18n.t('people.trail.change.reportExported.groupYear', { year: value.replace('-', '/') });
    return what === 'year'
      ? this.i18n.t('people.trail.change.reportExported.year', { year: value.replace('-', '/') })
      : this.i18n.t('people.trail.change.reportExported', { epoch: value });
  }

  /** The epoch, rows and people without an external ID of an enrolments export: "epoch=2; rows=671; missing=2". */
  enrolmentsExport(value: string): { epoch: string; rows: string; missing: string } {
    const field = (name: string): string => new RegExp(name + '=(\\d+)').exec(value)?.[1] ?? '0';
    return { epoch: field('epoch'), rows: field('rows'), missing: field('missing') };
  }

  /** The days of an absence, "2026-11-16|2026-11-18|DAY", or the stretches that were left of one, joined by ";". */
  private absence(value: string): string {
    return value
      .split(';')
      .filter(Boolean)
      .map((span) => daysText(this.i18n, span))
      .join('; ');
  }

  /** A coach's deputy as the trail stores it, "Petra Lang · 2026-11-02|2026-11-13", as "Petra Lang · 02.11.–13.11.2026" (slice 2D.19). */
  deputy(value: string): string {
    if (!value) return this.i18n.t('people.none');
    const [name, period = ''] = value.split(' · ');
    const [firstDay = '', lastDay = '', some, told] = period.split('|');
    const [first, last] = [firstDay, lastDay].map((d) => {
      const [year, month, day] = d.split('-').map(Number);
      return year && month && day ? { year, month, day } : undefined;
    });
    if (!first || !last) return value;
    const { from, to } = deputyDays(first, last);
    // Issue 519: for single coachees, and whether the families hear of it; an entry without it held for all, and they did.
    const more = [
      ...(some ? [this.i18n.t('people.audit.deputy.some', { n: some })] : []),
      ...(told === undefined ? [] : [this.i18n.t(told ? 'people.audit.deputy.told' : 'people.audit.deputy.untold')]),
    ];
    return [`${name} · ${from}–${to}`, ...more].join(', ');
  }

  /** A change of a student's half-days ("1111001010" to "1111000000 2026-10-19") as "Halbtage 6 → 4 ab 19.10.2026" (milestone 5B). */
  schedule(entry: AuditEntry): string {
    // Behind "+" stand the middays that were added (slice 7B.1); behind "-" those of a school that had no midday then, which nobody saw.
    const count = (part = '') => [...part].filter((c) => c === '1').length;
    const [week = '', from = ''] = entry.after.split(' ');
    const [before, after] = [entry.before, week].map((w) => w.replace(/-.*$/, '').split('+')) as [string[], string[]];
    const text = this.i18n.t('people.trail.change.schedule', {
      before: count(before[0]),
      after: count(after[0]),
      date: from.split('-').reverse().join('.'),
    });
    if ((before[1] ?? '') === (after[1] ?? '')) return text;
    return `${text}, ${this.i18n.t('people.trail.change.middays', { before: count(before[1]), after: count(after[1]) })}`;
  }

  /** The rules for half-days as the trail stores them: "mindestens 5, Frist 28 Tage, Pflicht Primarschule: 1" (milestone 5B). */
  halfDayRules(value: string): string {
    let r: {
      minimum?: number;
      notice_days?: number;
      epoch_start?: boolean;
      levels?: { name: string; mandatory: string }[];
    };
    try {
      r = JSON.parse(value) as typeof r;
    } catch {
      return value;
    }
    const parts = [this.i18n.t('people.audit.halfDays.min', { n: r.minimum ?? 0 })];
    if (r.notice_days) parts.push(this.i18n.t('people.audit.halfDays.notice', { n: r.notice_days }));
    if (r.epoch_start) parts.push(this.i18n.t('people.audit.halfDays.epoch'));
    for (const l of r.levels ?? []) {
      const n = [...l.mandatory].filter((c) => c === '1').length;
      parts.push(this.i18n.t('people.audit.halfDays.level', { level: l.name, n }));
    }
    return parts.join(', ');
  }

  /** The rights of an entry's value: the flags by their server names, "custody,academic_view". */
  rights(names: string): string {
    const set = new Set(names.split(','));
    const granted = flagKeys({
      custody: set.has('custody'),
      academicView: set.has('academic_view'),
      billing: set.has('billing'),
      pickup: set.has('pickup'),
      consentAuthority: set.has('consent_authority'),
      infoOnly: set.has('info_only'),
    }).granted.map((key) => this.i18n.t(key));
    granted.push(...linkExtras(this.i18n, names));
    return granted.length > 0 ? granted.join(', ') : this.i18n.t('people.none');
  }

  /** Roles by their server names, with their days ("TEACHER,CARE_STAFF@2027-02-01/2027-03-31"), in the reader's language. */
  roleNames(names: string): string {
    return names
      .split(',')
      .map((part) => {
        const [name = '', days = ''] = part.split('@');
        const key = ROLE_KEYS[roleFromJSON('ROLE_' + name)];
        const [from = '', until = ''] = days.split('/').map((day) => day.split('-').reverse().join('.'));
        if (!key) return '';
        const role = this.i18n.t(key);
        if (from && until) return `${role} (${this.i18n.t('people.role.span', { from, until })})`;
        if (from) return `${role} (${this.i18n.t('people.role.from', { from })})`;
        return until ? `${role} (${this.i18n.t('people.role.until', { until })})` : role;
      })
      .filter((text) => text !== '')
      .join(', ');
  }

  /** The school's own names of the roles: the school's name for each server name. */
  private ownNames(json: string): string {
    const names = Object.entries((JSON.parse(json || '{}') ?? {}) as Record<string, string>);
    if (names.length === 0) return this.i18n.t('people.none');
    return names
      .map(([role, name]) => {
        const key = ROLE_KEYS[roleFromJSON('ROLE_' + role)];
        return `${key ? (this.i18n.builtin?.(key) ?? this.i18n.t(key)) : role}: ${name}`;
      })
      .join(', ');
  }

  /** A field's value as the trail shows it: a date as dd.MM.yyyy, nothing as "keine". */
  shown(field: string, text: string): string {
    if (!text) return this.i18n.t('people.none');
    // The trail says of the tick only that it changed (REQ-CUST-GOV-046).
    if (field === 'report_first_name') return this.i18n.t('people.stats.ahvChanged');
    if (field === 'mobile') return formatPhone(text);
    if (field === 'grade') return gradeLabel(this.i18n, Number(text));
    return field === 'birth_date' || field === 'entered_on' ? text.split('-').reverse().join('.') : text;
  }

  named(name: string): string {
    return name || this.i18n.t('people.audit.gone');
  }

  field(entry: AuditEntry): string {
    const key = FIELD_KEYS[entry.field];
    return key ? this.i18n.t(key) : entry.field;
  }

  private ownName(name: string): string {
    return name ? `«${name}»` : this.i18n.t('people.none');
  }

  /** A change of the school settings, without a person's name. */
  settings(entry: AuditEntry): string {
    const year = yearSetting(this.i18n, entry);
    if (year) return year;
    if (entry.field === 'api_access') {
      return this.i18n.t('people.audit.apiAccess', {
        before: this.apiAccess(entry.before),
        after: this.apiAccess(entry.after),
      });
    }
    if (entry.field === 'role_names') {
      return this.i18n.t('people.audit.roleNames', {
        before: this.ownNames(entry.before),
        after: this.ownNames(entry.after),
      });
    }
    if (entry.field === 'co_decide_grade') {
      const grade = (g: string) => gradeLabel(this.i18n, Number(g));
      return this.i18n.t('people.audit.coDecideGrade', { before: grade(entry.before), after: grade(entry.after) });
    }
    if (entry.field === 'school_start') {
      const rule = (text: string) => {
        const [date = '', age = ''] = text.split('|');
        return this.i18n.t('people.audit.schoolStart.rule', { date, age });
      };
      return this.i18n.t('people.audit.schoolStart', { before: rule(entry.before), after: rule(entry.after) });
    }
    const list = LIST_ENTRIES[entry.field];
    if (list) {
      if (!entry.before) return this.i18n.t(list.added, { name: entry.after });
      if (!entry.after) return this.i18n.t(list.removed, { name: entry.before });
      return this.i18n.t(list.renamed, { before: entry.before, after: entry.after });
    }
    if (entry.field === 'contact_role_order') return this.i18n.t('people.audit.role.order', { after: entry.after });
    if (entry.field === 'coaches')
      return this.i18n.t(entry.after === 'role' ? 'people.audit.coaches.role' : 'people.audit.coaches.teachers');
    if (entry.field === 'contact_list_children')
      return this.i18n.t(
        entry.after === 'own_site' ? 'people.audit.listChildren.own' : 'people.audit.listChildren.all',
      );
    if (entry.field === 'subject_colour') {
      const was = coloured(entry.before);
      const is = coloured(entry.after);
      const shown = (n: number) => this.i18n.t(PALETTE_NAMES[n] ?? PALETTE_NAMES[0]!);
      return this.i18n.t('people.audit.subjectColour', {
        name: is.name || was.name,
        before: shown(was.colour),
        after: shown(is.colour),
      });
    }
    // Wish 356: whether students and guardians see the timetable of all offerings.
    if (entry.field === 'epoch_timetable_families')
      return this.i18n.t(entry.after === 'true' ? 'people.audit.timetable.on' : 'people.audit.timetable.off');
    // Issue 517: the school's own name of the *Modulform Blockzeit*; empty is the built-in one.
    if (entry.field === 'epoch_study_time_name')
      return this.i18n.t('people.audit.studyTimeName', {
        before: this.ownName(entry.before),
        after: this.ownName(entry.after),
      });
    // Issue 398: whether the log of the logins holds uncovering and printing too.
    if (entry.field === 'login_log_reads')
      return this.i18n.t(entry.after === 'true' ? 'people.audit.loginReads.on' : 'people.audit.loginReads.off');
    // Wish 441: the priority of grades at limited offerings, "NONE", "LAST_OF_LEVEL" or the grades ("10,11").
    if (entry.field === 'epoch_place_priority')
      return entry.after === 'NONE' || entry.after === 'LAST_OF_LEVEL'
        ? this.i18n.t(entry.after === 'NONE' ? 'people.audit.priority.none' : 'people.audit.priority.last')
        : this.i18n.t('people.audit.priority.grades', { grades: this.grades(entry.after) });
    // Issue 423: who enrols the students of a level, as "<level>: true" or "<level>: false".
    if (entry.field === 'epoch_enrol_student' || entry.field === 'epoch_enrol_guardians') {
      const [, level, on] = /^(.*): (true|false)$/.exec(entry.after) ?? [];
      const herself = entry.field === 'epoch_enrol_student';
      return this.i18n.t(
        herself
          ? on === 'true'
            ? 'people.audit.enrol.student.on'
            : 'people.audit.enrol.student.off'
          : on === 'true'
            ? 'people.audit.enrol.guardians.on'
            : 'people.audit.enrol.guardians.off',
        { level: level ?? '' },
      );
    }
    // Issue 559: whether a copy may take the enrolments of a level along, who prepares epochs, and a copy taken back ("3 → 4").
    if (entry.field === 'epoch_copy_enrolments') {
      const [, level, on] = /^(.*): (true|false)$/.exec(entry.after) ?? [];
      return this.i18n.t(on === 'true' ? 'people.audit.enrol.copy.on' : 'people.audit.enrol.copy.off', {
        level: level ?? '',
      });
    }
    if (entry.field === 'epoch_preparers')
      return this.i18n.t('people.audit.epochPreparers', { before: entry.before || '–', after: entry.after || '–' });
    if (entry.field === 'epoch_copy') return this.i18n.t('people.audit.epochCopyUndone', { epochs: entry.before });
    // Issue 518: whether a level works with week plans, and the areas of its template, as "<level>: true · <areas>".
    if (entry.field === 'week_plan_level') {
      const [level = ''] = entry.after.split(/: (?:true|false) · /);
      const shown = (text: string) => {
        const [, on, areas] = /: (true|false) · (.*)$/s.exec(text) ?? [];
        return [this.i18n.t(on === 'true' ? 'people.audit.weekPlan.on' : 'people.audit.weekPlan.off'), areas]
          .filter(Boolean)
          .join(' · ');
      };
      return this.i18n.t('people.audit.weekPlan', { level, before: shown(entry.before), after: shown(entry.after) });
    }
    // Issue 518: a picture added to the collection of the school (before is empty) or taken out of it.
    if (entry.field === 'week_plan_picture')
      return entry.after
        ? this.i18n.t('people.audit.weekPlanPicture.added', { name: entry.after })
        : this.i18n.t('people.audit.weekPlanPicture.removed', { name: entry.before });
    // Issue 518: how many years the week plans of a child who has left stay.
    if (entry.field === 'week_plan_keep_years')
      return this.i18n.t('people.audit.weekPlanKeep', { before: entry.before, after: entry.after });
    // Issue 457: whether a level has the overview of the week plans, as "<level>: true" or "<level>: false".
    if (entry.field === 'epoch_plan_overview')
      return this.i18n.t(
        entry.after.endsWith(': true') ? 'people.audit.planOverview.on' : 'people.audit.planOverview.off',
        {
          level: entry.after.replace(/: (true|false)$/, ''),
        },
      );
    // Slice 6B.2: a part of a template of the year report ("year_report:<part>:<level · site>"), the school's own words before and after.
    const report = /^year_report:([a-z_]+):(.*)$/.exec(entry.field);
    if (report) {
      const part = YEAR_REPORT_PARTS[report[1] ?? ''];
      const shown = (text: string) => {
        const enclosed = report[1] === 'enclosure' && YEAR_REPORT_ENCLOSED[text];
        if (enclosed) return this.i18n.t(enclosed);
        const [year, month, day] = report[1] === 'visible_from' ? text.split('-').map(Number) : [];
        return year && month && day ? numericDate({ year, month, day }) : text || this.i18n.t('people.none');
      };
      return this.i18n.t('people.audit.yearReport', {
        scope: report[2] || this.i18n.t('people.audit.yearReport.all'),
        part: part ? this.i18n.t(part) : (report[1] ?? ''),
        before: shown(entry.before),
        after: shown(entry.after),
      });
    }
    // Milestone 5B: the rules for half-days (feature schedules).
    if (entry.field === 'half_days') {
      return this.i18n.t('people.audit.halfDays', {
        before: this.halfDayRules(entry.before),
        after: this.halfDayRules(entry.after),
      });
    }
    // Slice 2D.21: the date *Einschreibung für das ganze Schuljahr ab* of a school year (before and after as 2026-08-17, "" for none).
    if (entry.field === 'year_planning') {
      const shown = (iso: string) => {
        const [year, month, day] = iso.split('-').map(Number);
        return year && month && day ? numericDate({ year, month, day }) : this.i18n.t('people.none');
      };
      return this.i18n.t('people.audit.yearPlanning', { before: shown(entry.before), after: shown(entry.after) });
    }
    // Slice 2D.22: the epochs of a series of offerings (*Reihe*), before and after as "2–5", "" for none.
    if (entry.field === 'offering_series') {
      // A trailing "*" marks *Nur für alle Epochen* (slice 2D.23).
      const span = (v: string) =>
        v.endsWith('*')
          ? `${v.slice(0, -1)} · ${this.i18n.t('modules.series.whole')}`
          : v || this.i18n.t('people.none');
      return this.i18n.t('people.audit.offeringSeries', { before: span(entry.before), after: span(entry.after) });
    }
    // Slice 2D.11: the kinds (*Arten*) of a time grid.
    if (entry.field === 'offering_type') {
      const was = typed(entry.before);
      const is = typed(entry.after);
      const colour = (c: number) => this.i18n.t(PALETTE_NAMES[c] ?? PALETTE_NAMES[0]!);
      if (!was && is)
        return this.i18n.t('people.audit.offeringType.added', {
          name: is.label || this.i18n.t('people.audit.offeringType.builtin'),
          colour: colour(is.colour),
        });
      if (was && !is)
        return this.i18n.t('people.audit.offeringType.removed', {
          name: was.label || this.i18n.t('people.audit.offeringType.builtin'),
        });
      const changed = this.i18n.t('people.audit.offeringType.changed', {
        before: was?.label || this.i18n.t('people.audit.offeringType.builtin'),
        after: is?.label || this.i18n.t('people.audit.offeringType.builtin'),
        colour: colour(is?.colour ?? 0),
      });
      if (was?.ownText === is?.ownText) return changed;
      // Issue 426: whether its offerings have a text of the student.
      return `${changed} · ${this.i18n.t(is?.ownText ? 'people.audit.offeringType.text.on' : 'people.audit.offeringType.text.off')}`;
    }
    // Slice 2D.17: the grades that also see a time grid.
    if (entry.field === 'grid_grade_rules') {
      const was = ruled(entry.before);
      const is = ruled(entry.after);
      const none = this.i18n.t('people.none');
      return this.i18n.t('people.audit.gridRules', {
        grid: is.grid || was.grid,
        before: was.rules.join(', ') || none,
        after: is.rules.join(', ') || none,
      });
    }
    // Slice 2F.11: the questions of the reflection, with the texts of the school that are new.
    if (entry.field === 'reflection_catalog') {
      const is = reflected(entry.after);
      const size = (r: ReflectionAudit) =>
        this.i18n.t('people.audit.reflection.size', {
          statements: r.statements,
          scale: r.scale,
          questions: r.questions,
        });
      const text = this.i18n.t('people.audit.reflection', { before: size(reflected(entry.before)), after: size(is) });
      return is.added.length > 0
        ? text + this.i18n.t('people.audit.reflection.new', { texts: is.added.map((t) => `«${t}»`).join(', ') })
        : text;
    }
    // Slice 2H.1: who answers the surveys, the proposed weeks, the automatic reminder, and the texts that are new.
    if (entry.field === 'surveys') {
      const [was, is] = [surveyed(entry.before), surveyed(entry.after)];
      const state = (s: SurveysAudit) =>
        this.i18n.t('people.audit.surveys.state', {
          who: [
            ...(s.students ? [this.i18n.t('people.audit.surveys.students')] : []),
            ...(s.guardians ? [this.i18n.t('people.audit.surveys.guardians')] : []),
          ].join(', '),
          weeks: s.weeks,
          days: s.reminder,
          missing: this.i18n.t(s.names ? 'people.audit.surveys.names' : 'people.audit.surveys.counts'),
        });
      const added = is.texts.filter((t) => !was.texts.includes(t));
      const text = this.i18n.t('people.audit.surveys', { before: state(was), after: state(is) });
      return added.length > 0
        ? text + this.i18n.t('people.audit.reflection.new', { texts: added.map((t) => `«${t}»`).join(', ') })
        : text;
    }
    // Slice 2F.9c: the coaching settings of a time grid.
    if (entry.field === 'coaching_settings') {
      const was = coached(entry.before);
      const is = coached(entry.after);
      const own = (c: CoachingAudit) =>
        c.own
          .map((w) => {
            const [day, time] = w.split(' ');
            return `${this.i18n.t(DAY_SHORT[Number(day)] ?? DAY_SHORT[1]!)} ${(time ?? '').replace('-', '–')}`;
          })
          .join(', ');
      const state = (c: CoachingAudit) =>
        c.enabled
          ? this.i18n.t('people.audit.coaching.on', {
              windows: [
                c.windows > 0 || c.own.length > 0
                  ? this.i18n.t('people.audit.coaching.windows', { n: c.windows })
                  : this.i18n.t('people.audit.coaching.allTimes'),
                c.own.length > 0 ? this.i18n.t('people.audit.coaching.own', { list: own(c) }) : '',
                c.colour > 0
                  ? this.i18n.t('people.audit.coaching.colour', { colour: this.i18n.t(PALETTE_NAMES[c.colour]!) })
                  : '',
              ]
                .filter(Boolean)
                .join(' · '),
              max:
                c.max > 0
                  ? this.i18n.t('people.audit.coaching.max', { n: c.max })
                  : this.i18n.t('people.audit.coaching.noMax'),
              parents: this.i18n.t(c.notify ? 'people.audit.coaching.told' : 'people.audit.coaching.childOnly'),
            })
          : this.i18n.t('people.audit.coaching.off');
      return this.i18n.t('people.audit.coaching', { grid: is.grid || was.grid, before: state(was), after: state(is) });
    }
    // Slice 2F.10: the reminders of open completions.
    // Slice 9B.52: what the school explains about the module overview, and the percentage a completion asks for.
    if (entry.field === 'overview_explanation') {
      const text = (stored: string): string => {
        const o = explained(stored);
        if (!o) return this.i18n.t('people.none');
        const words = o.standard
          ? this.i18n.t('people.audit.overview.standard')
          : o.body
            ? `«${[o.title, o.body].filter(Boolean).join(': ')}»`
            : this.i18n.t('people.audit.overview.none');
        return `${words}, ${o.percent} %`;
      };
      return this.i18n.t('people.audit.overview', { before: text(entry.before), after: text(entry.after) });
    }
    if (entry.field === 'completion_reminders') {
      const text = (stored: string): string => {
        const r = reminded(stored);
        const keys: I18nKey[] = ['people.audit.reminders.1', 'people.audit.reminders.2', 'people.audit.reminders.3'];
        return (
          keys
            .slice(0, r.count)
            .map((k) => this.i18n.t(k, { a: r.first, b: r.second, c: r.third }))
            .join(' · ') || this.i18n.t('people.audit.reminders.none')
        );
      };
      return this.i18n.t('people.audit.reminders', { before: text(entry.before), after: text(entry.after) });
    }
    // Slice 2F.12: how the modules of the changed levels are evaluated.
    if (entry.field === 'level_evaluations') {
      const words = (stored: string) =>
        evaluated(stored)
          .map((l) => `${l.level}: ${l.words.map((w) => this.i18n.t(w)).join(', ')}`)
          .join(', ');
      return this.i18n.t('people.audit.evaluation', { before: words(entry.before), after: words(entry.after) });
    }
    // Slice 1D.17: the school's classes.
    if (entry.field === 'class') {
      if (!entry.before) return this.i18n.t('people.audit.class.added', { name: entry.after });
      return this.i18n.t('people.audit.class.renamed', { before: entry.before, after: entry.after });
    }
    if (entry.field === 'class_archived') return this.i18n.t('people.audit.classArchived', { name: entry.before });
    if (entry.field === 'class_restored') return this.i18n.t('people.audit.classRestored', { name: entry.after });
    if (entry.field === 'class_teacher') {
      const was = taught(entry.before);
      const is = taught(entry.after);
      return this.i18n.t('people.audit.classTeacher', {
        name: is.name || was.name,
        before: was.teacher || this.i18n.t('people.none'),
        after: is.teacher || this.i18n.t('people.none'),
      });
    }
    const moved = MOVED[entry.field];
    if (moved) {
      const was = placed(entry.before);
      const is = placed(entry.after);
      return this.i18n.t(moved, { name: is.name || was.name, before: was.site, after: is.site });
    }
    // field is the section saved (slice 1B.1): school, calendar or sign_in; time_windows (1B.2).
    const section = SETTINGS_SECTIONS[entry.field];
    return this.i18n.t('people.audit.settings', { section: section ? this.i18n.t(section) : entry.field });
  }

  /** The school's API access as the trail stores it (off, staff, all), in the reader's words. */
  apiAccess(value: string): string {
    const key = API_ACCESS[value];
    return key ? this.i18n.t(key) : value;
  }

  /** "über API: Claude Datenübernahme" for a change made with a personal API key (slice 1D.20); '' otherwise. */
  via(entry: AuditEntry): string {
    return entry.viaApiKey ? this.i18n.t('people.audit.viaApi', { name: entry.viaApiKey }) : '';
  }

  /** The time of an entry: "11.01.2027, 08:00" in Zurich. */
  when(entry: AuditEntry): string {
    return zurichDateTime(entry.at);
  }

  /** Who acted: the name now, "gelöscht" for an account that is gone, the system for the operator or an import. */
  actor(entry: AuditEntry): string {
    if (entry.actorName) return entry.actorName;
    return this.i18n.t(entry.actorRoles.length > 0 ? 'people.audit.gone' : 'people.trail.system');
  }

  /** The roles the actor's session held. */
  roles(entry: AuditEntry): string {
    return entry.actorRoles
      .map((role) => ROLE_KEYS[role])
      .filter((key) => key !== undefined)
      .map((key) => this.i18n.t(key))
      .join(', ');
  }

  /** The action's name; an override is shown as one (Ausnahme). */
  action(entry: AuditEntry): string {
    if (entry.override) return this.i18n.t('people.audit.override');
    const key = ACTIONS[entry.action];
    return key ? this.i18n.t(key) : entry.action;
  }

  /** What an entry concerns: the person, or the school's settings. */
  subject(entry: AuditEntry): string {
    if (entry.subjectKind === PersonKind.PERSON_KIND_UNSPECIFIED) return this.i18n.t('people.trail.school');
    return this.named(entry.subjectName);
  }

  /** The change, before → after where the entry has both. */
  change(entry: AuditEntry): string {
    // Wish 472: whether the target is printed on the evaluations of a student.
    if (entry.field === 'report_print_target') {
      const said = (v: string) => this.i18n.t(v === 'true' ? 'people.audit.yes' : 'people.audit.no');
      return this.i18n.t('people.audit.printTarget', { before: said(entry.before), after: said(entry.after) });
    }
    const child = this.named(entry.relatedName);
    switch (entry.action) {
      case 'API_CALL':
        return this.i18n.t('people.trail.change.apiCall', { method: entry.field, code: entry.after });
      case 'FIELD_CORRECTED':
      case 'PERSON_UPDATED':
      case 'CORRECTION_REMOVED':
        return this.i18n.t('people.trail.change.field', {
          field: this.field(entry),
          before: this.shown(entry.field, entry.before),
          after: this.shown(entry.field, entry.after),
        });
      case 'ROLES_CHANGED':
        return this.i18n.t('people.trail.change.roles', {
          before: this.roleNames(entry.before) || this.i18n.t('people.none'),
          after: this.roleNames(entry.after) || this.i18n.t('people.none'),
        });
      case 'GUARDIAN_LINKED':
        return this.i18n.t('people.trail.change.linked', { child, rights: this.rights(entry.after) });
      case 'GUARDIAN_FLAGS_CHANGED':
        return this.i18n.t('people.trail.change.flags', {
          child,
          before: this.rights(entry.before),
          after: this.rights(entry.after),
        });
      case 'GUARDIAN_UNLINKED':
        return this.i18n.t('people.trail.change.unlinked', { child });
      case 'ACCOUNT_LOCKED':
        return this.i18n.t('people.trail.change.locked');
      case 'ACCOUNT_UNLOCKED':
        return this.i18n.t('people.trail.change.unlocked');
      case 'ADMIN_RECOVERED':
        return this.i18n.t('people.trail.change.recovered');
      case 'RECOVERY_OPENED':
        return this.i18n.t('people.trail.change.recoveryOpened');
      case 'RECOVERY_APPROVED':
        return this.i18n.t('people.trail.change.recoveryApproved', { opener: entry.before });
      case 'RECOVERY_DECLINED':
        return this.i18n.t('people.trail.change.recoveryDeclined', { opener: entry.before });
      case 'RECOVERY_WITHDRAWN':
        return this.i18n.t('people.trail.change.recoveryWithdrawn');
      case 'EXIT_PLANNED':
        return this.i18n.t(entry.before ? 'people.trail.change.exitChanged' : 'people.trail.change.exitPlanned', {
          before: exitText(entry.before),
          after: exitText(entry.after),
        });
      case 'EXIT_LIFTED':
        return this.i18n.t('people.trail.change.exitLifted', { before: exitText(entry.before) });
      case 'EXIT_DONE':
        return entry.field === 'access'
          ? this.i18n.t('people.trail.change.exitAccess')
          : this.i18n.t('people.trail.change.exitDone', { successor: entry.before });
      case 'RECOVERY_ENDED':
        return this.i18n.t(
          entry.after === 'EXPIRED' ? 'people.trail.change.recoveryExpired' : 'people.trail.change.recoveryClosed',
        );
      case 'INVITATION_SENT':
        return this.i18n.t('people.trail.change.invited');
      case 'COACH_CHANGED':
        return this.i18n.t('people.trail.change.coach', { before: entry.before, after: entry.after });
      case 'COACH_ROLE_SET':
        return this.i18n.t(entry.after ? 'people.trail.change.coachRole' : 'people.trail.change.coachRoleGone');
      case 'STUDENT_LEVEL_SET':
        return this.i18n.t('people.trail.change.level', { before: entry.before, after: entry.after });
      case 'STUDENT_ENTERS':
        return this.i18n.t('people.trail.change.enters', { day: entry.after });
      case 'STUDENT_GRID_UNLOCKED':
        return this.i18n.t('people.trail.change.gridUnlocked', { grid: entry.after });
      case 'STUDENT_GRID_UNLOCK_REMOVED':
        return this.i18n.t('people.trail.change.gridUnlockRemoved', { grid: entry.before });
      case 'COACH_DEPUTY_SET':
        return this.i18n.t('people.trail.change.deputy', {
          before: this.deputy(entry.before),
          after: this.deputy(entry.after),
        });
      case 'BUS_RIDES_SET':
        return this.i18n.t('people.trail.change.busRides', {
          before: entry.before || this.i18n.t('people.none'),
          after: entry.after || this.i18n.t('people.none'),
        });
      case 'ABSENCE_CONFIRMED':
        return this.absence(entry.after);
      case 'ABSENCE_CHANGED':
        return this.i18n.t('people.trail.change.absence', {
          before: this.absence(entry.before),
          after: this.absence(entry.after) || this.i18n.t('people.none'),
        });
      case 'PERSON_CREATED':
        return entry.after
          ? this.i18n.t('people.trail.change.createdWithRoles', { roles: this.roleNames(entry.after) })
          : this.i18n.t('people.trail.change.created');
      case 'SETTINGS_CHANGED':
        return this.settings(entry);
      case 'STATISTICS_CHANGED':
        return this.i18n.t('people.trail.change.statistics', { fields: this.statistics(entry.after) });
      case 'CONTACT_CHANGED':
        return this.i18n.t('people.trail.change.contact', {
          before: this.contact(entry.before),
          after: this.contact(entry.after),
        });
      case 'CLASS_LIST_EXPORTED':
        return this.i18n.t('people.trail.change.classList', { filter: this.classList(entry.after) });
      case 'ATTENDANCE_WEEK_PRINTED':
      case 'LUNCH_WEEK_PRINTED':
        return this.attendanceWeek(entry.after);
      case 'PHONE_LIST_EXPORTED':
      case 'CLASS_LIST_PRINTED':
        return this.listExport(entry.after);
      case 'COACH_LIST_PRINTED':
        return this.listExport(entry.after, 'people.audit.list.coaches');
      case 'NUMBER_LIST_PRINTED':
        return this.listExport(entry.after, 'people.audit.list.numbers');
      case 'CONTACT_ROLE_SET':
        return this.contactRole(entry);
      case 'CALENDAR_EXPORTED':
        return this.i18n.t('people.trail.change.calendarExported');
      case 'CALENDAR_LINK_CREATED':
        return this.i18n.t('people.trail.change.calendarCreated');
      case 'CALENDAR_LINK_RENEWED':
        return this.i18n.t('people.trail.change.calendarRenewed');
      case 'ENROLMENTS_EXPORTED':
        return this.i18n.t('people.trail.change.enrolmentsExported', this.enrolmentsExport(entry.after));
      case 'YEAR_REPORT_FINISHED':
      case 'YEAR_REPORT_CORRECTION':
      case 'YEAR_REPORT_WITHDRAWN': {
        const [year = '', version = ''] = entry.after.split('=');
        return this.i18n.t('people.trail.change.yearReport', { year, version });
      }
      case 'REPORT_EXPORTED':
        return this.reportExport(entry.after);
      case 'OFFERING_RELEASED':
        return this.i18n.t('people.trail.change.offeringReleased', { module: entry.after });
      case 'OFFERING_CANCELLED':
        return this.i18n.t('people.trail.change.offeringCancelled', { module: entry.after });
      case 'OFFERING_CHANGED':
        return this.i18n.t('people.trail.change.offeringChanged', {
          module: entry.field,
          before: this.offeringValues(entry.before),
          after: this.offeringValues(entry.after),
        });
      case 'MODULE_DELETED':
        return this.i18n.t('people.trail.change.moduleDeleted', { module: entry.after });
      case 'MODULE_NOT_COUNTED':
        return this.i18n.t('people.trail.change.moduleNotCounted', { module: entry.after });
      case 'MODULE_COUNTED':
        return this.i18n.t('people.trail.change.moduleCounted', { module: entry.after });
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
      case 'REGISTERED_LATE':
        return this.i18n.t(
          entry.after === 'registered' ? 'people.trail.change.registeredLate' : 'people.trail.change.signedOffLate',
          { event: entry.field },
        );
      case 'CONSENT_CHANGED':
        return this.i18n.t(
          entry.after === 'given' ? 'people.trail.change.consentGiven' : 'people.trail.change.consentRefused',
          { what: entry.field },
        );
      case 'ENROLMENT_MOVED':
        return this.i18n.t('people.trail.change.enrolmentMoved', { before: entry.before, after: entry.after });
      case 'PLAN_CONFIRMED_OVERRIDE':
        return this.i18n.t('people.trail.change.planConfirmedOverride', {
          total: this.decimal(entry.before),
          min: this.decimal(entry.after),
        });
      case 'COACHING_CHANGED':
        if (!entry.before) return this.i18n.t('people.trail.change.coachingNew', { after: entry.after });
        if (!entry.after) return this.i18n.t('people.trail.change.coachingRemoved', { before: entry.before });
        return this.i18n.t('people.trail.change.coachingChanged', { before: entry.before, after: entry.after });
      case 'SCHEDULE_CHANGED':
        return this.schedule(entry);
      case 'COMPLETION_RECORDED_LATE':
        return this.i18n.t('people.trail.change.completionLate', { offering: entry.after });
    }
    return (
      mealChange(this.i18n, entry) ??
      deviceChange(this.i18n, entry) ??
      letterChange(this.i18n, entry) ??
      loginServiceChange(this.i18n, entry) ??
      emergencyListChange(this.i18n, entry) ??
      dateChange(this.i18n, entry) ??
      familyChange(this.i18n, entry) ??
      yearChange(this.i18n, entry) ??
      entry.action
    );
  }

  /** The reason, or "keine nötig" where none was required. */
  reason(entry: AuditEntry): string {
    return entry.reason || this.i18n.t('people.trail.noReason');
  }
}

/** The byte order mark that tells Excel the file is UTF-8. */
export const BOM = String.fromCharCode(0xfeff);

/** One cell of a CSV line: quoted, with a leading formula character neutralised. */
export function cell(text: string): string {
  const safe = /^[=+\-@\t\r]/.test(text) ? `'${text}` : text;
  return `"${safe.replaceAll('"', '""')}"`;
}

/** The trail as CSV (semicolons, as Excel in Switzerland opens it; a BOM for UTF-8), the columns of the table. */
export function auditCsv(text: AuditText, i18n: Pick<I18n, 't'>, entries: readonly AuditEntry[]): string {
  const header = [
    'people.trail.col.time',
    'people.trail.col.person',
    'people.trail.col.role',
    'people.trail.col.action',
    'people.trail.col.subject',
    'people.trail.col.change',
    'people.trail.col.reason',
  ] as const satisfies readonly I18nKey[];
  const lines = [header.map((key) => cell(i18n.t(key))).join(';')];
  for (const e of entries) {
    lines.push(
      [text.when(e), text.actor(e), text.roles(e), text.action(e), text.subject(e), text.change(e), text.reason(e)]
        .map(cell)
        .join(';'),
    );
  }
  return BOM + lines.join('\r\n') + '\r\n';
}

/** An exit of the trail ("2027-01-15 · Sarah Kunz") with the day as the pages write it. */
function exitText(text: string): string {
  return text.replace(/^(\d{4})-(\d{2})-(\d{2})/, '$3.$2.$1');
}
