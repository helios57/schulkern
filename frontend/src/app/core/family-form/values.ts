import { PhoneKind } from '../../../gen/schulkern/core/v1/people';
import {
  ChildField,
  ChildFieldKind,
  ChildFieldOption,
  ChildValue,
  ChildWeek,
  FamilyFormBlock,
  FamilyFormReaders,
} from '../../../gen/schulkern/core/v1/family_form';
import { weekdayList } from '../format/weekdays';
import type { I18n, I18nKey } from '../i18n/i18n';
import { Choice, countries, countryName, formatPhone, languageName, languages } from '../people/contact';
import { numericDate } from '../people/labels';

/** What the page needs to name a value: the texts and the language. */
export type Texts = Pick<I18n, 't' | 'locale'>;

/** The sentence that stands with a field of the program, by its code. */
const FIELD_NOTES: Readonly<Record<string, I18nKey>> = { COMMUNE_YEARLY: 'form.note.COMMUNE_YEARLY' };

/** The fields of the program by their key; a field of the school has its own name. */
const FIELD_NAMES: Readonly<Record<string, I18nKey>> = {
  'core.birth_date': 'form.field.birthDate',
  'core.ahv_number': 'form.field.ahv',
  'core.nationalities': 'form.field.nationalities',
  'core.languages': 'form.field.languages',
  'core.commune': 'form.field.commune',
  'core.own_contact': 'form.field.ownContact',
  'core.contacts': 'form.field.contacts',
  'comm.phones': 'form.field.phones',
  'schedules.week': 'form.field.week',
  'meals.lunch': 'form.field.lunch',
  'health.important': 'form.field.important',
  'health.diagnoses': 'form.field.diagnoses',
  'form.travelcard': 'form.field.travelcard',
  'form.skills': 'form.field.skills',
};

const BLOCK_NAMES: Readonly<Record<string, I18nKey>> = {
  PERSONAL: 'form.block.PERSONAL',
  OWN_CONTACT: 'form.block.OWN_CONTACT',
  CONTACTS: 'form.block.CONTACTS',
  PHONES: 'form.block.PHONES',
  HALF_DAYS: 'form.block.HALF_DAYS',
  LUNCH: 'form.block.LUNCH',
  TRAVELCARD: 'form.block.TRAVELCARD',
  IMPORTANT: 'form.block.IMPORTANT',
  DIAGNOSES: 'form.block.DIAGNOSES',
  SKILLS: 'form.block.SKILLS',
};

/** Who reads what a family answers in a block of the program; the phone list says it with its text. */
const READERS: Readonly<Record<string, I18nKey>> = {
  PERSONAL: 'form.readers.PERSONAL',
  OWN_CONTACT: 'form.readers.STAFF',
  CONTACTS: 'form.readers.CONTACTS',
  HALF_DAYS: 'form.readers.HALF_DAYS',
  LUNCH: 'form.readers.LUNCH',
  TRAVELCARD: 'form.readers.TEACHERS',
  IMPORTANT: 'form.readers.IMPORTANT',
  DIAGNOSES: 'form.readers.DIAGNOSES',
  SKILLS: 'form.readers.TEACHERS',
};

const OPTION_NAMES: Readonly<Record<string, I18nKey>> = {
  GA: 'form.option.GA',
  HALF_FARE: 'form.option.HALF_FARE',
  NONE: 'form.option.NONE',
};

export const MENUS: readonly { menu: string; key: I18nKey }[] = [
  { menu: 'STANDARD', key: 'form.menu.STANDARD' },
  { menu: 'VEGETARIAN', key: 'form.menu.VEGETARIAN' },
  { menu: 'VEGAN', key: 'form.menu.VEGAN' },
];

export const PHONE_NAMES: readonly { kind: PhoneKind; key: I18nKey }[] = [
  { kind: PhoneKind.PHONE_KIND_MOBILE, key: 'form.phone.MOBILE' },
  { kind: PhoneKind.PHONE_KIND_PRIVATE, key: 'form.phone.PRIVATE' },
  { kind: PhoneKind.PHONE_KIND_WORK, key: 'form.phone.WORK' },
];

export function fieldName(i18n: Texts, field: ChildField | undefined): string {
  const key = FIELD_NAMES[field?.key ?? ''];
  return field?.name || (key ? i18n.t(key) : '');
}

export function fieldNote(i18n: Texts, field: Pick<ChildField, 'note'>): string {
  const key = FIELD_NOTES[field.note];
  return key ? i18n.t(key) : '';
}

export function blockName(i18n: Texts, block: Pick<FamilyFormBlock, 'builtin' | 'title'> | undefined): string {
  const key = BLOCK_NAMES[block?.builtin ?? ''];
  return block?.title || (key ? i18n.t(key) : '');
}

/** Who reads the answers to a block, "" where its own text says it. */
export function readersOf(i18n: Texts, block: Pick<FamilyFormBlock, 'builtin' | 'readers'> | undefined): string {
  const teachers = block?.readers === FamilyFormReaders.FAMILY_FORM_READERS_TEACHERS;
  const key = block?.builtin ? READERS[block.builtin] : teachers ? 'form.readers.TEACHERS' : 'form.readers.OFFICE';
  return key ? i18n.t('form.readers', { who: i18n.t(key) }) : '';
}

export function optionName(i18n: Texts, option: ChildFieldOption): string {
  const key = OPTION_NAMES[option.builtin];
  return option.name || (key ? i18n.t(key) : '');
}

/** The half-days of a week: is the child there in the morning (0 Monday), and in the afternoon? */
export const morning = (week: ChildWeek, day: number) => week.halfDays[day] === '1';
export const afternoon = (week: ChildWeek, day: number) => week.halfDays[day + 5] === '1';
/** The midday: with both half-days by itself, with one when it is added. */
export const midday = (week: ChildWeek, day: number) =>
  (morning(week, day) && afternoon(week, day)) || week.middays[day] === '1';

export type WeekPart = 'morning' | 'midday' | 'afternoon';

export const WEEK_PARTS: readonly { part: WeekPart; key: I18nKey; there: (week: ChildWeek, day: number) => boolean }[] =
  [
    { part: 'morning', key: 'form.week.morning', there: morning },
    { part: 'midday', key: 'form.week.midday', there: midday },
    { part: 'afternoon', key: 'form.week.afternoon', there: afternoon },
  ];

/** Turns a part of a day on or off; an added midday goes with the last half-day, and is no addition any more beside both. */
export function togglePart(week: ChildWeek, day: number, part: WeekPart): ChildWeek {
  const flip = (bits: string, i: number) => bits.slice(0, i) + (bits[i] === '1' ? '0' : '1') + bits.slice(i + 1);
  if (part === 'midday') {
    return morning(week, day) === afternoon(week, day) ? week : { ...week, middays: flip(week.middays, day) };
  }
  const halfDays = flip(week.halfDays, part === 'morning' ? day : day + 5);
  const next = { ...week, halfDays };
  if (week.middays[day] === '1' && morning(next, day) === afternoon(next, day)) {
    return { ...next, middays: flip(week.middays, day) };
  }
  return next;
}

export const isCountries = (field: Pick<ChildField, 'key'>) => field.key === 'core.nationalities';

export function codeName(field: Pick<ChildField, 'key'>, locale: string): (code: string) => string {
  return (code) => (isCountries(field) ? countryName(code, locale) : languageName(code, locale));
}

/** Every country or language with its name: the same choices as on the page where the office edits a child. */
export function allCodes(field: Pick<ChildField, 'key'>, locale: string): Choice[] {
  return isCountries(field) ? countries(locale) : languages(locale);
}

/** What a value holds, by its kind; undefined for a question nobody has answered. */
export type Held = NonNullable<ChildValue['value']>;

/** Whether a value says anything. No is an answer. */
export function answered(value: ChildValue | undefined): boolean {
  const v = value?.value;
  switch (v?.$case) {
    case undefined:
      return false;
    case 'text':
      return v.text !== '';
    case 'codes':
      return v.codes.codes.length > 0;
    case 'contacts':
      return v.contacts.contacts.length > 0;
    case 'ownContact':
      return !!v.ownContact.address || v.ownContact.phones.length > 0;
    case 'phones':
      return v.phones.phones.length > 0;
    case 'lunch':
      return v.lunch.weekdays.length > 0;
    default:
      return true;
  }
}

/** A value as the lines that a page shows; none for nothing. */
export function linesOf(i18n: Texts, field: ChildField, value: ChildValue | undefined): string[] {
  const v = value?.value;
  if (!v || !answered(value)) return [];
  const locale = i18n.locale();
  switch (v.$case) {
    case 'text': {
      if (field.kind !== ChildFieldKind.CHILD_FIELD_KIND_CHOICE) return v.text.split('\n');
      const option = field.options.find((o) => o.id === v.text);
      return option ? [optionName(i18n, option)] : [];
    }
    case 'yesNo':
      return [i18n.t(v.yesNo ? 'form.yes' : 'form.no')];
    case 'day':
      return [numericDate(v.day)];
    case 'codes':
      return [v.codes.codes.map(codeName(field, locale)).join(', ')];
    case 'contacts':
      return v.contacts.contacts.map((c, i) =>
        [
          `${i + 1}. ${c.name}`,
          c.relationship || (c.guardian ? i18n.t('form.contact.guardian') : ''),
          ...c.phones.map(formatPhone),
          c.email,
          c.pickup ? i18n.t('form.contact.pickup') : '',
        ]
          .filter(Boolean)
          .join(' · '),
      );
    case 'ownContact': {
      const a = v.ownContact.address;
      const address = a
        ? [`${a.street} ${a.buildingNumber}`.trim(), `${a.postalCode} ${a.town}`.trim(), a.countryCode]
        : [];
      const phones = v.ownContact.phones.map((p) => {
        const name = PHONE_NAMES.find((k) => k.kind === p.kind);
        return `${name ? i18n.t(name.key) + ': ' : ''}${formatPhone(p.number)}`;
      });
      return [address.filter(Boolean).join(', '), ...phones].filter(Boolean);
    }
    case 'phones':
      return v.phones.phones.map((p) => `${p.label}: ${formatPhone(p.number)}`);
    case 'week': {
      const week = v.week;
      return WEEK_PARTS.filter((p) => p.part !== 'midday' || !!week.middays).map((p) => {
        const days = [0, 1, 2, 3, 4].filter((d) => p.there(week, d)).map((d) => d + 1);
        return `${i18n.t(p.key)}: ${days.length ? weekdayList(days, locale) : '–'}`;
      });
    }
    case 'lunch': {
      const menu = MENUS.find((m) => m.menu === v.lunch.menu);
      return [`${weekdayList(v.lunch.weekdays, locale)}${menu ? ' · ' + i18n.t(menu.key) : ''}`];
    }
  }
}
