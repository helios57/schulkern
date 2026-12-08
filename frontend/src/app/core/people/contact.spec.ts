import { PhoneKind } from '../../../gen/schulkern/core/v1/people';
import { AuditText } from './audit-text';
import { classListCsv } from './class-list';
import {
  EMPTY_ADDRESS,
  addressErrors,
  addressLine,
  addressOf,
  countries,
  formatAhv,
  formatPhone,
  languages,
  normalizeAhv,
  normalizePhone,
  phonesOf,
  slug,
} from './contact';

/** The key and its parameters, so a test sees which text a value gets. */
const keys = {
  t: (key: string, params?: Readonly<Record<string, string | number>>) =>
    params ? `${key}${JSON.stringify(params)}` : key,
  locale: () => 'de-CH' as const,
};

describe('the contact and statistics data (slice 1A.10)', () => {
  it('turns phone numbers as people write them into E.164, as the server does', () => {
    expect(normalizePhone('079 000 11 22')).toBe('+41790001122');
    expect(normalizePhone('+41 (0)79 000 11 22')).toBe('+41790001122');
    expect(normalizePhone('0041 44 000 33 44')).toBe('+41440003344');
    expect(normalizePhone('0041 (0)79 000 11 22')).toBe('+41790001122');
    expect(normalizePhone('0041790001122')).toBe('+41790001122');
    expect(normalizePhone('+49 30 1234567')).toBe('+49301234567');
    expect(normalizePhone('044 abc')).toBeUndefined();
    expect(normalizePhone('079 000 11')).toBeUndefined();
    expect(normalizePhone('12345')).toBeUndefined();
    expect(formatPhone('+41790001122')).toBe('+41 79 000 11 22');
    expect(formatPhone('+49301234567')).toBe('+49301234567');
    expect(phonesOf({ MOBILE: ' 079 000 11 22 ', PRIVATE: '', WORK: '044 000 33 44' })).toEqual([
      { kind: PhoneKind.PHONE_KIND_MOBILE, number: '079 000 11 22' },
      { kind: PhoneKind.PHONE_KIND_WORK, number: '044 000 33 44' },
    ]);
  });

  it('checks the AHV number by its EAN-13 check digit', () => {
    expect(normalizeAhv('756.1234.5678.97')).toBe('7561234567897');
    expect(normalizeAhv('756 1234 5678 97')).toBe('7561234567897');
    expect(normalizeAhv('756.1234.5678.90')).toBeUndefined();
    expect(normalizeAhv('757.1234.5678.97')).toBeUndefined();
    expect(normalizeAhv('756-1234-5678-97')).toBeUndefined();
    expect(formatAhv('7561234567897')).toBe('756.1234.5678.97');
  });

  it('asks a Type S address for postal code, town and country only once a field is set', () => {
    expect(addressErrors(EMPTY_ADDRESS)).toEqual({});
    expect(addressOf(EMPTY_ADDRESS)).toBeUndefined();
    const noPostalCode = { ...EMPTY_ADDRESS, street: 'Seefeldstrasse', town: 'Zürich', countryCode: 'CH' };
    expect(addressErrors(noPostalCode)).toEqual({ postalCode: 'people.error.postalCode' });
    expect(addressErrors({ ...EMPTY_ADDRESS, postalCode: '8008' })).toEqual({
      town: 'people.error.town',
      countryCode: 'people.error.country',
    });
    const full = {
      street: 'Seefeldstrasse',
      buildingNumber: '42',
      postalCode: '8008',
      town: 'Zürich',
      countryCode: 'CH',
    };
    expect(addressErrors(full)).toEqual({});
    expect(addressLine(addressOf(full), (c) => c)).toBe('Seefeldstrasse 42, 8008 Zürich');
    expect(addressLine({ ...full, street: '', buildingNumber: '', countryCode: 'FR' }, (c) => `[${c}]`)).toBe(
      '8008 Zürich, [FR]',
    );
  });

  it('names countries and languages in the reader language, the Swiss ones first', () => {
    const c = countries('de-CH');
    expect(c[0]).toEqual({ code: 'CH', name: 'Schweiz' });
    expect(c.find((x) => x.code === 'DE')?.name).toBe('Deutschland');
    const l = languages('de-CH');
    expect(l.slice(0, 4).map((x) => x.name)).toEqual(['Deutsch', 'Französisch', 'Italienisch', 'Rätoromanisch']);
    expect(slug('OS 7/8')).toBe('os-7-8');
    expect(slug('3./4. Klasse')).toBe('3-4-klasse');
  });

  it('writes the class list with every guardian and without statistics', () => {
    const csv = classListCsv(keys, [
      {
        firstName: 'Nora',
        lastName: 'Keller',
        birthDate: { year: 2012, month: 3, day: 14 },
        grade: 10,
        className: 'OS 7/8',
        coachName: 'Lukas Meier',
        guardians: [
          {
            name: 'Mirjam Keller',
            email: 'mirjam@example.ch',
            flags: {
              custody: true,
              academicView: true,
              billing: false,
              pickup: false,
              consentAuthority: false,
              infoOnly: false,
            },
            address: {
              street: 'Seefeldstrasse',
              buildingNumber: '42',
              postalCode: '8008',
              town: 'Zürich',
              countryCode: 'CH',
            },
            phones: [{ kind: PhoneKind.PHONE_KIND_MOBILE, number: '+41790001122' }],
          },
        ],
      },
      {
        firstName: 'Lara',
        lastName: 'Wenger',
        birthDate: undefined,
        grade: 9,
        className: 'OS 7/8',
        coachName: 'Petra Lang',
        guardians: [],
      },
    ]);
    const lines = csv.slice(1).trimEnd().split('\r\n');
    expect(csv.startsWith('﻿')).toBe(true);
    expect(lines).toHaveLength(3);
    expect(lines[0]).toContain('"people.export.col.guardian{""n"":1}"');
    expect(lines[1]).toBe(
      '"Keller";"Nora";"14.03.2012";"people.grade.os{""n"":8}";"OS 7/8";"Lukas Meier";"Mirjam Keller";' +
        '"people.flag.custody, people.flag.academicView";"Seefeldstrasse 42, 8008 Zürich";' +
        '"people.phone.MOBILE +41 79 000 11 22";"mirjam@example.ch"',
    );
    expect(lines[2]).toBe('"Wenger";"Lara";"";"people.grade.os{""n"":7}";"OS 7/8";"Petra Lang";"";"";"";"";""');
  });

  it('shows a statistics change with the AHV number only as changed', () => {
    const text = new AuditText(keys);
    expect(text.statistics('sex=F; nationality=CH; ahv_number=CHANGED; curriculum_status=REGULAR')).toBe(
      'people.stats.sex: people.stats.sex.F, people.stats.nationality: Schweiz, people.stats.ahv: people.stats.ahvChanged, ' +
        'people.stats.curriculum: people.stats.curriculum.REGULAR',
    );
    expect(text.statistics('sex=; ahv_number=')).toBe('people.stats.sex: people.none, people.stats.ahv: people.none');
    expect(text.contact('8008 Zürich, CH · MOBILE +41790001122')).toBe(
      '8008 Zürich, CH · people.phone.MOBILE +41 79 000 11 22',
    );
    expect(text.contact('')).toBe('people.none');
    expect(text.classList('{"class":"OS 7/8","rows":12}')).toBe(
      'people.export.audit.class{"name":"OS 7/8"} · people.export.audit.rows.other{"n":12}',
    );
    expect(text.classList('{"query":"kel","status":"INVITED","rows":1}')).toBe(
      'people.export.audit.query{"query":"kel"} · people.status.invited · people.export.audit.rows.one{"n":1}',
    );
    expect(text.classList('nonsense')).toBe('people.export.audit.all · people.export.audit.rows.other{"n":0}');
  });
});
