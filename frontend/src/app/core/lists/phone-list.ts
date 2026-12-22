import type { ContactPerson, PhoneListChild } from '../../../gen/schulkern/core/v1/lists';
import { PhoneKind } from '../../../gen/schulkern/core/v1/people';
import { addressLine, formatPhone } from '../people/contact';
import { numericDate } from '../people/labels';

/** The columns of the telephone list that can be searched and sorted (REQ-CUST-GOV-049; UJ-17.S121). */
export const COLUMNS = ['name', 'birth', 'class', 'role', 'private', 'work', 'mobile', 'email', 'address'] as const;
export type Column = (typeof COLUMNS)[number];

/** A phone number to show and to call. */
export interface Call {
  readonly href: string;
  readonly text: string;
}

export interface HomeRow {
  /** The first names of the guardians who live there, only when the child has several homes. */
  readonly who: string;
  readonly address: string;
}

export interface PersonRow {
  readonly id: string;
  readonly role: string;
  readonly name: string;
  readonly noCustody: boolean;
  readonly private: readonly Call[];
  readonly work: readonly Call[];
  readonly mobile: readonly Call[];
  readonly email: string;
}

/** A child as the page shows her, with what the search and the sorting read. */
export interface ChildRow {
  readonly id: string;
  readonly name: string;
  readonly facts: string;
  readonly siteId: string;
  readonly levelId: string;
  readonly private: readonly Call[];
  readonly mobile: readonly Call[];
  readonly emails: readonly string[];
  readonly homes: readonly HomeRow[];
  readonly notTo: readonly string[];
  readonly own: boolean;
  readonly persons: readonly PersonRow[];
  /** The folded text of each column, and the numbers of it in digits. */
  readonly text: Readonly<Record<Column, string>>;
  readonly numbers: Readonly<Partial<Record<Column, readonly string[]>>>;
  /** What each column is sorted by, '' for nothing. */
  readonly sort: Readonly<Record<Column, string>>;
}

/** Letters that no accent makes: "Łukasz" is found with "lukasz", "Yıldız" with "yildiz". */
const PLAIN: Readonly<Record<string, string>> = { đ: 'd', ł: 'l', ı: 'i', ø: 'o', æ: 'ae', œ: 'oe', '\u00df': 'ss' };

/** Text without accents and capital letters: "Zürich" is found with "zurich". */
export function fold(text: string): string {
  return text
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[đłıøæœ\u00df]/g, (c) => PLAIN[c]!)
    .replace(/\s+/g, ' ')
    .trim();
}

/**
 * The digits to look for when somebody typed a phone number or a part of one, '' for any other text. "+41 (0)79 …", "0041 79 …" and "079 …"
 * are the same number: the country code stays, a national 0 after it goes.
 */
export function phoneQuery(text: string): string {
  // A number copied from a letter or a website has its own spaces and hyphens, and "(0)" for whoever calls at home.
  const typed = text
    .replace(/[\s\u2000-\u200b\u202f]/g, ' ')
    .replace(/[\u2010-\u2015\u2212]/g, '-')
    .trim();
  if (!/^\+?[0-9 .\-/()']+$/.test(typed)) return '';
  const abroad = typed.replace(/^((?:\+|00)[0-9 ]+)\( ?0 ?\)/, '$1');
  const digits = (abroad.startsWith('+') ? '+' : '') + abroad.replace(/[^0-9]/g, '');
  if (digits.replace('+', '').length < 3) return '';
  return digits
    .replace(/^(\+|00)410/, '41')
    .replace(/^00/, '')
    .replace('+', '');
}

/** Whether a number in E.164 holds the digits: as it is written abroad, and at home with the national 0. */
export function numberHas(e164: string, digits: string): boolean {
  const abroad = e164.replace('+', '');
  const home = abroad.startsWith('41') ? '0' + abroad.slice(2) : '';
  // A national number of another country is typed with its 0, which E.164 does not have.
  const other = !home && digits.length > 5 && digits.startsWith('0') ? digits.slice(1) : digits;
  return abroad.includes(other) || home.includes(digits);
}

const calls = (numbers: readonly string[]): Call[] => numbers.map((n) => ({ href: `tel:${n}`, text: formatPhone(n) }));

const ofKind = (p: ContactPerson, kind: PhoneKind) => p.phones.filter((n) => n.kind === kind).map((n) => n.number);

/** "Mirjam" beside Leo Keller, "Verena Muster" beside Mael Wyss: the last name only when it is another one than the child's. */
export function besideName(p: ContactPerson, childLastName: string): string {
  return p.lastName && fold(p.lastName) !== fold(childLastName) ? `${p.firstName} ${p.lastName}` : p.firstName;
}

/** The rows of the list, once per answer: the search reads texts that are ready. */
export function childRows(children: readonly PhoneListChild[], country: (code: string) => string): ChildRow[] {
  return children.map((c) => {
    const persons = c.persons.map((p) => ({
      id: p.id,
      role: p.role,
      name: besideName(p, c.lastName),
      noCustody: p.noCustody,
      private: calls(ofKind(p, PhoneKind.PHONE_KIND_PRIVATE)),
      work: calls(ofKind(p, PhoneKind.PHONE_KIND_WORK)),
      mobile: calls(ofKind(p, PhoneKind.PHONE_KIND_MOBILE)),
      email: p.email,
    }));
    const homes = c.homes
      .map((h) => ({
        who: c.homes.length > 1 ? h.guardians.join(', ') : '',
        address: addressLine(h.address, country),
        town: h.address?.town ?? '',
      }))
      .filter((h) => h.address);
    const shared = [...new Set(c.homes.flatMap((h) => h.phones))];
    const birth = numericDate(c.birthDate);
    const of = (kind: PhoneKind) => c.persons.flatMap((p) => ofKind(p, kind));
    const numbers = {
      private: [...shared, ...of(PhoneKind.PHONE_KIND_PRIVATE)],
      work: of(PhoneKind.PHONE_KIND_WORK),
      mobile: [c.mobile, ...of(PhoneKind.PHONE_KIND_MOBILE)].filter(Boolean),
    };
    const emails = [...c.emails, ...c.persons.map((p) => p.email)].filter(Boolean);
    const text = {
      name: [c.firstName, c.lastName, ...c.persons.map((p) => `${p.firstName} ${p.lastName}`)].join(' '),
      birth,
      class: c.className,
      role: c.persons.map((p) => p.role).join(' '),
      private: '',
      work: '',
      mobile: '',
      email: emails.join(' '),
      address: homes.map((h) => h.address).join(' '),
    };
    return {
      id: c.studentId,
      name: `${c.lastName} ${c.firstName}`,
      facts: [birth, c.className].filter(Boolean).join(' · '),
      siteId: c.siteId,
      levelId: c.levelId,
      private: calls(shared),
      mobile: calls(c.mobile ? [c.mobile] : []),
      emails: c.emails,
      homes,
      notTo: c.notTo,
      own: c.ownChild,
      persons,
      text: Object.fromEntries(COLUMNS.map((k) => [k, fold(text[k])])) as Record<Column, string>,
      numbers,
      sort: {
        name: `${c.lastName} ${c.firstName}`,
        birth: birth ? birth.split('.').reverse().join('-') : '',
        class: c.className,
        role: c.persons[0]?.role ?? '',
        private: numbers.private[0] ?? '',
        work: numbers.work[0] ?? '',
        mobile: numbers.mobile[0] ?? '',
        email: emails[0] ?? '',
        address: homes[0] ? `${homes[0].town} ${homes[0].address}` : '',
      },
    };
  });
}

/** What somebody searches for, in one column or ('') in all of them. */
export interface Search {
  readonly text: string;
  readonly column: Column | '';
}

/** The children whom the search finds: every word stands in the column, or the number typed is one of its numbers. */
export function found(rows: readonly ChildRow[], search: Search): readonly ChildRow[] {
  const words = fold(search.text).split(' ').filter(Boolean);
  if (words.length === 0) return rows;
  const digits = phoneQuery(search.text);
  const columns = search.column ? [search.column] : COLUMNS;
  return rows.filter((r) => {
    if (digits && columns.some((c) => r.numbers[c]?.some((n) => numberHas(n, digits)))) return true;
    const text = columns.map((c) => r.text[c]).join(' ');
    return words.every((w) => text.includes(w));
  });
}

/** Sorted by a column; whoever has nothing there comes last in both directions, and equal ones by name. */
export function sorted(rows: readonly ChildRow[], column: Column, down: boolean, locale: string): ChildRow[] {
  const by = new Intl.Collator(locale, { numeric: true });
  const sign = down ? -1 : 1;
  return [...rows].sort((a, b) => {
    const [x, y] = [a.sort[column], b.sort[column]];
    if (!x !== !y) return x ? -1 : 1;
    return sign * by.compare(x, y) || by.compare(a.sort.name, b.sort.name);
  });
}
