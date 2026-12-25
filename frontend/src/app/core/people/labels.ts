import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { GuardianFlags, PersonStatus } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import type { ChipTone } from '../../ui/chip';
import type { IconName } from '../../ui/icon';
import type { I18n, I18nKey } from '../i18n/i18n';
import { ownGradeLabels } from '../school';

/** A text with its parameters, for i18n.t(). */
export interface Text {
  key: I18nKey;
  params?: Readonly<Record<string, string | number>>;
}

/**
 * The grade as the school reads it: its own label when the school set one (REQ-CUST-GOV-028), else the
 * built-in one: the playgroup (0), Kindergarten (HarmoS 1–2), "1. Klasse" (3–8), "OS 7" (9–11) and the
 * voluntary 10th school year (12); -1 is a student without a current enrolment.
 */
export function gradeText(grade: number): Text {
  if (grade < 0) return { key: 'people.grade.noGrade' };
  const own = ownGradeLabels().get(grade);
  if (own !== undefined) return { key: 'people.grade.own', params: { label: own } };
  return builtinGradeText(grade);
}

/** The built-in label of a grade in the reader's language, whatever label the school set. */
export function builtinGradeText(grade: number): Text {
  if (grade === 0) return { key: 'people.grade.playgroup' };
  if (grade <= 2) return { key: 'people.grade.kg' };
  if (grade <= 8) return { key: 'people.grade.primary', params: { n: grade - 2 } };
  if (grade <= 11) return { key: 'people.grade.os', params: { n: grade - 2 } };
  return { key: 'people.grade.tenth' };
}

/** The grades 0–12 of every picker and of the settings (HarmoS; 12 is the voluntary 10th year). */
export const GRADES: readonly number[] = [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12];

/** How a status is shown: never colour alone, always icon and word. */
export interface StatusLook {
  key: I18nKey;
  tone: ChipTone;
  icon: IconName;
}

export const STATUS: Readonly<Record<number, StatusLook>> = {
  [PersonStatus.PERSON_STATUS_ACTIVE]: { key: 'people.status.active', tone: 'ok', icon: 'check' },
  [PersonStatus.PERSON_STATUS_INVITED]: { key: 'people.status.invited', tone: 'primary', icon: 'mail' },
  [PersonStatus.PERSON_STATUS_NOT_INVITED]: { key: 'people.status.notInvited', tone: 'accent', icon: 'plus' },
  [PersonStatus.PERSON_STATUS_NO_LOGIN]: { key: 'people.status.noLogin', tone: 'neutral', icon: 'minus' },
  [PersonStatus.PERSON_STATUS_LOCKED]: { key: 'people.status.locked', tone: 'danger', icon: 'lock' },
  [PersonStatus.PERSON_STATUS_UNDELIVERABLE]: { key: 'people.status.undeliverable', tone: 'warn', icon: 'alert' },
  [PersonStatus.PERSON_STATUS_LEFT]: { key: 'people.status.left', tone: 'neutral', icon: 'close' },
};

/** The filter values of the status select, in the order of the board. */
export const STATUS_FILTER: readonly PersonStatus[] = [
  PersonStatus.PERSON_STATUS_ACTIVE,
  PersonStatus.PERSON_STATUS_INVITED,
  PersonStatus.PERSON_STATUS_NOT_INVITED,
  PersonStatus.PERSON_STATUS_NO_LOGIN,
  PersonStatus.PERSON_STATUS_LOCKED,
  PersonStatus.PERSON_STATUS_UNDELIVERABLE,
];

/** The six rights of a guardian, in their fixed order (AGENTS.md §5). */
export const FLAGS: readonly { flag: keyof GuardianFlags; key: I18nKey }[] = [
  { flag: 'custody', key: 'people.flag.custody' },
  { flag: 'academicView', key: 'people.flag.academicView' },
  { flag: 'billing', key: 'people.flag.billing' },
  { flag: 'pickup', key: 'people.flag.pickup' },
  { flag: 'consentAuthority', key: 'people.flag.consentAuthority' },
  { flag: 'infoOnly', key: 'people.flag.infoOnly' },
];

/** The rights of a guardian added by the roster or by hand: custody and academic view (DATA-MODEL §2). */
export const DefaultFlags: GuardianFlags = {
  custody: true,
  academicView: true,
  billing: false,
  pickup: false,
  consentAuthority: false,
  infoOnly: false,
};

/** No right: how the form for a person added by hand starts (REQ-CUST-GOV-010). */
export const NoFlags: GuardianFlags = {
  custody: false,
  academicView: false,
  billing: false,
  pickup: false,
  consentAuthority: false,
  infoOnly: false,
};

/** The rights granted and not granted. */
export function flagKeys(flags: GuardianFlags | undefined): { granted: I18nKey[]; denied: I18nKey[] } {
  const granted: I18nKey[] = [];
  const denied: I18nKey[] = [];
  for (const f of FLAGS) (flags?.[f.flag] ? granted : denied).push(f.key);
  return { granted, denied };
}

/** The label of a field as the server names it (corrections, the audit trail). */
export const FIELD_KEYS: Readonly<Record<string, I18nKey>> = {
  first_name: 'people.field.firstName',
  last_name: 'people.field.lastName',
  birth_date: 'people.field.birthDate',
  email: 'people.field.email',
  // A student's own number (REQ-CUST-GOV-049).
  mobile: 'people.field.mobile',
  // Her real grade and class (REQ-CUST-GOV-069).
  grade: 'people.field.grade',
  class: 'people.field.class',
  locale: 'people.field.language',
  // What a text about the child needs (slice 6B.2, REQ-CUST-GOV-046).
  report_first_name: 'people.report.firstName',
  entered_on: 'people.report.enteredOn',
};

/** The roles of the staff in the order the forms offer them (UJ-17.S9, REQ-CUST-GOV-066); the last three only the school admin gives. */
export const STAFF_ROLES: readonly Role[] = [
  Role.ROLE_TEACHER,
  Role.ROLE_SECRETARY,
  Role.ROLE_CARE_STAFF,
  Role.ROLE_KITCHEN_STAFF,
  Role.ROLE_BUS_DRIVER,
  Role.ROLE_FINANCE_ADMIN,
  Role.ROLE_SCHOOL_ADMIN,
  Role.ROLE_DPO_AUDITOR,
];

/** The languages of v1 with their own names. */
export const LANGUAGES: readonly { locale: string; key: I18nKey }[] = [
  { locale: 'de-CH', key: 'people.language.de-CH' },
  { locale: 'fr-CH', key: 'people.language.fr-CH' },
  { locale: 'it-CH', key: 'people.language.it-CH' },
  { locale: 'en', key: 'people.language.en' },
];

/** The languages a person can get: those the school offers (slice 5A.3). */
export function offeredLanguages(locales: readonly string[]): readonly { locale: string; key: I18nKey }[] {
  return LANGUAGES.filter((l) => locales.includes(l.locale));
}

export function languageKey(locale: string): I18nKey {
  return LANGUAGES.find((l) => l.locale === locale)?.key ?? 'people.language.de-CH';
}

const pad = (n: number) => String(n).padStart(2, '0');

/** dd.MM.yyyy in every locale (FRONTEND-AND-UX §4). */
export function numericDate(day: LocalDate | undefined): string {
  return day ? `${pad(day.day)}.${pad(day.month)}.${day.year}` : '';
}

const ZURICH = new Intl.DateTimeFormat('de-CH', {
  day: '2-digit',
  month: '2-digit',
  year: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
  timeZone: 'Europe/Zurich',
});
const ZURICH_DAY = new Intl.DateTimeFormat('de-CH', {
  day: '2-digit',
  month: '2-digit',
  year: 'numeric',
  timeZone: 'Europe/Zurich',
});

/** "11.01.2027, 08:00" for an instant, in Zurich. */
export function zurichDateTime(at: Date | undefined): string {
  return at ? ZURICH.format(at) : '';
}

/** "11.01.2027" for an instant, in Zurich. */
export function zurichDay(at: Date | undefined): string {
  return at ? ZURICH_DAY.format(at) : '';
}

/** "November 2026" for a day of the month, in a language of the app. */
export function monthYear(locale: string, day: Pick<LocalDate, 'year' | 'month'>): string {
  return new Intl.DateTimeFormat(locale === 'en' ? 'en-CH' : locale, {
    month: 'long',
    year: 'numeric',
    timeZone: 'utc',
  }).format(new Date(Date.UTC(day.year, day.month - 1, 1)));
}

/** Parses "14.03.2012" (also "4.3.2012"); undefined for anything that is no calendar day. */
export function parseDate(text: string): LocalDate | undefined {
  const m = /^\s*(\d{1,2})\.(\d{1,2})\.(\d{4})\s*$/.exec(text);
  if (!m) return undefined;
  const [day, month, year] = [Number(m[1]), Number(m[2]), Number(m[3])];
  const check = new Date(Date.UTC(year, month - 1, day));
  if (check.getUTCFullYear() !== year || check.getUTCMonth() !== month - 1 || check.getUTCDate() !== day)
    return undefined;
  return { year, month, day };
}

/** An email address as the server accepts it: name@domain.tld. */
export function plausibleEmail(text: string): boolean {
  return /^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(text.trim());
}

/** The value of the input, select or textarea an event came from. */
export function value(event: Event): string {
  return (event.target as HTMLInputElement | HTMLSelectElement).value;
}

/** Whether the checkbox an event came from is ticked. */
export function checked(event: Event): boolean {
  return (event.target as HTMLInputElement).checked;
}

/**
 * The one place that turns a stored HarmoS grade into the words the screens use ("5. Klasse", "OS 8", the
 * school's own label): the label only, as lists and the person page show it.
 */
export function gradeLabel(i18n: Pick<I18n, 't'>, grade: number): string {
  const t = gradeText(grade);
  return i18n.t(t.key, t.params);
}

/**
 * The grade on a child's page as the whole team reads it: the school's word with its number in the count of HarmoS, "3. Klasse, 5H"; without the number
 * before and after the compulsory years, and where the school's own word has it already.
 */
export function gradeInCount(i18n: Pick<I18n, 't'>, grade: number): string {
  const own = gradeLabel(i18n, grade);
  return grade < 1 || grade > 11 || own.includes(`${grade}H`) ? own : `${own}, ${grade}H`;
}

/** "9 · OS 7": the number with the label, as every picker and the settings show a grade. */
export function gradePick(i18n: Pick<I18n, 't'>, grade: number): string {
  return `${grade} · ${gradeLabel(i18n, grade)}`;
}

/**
 * The labels of the grades a list shows, each once and in the order given; the number is added only to a
 * label that two shown grades share ("1 · Kindergarten", "2 · Kindergarten"; REQ-CUST-GOV-028).
 */
export function gradeNames(i18n: Pick<I18n, 't'>, grades: readonly number[]): string[] {
  const shown = [...new Set(grades)];
  const labels = shown.map((g) => gradeLabel(i18n, g));
  return shown.map((g, i) =>
    labels.indexOf(labels[i]!) !== labels.lastIndexOf(labels[i]!) ? `${g} · ${labels[i]}` : labels[i]!,
  );
}
