import { Type, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  GetPhoneEntriesResponse,
  GetPhoneListResponse,
  GetSchoolPhoneListResponse,
  PhoneListPer,
  PhoneListPupil,
} from '../../../gen/schulkern/comm/v1/phone_list';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { ListsApi } from '../../core/lists/lists.api';
import { listsDictionary } from '../../core/lists/lists.i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { commDictionary } from './comm.i18n';
import { PhoneHint } from './phone-hint';
import { PhoneListPage } from './phone-list.page';
import { found } from './phone-rows';
import { PhoneApi, Release } from './phone.api';
import { SchoolPhoneListPage } from './school-phone-list.page';

// *Telefonnummern zum Abmachen* around a stubbed API (slice 9B.8; REQ-CUST-COMM-017, -019): what the pages do when a call refuses, and the texts for a school
// with one site or a list for each class.

const pupil = (name: string, levelId: string, ...numbers: string[]) =>
  PhoneListPupil.fromPartial({
    studentId: name,
    firstName: name.split(' ')[0],
    lastName: name.split(' ')[1],
    levelId,
    siteId: 's',
    className: `Klasse ${levelId}`,
    numbers: numbers.map((number) => ({ label: 'Mami', number })),
  });

class School {
  readonly changes = signal(0);
  per = PhoneListPer.PHONE_LIST_PER_LEVEL;
  entry = { id: 'e1', label: 'Mami', number: '+41790001122', version: 1n, byOffice: true, new: true, by: 'Andrea' };
  site = '';
  readonly calls: unknown[] = [];
  refuses: Error | undefined;
  refusesList: Error | undefined;

  private answer<T>(value: T): Promise<T> {
    return this.refuses ? Promise.reject(this.refuses) : Promise.resolve(value);
  }

  list(listId: string) {
    this.calls.push(['list', listId]);
    if (this.refusesList && (listId || !this.site)) return Promise.reject(this.refusesList);
    return Promise.resolve(
      GetPhoneListResponse.fromPartial({
        offered: true,
        groups: [
          { id: 'g1', name: 'Mittelstufe', site: this.site, children: ['Leo'] },
          { id: 'g2', name: '', site: this.site, children: ['Nora'] },
        ],
        listId: listId || 'g1',
        pupils: [pupil('Leo Keller', 'm', '+41790001122')],
        byPhone: true,
      }),
    );
  }

  entries() {
    return Promise.resolve(
      GetPhoneEntriesResponse.fromPartial({
        offered: true,
        textVersion: 2,
        most: 3,
        per: this.per,
        children: [
          {
            studentId: 'leo',
            firstName: 'Leo',
            name: 'Leo Keller',
            site: this.site,
            group: 'M',
            entries: [this.entry],
          },
        ],
      }),
    );
  }

  school() {
    return this.answer(
      GetSchoolPhoneListResponse.fromPartial({
        offered: true,
        head: {
          levels: [
            { id: 'u', name: 'Unterstufe' },
            { id: 'm', name: 'Mittelstufe' },
          ],
        },
        pupils: [
          pupil('Leo Keller', 'm', '+41790001122'),
          pupil('Mia Frei', 'u', '+41790001123'),
          pupil('Ben Wyss', 'u'),
        ],
        canEnter: true,
        per: this.per,
      }),
    );
  }

  save(r: Release) {
    this.calls.push(['save', r.label, r.entry?.version, r.textVersion, r.per]);
    return this.answer(undefined);
  }

  remove = (id: string) => (this.calls.push(['remove', id]), this.answer(undefined));
  confirm = (entries: unknown) => (this.calls.push(['confirm', entries]), this.answer(undefined));
  pdf = (r: unknown) => (this.calls.push(['pdf', r]), Promise.reject(new Error('no file in this test')));
}

async function settle(f: ComponentFixture<unknown>): Promise<void> {
  for (let round = 0; round < 4; round++) {
    f.detectChanges();
    await f.whenStable();
    for (let tick = 0; tick < 5; tick++) await Promise.resolve();
  }
}

async function render<T>(page: Type<T>, school: School, role = Role.ROLE_GUARDIAN) {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: SessionStore, useValue: { view: signal(role) } },
      { provide: PhoneApi, useValue: school },
      { provide: ListsApi, useValue: { choose: () => Promise.resolve() } },
    ],
  });
  if ((page as unknown) === PhoneHint)
    TestBed.overrideComponent(PhoneHint, { set: { providers: [{ provide: PhoneApi, useValue: school }] } });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('comm', commDictionary);
  await i18n.register('lists', listsDictionary);
  const f = TestBed.createComponent(page);
  // A part that registers its own texts is there once they are.
  await i18n.register('comm', commDictionary);
  await settle(f);
  const all = (id: string) => [
    ...(f.nativeElement as HTMLElement).querySelectorAll<HTMLInputElement>(`[data-e2e="${id}"]`),
  ];
  const text = (id: string) => all(id).map((e) => e.textContent!.replace(/\s+/g, ' ').trim());
  const click = async (id: string, at = 0) => {
    all(id)[at]!.click();
    await settle(f);
  };
  const type = async (id: string, value: string) => {
    const e = all(id)[0]!;
    e.value = value;
    e.dispatchEvent(new Event(e.tagName === 'SELECT' ? 'change' : 'input'));
    await settle(f);
  };
  return { all, text, click, type, settle: () => settle(f) };
}

describe('the phone numbers of the parents', () => {
  it('finds a child by any part of both names, without accents', () => {
    const jose = PhoneListPupil.fromPartial({ firstName: 'José', lastName: 'Müller' });
    expect(['jose', 'mul jos', ' MÜLLER ', ''].map((t) => found(jose, t))).toEqual([true, true, true, true]);
    expect(found(jose, 'jose keller')).toBe(false);
  });

  it('names the site only when there are several, and the class when a list is for one', async () => {
    const school = new School();
    const p = await render(PhoneListPage, school);
    expect(p.text('phones.title')).toEqual(['Telefonnummern zum Abmachen – Mittelstufe']);
    expect(p.text('phones.group')).toEqual(['Mittelstufe (Leo)', 'ohne Stufe (Nora)']);
    expect(p.text('phones.byPhone')).toEqual(['Zu dieser Liste gibt dir die Schule telefonisch Auskunft.']);
    await p.click('phones.add');
    expect(p.text('phones.form.text')[0]).toContain('die Eltern der Stufe M, die Lehrpersonen');
    school.per = PhoneListPer.PHONE_LIST_PER_CLASS;
    school.site = 'Lernwil';
    school.changes.update((n) => n + 1);
    await p.settle();
    await p.click('phones.form.cancel');
    await p.click('phones.add');
    expect(p.text('phones.form.text')[0]).toContain('die Eltern der Klasse M am Standort Lernwil');
    expect(p.text('phones.title')).toEqual(['Telefonnummern zum Abmachen – Standort Lernwil, Mittelstufe']);
  });

  it('keeps what was typed and says why, and saves the entry as it is now after a change of somebody else', async () => {
    const school = new School();
    const p = await render(PhoneListPage, school);
    await p.click('phones.own.change');
    await p.type('phones.form.label', '');
    await p.click('phones.form.save');
    expect(school.calls.filter((c) => (c as unknown[])[0] === 'save')).toEqual([]);
    await p.type('phones.form.label', 'Mama');
    const { FAILED_PRECONDITION, INVALID_ARGUMENT, ALREADY_EXISTS, NOT_FOUND, ABORTED } = GrpcStatus;
    for (const [error, says] of [
      [new Error('offline'), 'Das hat nicht geklappt'],
      [new GrpcError(FAILED_PRECONDITION, 'restricted'), 'Diese Nummer kann nicht auf die Liste.'],
      [new GrpcError(FAILED_PRECONDITION, 'full'), 'Mehr als 3 Nummern'],
      [new GrpcError(INVALID_ARGUMENT, 'number'), 'Bitte eine Telefonnummer eingeben'],
      [new GrpcError(ALREADY_EXISTS, 'number'), 'steht für dieses Kind schon da'],
      [new GrpcError(NOT_FOUND, 'entry'), 'schon zurückgezogen'],
      [new GrpcError(ABORTED, 'stale'), 'inzwischen geändert'],
    ] as const) {
      school.refuses = error;
      await p.click('phones.form.save');
      expect(p.text('phones.problem')[0]).toMatch(error.message === 'offline' ? /\S/ : new RegExp(says));
      expect(p.all('phones.form.label')[0]!.value).toBe('Mama');
    }
    expect(school.calls.at(-3)).toEqual(['save', 'Mama', 1n, 2, PhoneListPer.PHONE_LIST_PER_LEVEL]);
    school.refuses = undefined;
    school.entry = { ...school.entry, version: 2n };
    school.changes.update((n) => n + 1);
    await p.settle();
    await p.click('phones.form.save');
    expect(school.calls).toContainEqual(['save', 'Mama', 2n, 2, PhoneListPer.PHONE_LIST_PER_LEVEL]);
    expect(p.all('phones.form')).toHaveLength(0);
  });

  it('opens her first list when the chosen one is not hers any more, and says when there is none', async () => {
    const school = new School();
    school.site = 'Lernwil';
    const p = await render(PhoneListPage, school);
    school.refusesList = new GrpcError(GrpcStatus.PERMISSION_DENIED, 'list');
    await p.click('phones.group', 1);
    expect(school.calls.filter((c) => (c as unknown[])[0] === 'list').at(-1)).toEqual(['list', '']);
    expect(p.text('phones.title')[0]).toContain('Mittelstufe');
    school.site = '';
    school.changes.update((n) => n + 1);
    await p.settle();
    await p.click('phones.title');
    expect(p.text('phones.nobody')[0]).toContain('Für dich gibt es keine Liste.');
    expect(p.all('phones.pupil')).toHaveLength(0);
    await TestBed.inject(I18n).use('de-CH');
  });

  it('has the lists of the school by level or by class, and the office alone the entering', async () => {
    const school = new School();
    const p = await render(SchoolPhoneListPage, school, Role.ROLE_SECRETARY);
    expect(p.text('phones.section.name')).toEqual(['Unterstufe', 'Mittelstufe']);
    expect(p.text('phones.pupil.name')).toEqual(['Mia Frei', 'Leo Keller']);
    await p.type('phones.search', 'zzz');
    expect(p.text('phones.empty')).toEqual(['Niemand gefunden.']);
    await p.type('phones.search', '');
    school.per = PhoneListPer.PHONE_LIST_PER_CLASS;
    school.changes.update((n) => n + 1);
    await p.settle();
    await p.click('phones.pdf');
    expect(p.text('phones.section.name')).toEqual(['Klasse u', 'Klasse m']);
    expect(school.calls.at(-1)).toEqual(['pdf', { listId: '', siteId: '', levelId: '' }]);
    expect(p.all('phones.notPrinted')).toHaveLength(1);
    await p.type('phones.office.child', 'Ben Wyss');
    await p.click('phones.add');
    await p.type('phones.form.label', 'Papi');
    await p.type('phones.form.number', '079 000 11 24');
    await p.click('phones.form.save');
    expect(p.all('phones.form.notAgreed')).toHaveLength(1);
    await p.click('phones.form.agreed');
    await p.click('phones.form.save');
    expect(school.calls.at(-1)).toEqual(['save', 'Papi', undefined, 2, PhoneListPer.PHONE_LIST_PER_CLASS]);
  });

  it('tells a guardian what the office entered until she confirms it', async () => {
    const school = new School();
    const p = await render(PhoneHint, school);
    expect(p.text('phones.hint.child')).toEqual(['Leo Keller: Mami +41 79 000 11 22']);
    school.refuses = new Error('offline');
    await p.click('phones.hint.ok');
    expect(p.all('phones.hint')).toHaveLength(1);
    school.refuses = undefined;
    school.entry = { ...school.entry, new: false };
    await p.click('phones.hint.ok');
    expect(p.all('phones.hint')).toHaveLength(0);
    // What she has read, not whatever there is by now.
    expect(school.calls.at(-1)).toEqual(['confirm', [{ id: 'e1', version: 1n }]]);
  });
});
