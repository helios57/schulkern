import { Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { of } from 'rxjs';
import { vi } from 'vitest';
import {
  ChildField,
  ChildFieldKind,
  ChildValue,
  ChildWeek,
  FamilyFormReaders,
  GetFamilyFormChangesResponse,
  GetFamilyFormCheckResponse,
  GetFamilyFormResponse,
  GetFamilyFormSettingsResponse,
  SaveFamilyFormAnswerRequest,
} from '../../../gen/schulkern/core/v1/family_form';
import { PhoneKind } from '../../../gen/schulkern/core/v1/people';
import { StepUp, StepUpCancelled } from '../auth/step-up';
import { I18n } from '../i18n/i18n';
import { settingsDictionary } from '../settings/settings.i18n';
import { FormChangesPage } from './changes.page';
import { FormCheckPage, remindDays } from './check.page';
import { ChildDataCard } from './data-card';
import { FormApi } from './form.api';
import { formDictionary } from './form.i18n';
import { FamilyFormPage } from './form.page';
import { FormSettingsPage } from './form-settings.page';
import { problemKey } from './problems';
import { ValueEdit } from './value-edit';
import { allCodes, answered, linesOf, togglePart } from './values';

const Kind = ChildFieldKind;
const refusal = (code: GrpcStatus, message: string) => new GrpcError(code, message);
const text = (t: string): ChildValue => ({ value: { $case: 'text', text: t } });
const field = (key: string, kind = Kind.CHILD_FIELD_KIND_TEXT, more: Partial<ChildField> = {}) =>
  ChildField.fromPartial({ key, kind, ...more });

async function render<T>(
  component: Type<T>,
  api: Record<string, unknown>,
  inputs: Record<string, unknown> = {},
  more: Record<string, unknown> = {},
) {
  const changed = signal<{ studentId: string } | null>(null);
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      {
        provide: ActivatedRoute,
        useValue: { paramMap: of(convertToParamMap({ id: 'leo', ...(more['params'] as object) })) },
      },
      { provide: StepUp, useValue: { run: more['stepUp'] ?? ((command: () => Promise<unknown>) => command()) } },
      { provide: FormApi, useValue: { changed, ...api } },
    ],
  });
  if (component === (ChildDataCard as unknown))
    TestBed.overrideComponent(ChildDataCard, {
      set: { providers: [{ provide: FormApi, useValue: { changed, ...api } }] },
    });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('form', formDictionary);
  await i18n.register('settings', settingsDictionary);
  const fixture = TestBed.createComponent(component);
  for (const [name, value] of Object.entries(inputs)) fixture.componentRef.setInput(name, value);
  const el: HTMLElement = fixture.nativeElement;
  const settle = async () => {
    for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
  };
  // The card on the page of a child brings its texts itself.
  await i18n.register('form', formDictionary);
  await settle();
  const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  const put = async (id: string, value: string, event: string, i: number) => {
    const input = all(id)[i] as HTMLInputElement;
    input.value = value;
    input.dispatchEvent(new Event(event));
    await settle();
  };
  return {
    i18n,
    changed,
    settle,
    all,
    page: fixture.componentInstance,
    texts: (id: string) => all(id).map((e) => e.textContent?.replace(/\s+/g, ' ').trim() ?? ''),
    click: async (id: string, i = 0) => {
      all(id)[i]!.click();
      await settle();
    },
    type: (id: string, value: string, i = 0) => put(id, value, 'input', i),
    choose: (id: string, value: string, i = 0) => put(id, value, 'change', i),
  };
}

beforeEach(() => vi.spyOn(console, 'warn').mockImplementation(() => undefined));

describe('the values of a child', () => {
  const week = (halfDays: string, middays: string): ChildWeek => ({ halfDays, middays });

  it('a midday goes with the last half-day beside it, and is no addition beside both', () => {
    // Monday morning with the midday.
    let w = togglePart(week('1000000000', '00000'), 0, 'midday');
    expect(w.middays).toBe('10000');
    w = togglePart(w, 0, 'afternoon');
    expect(w).toEqual(week('1000010000', '00000'));
    // Both half-days, or none: there is nothing to choose.
    expect(togglePart(w, 0, 'midday')).toEqual(w);
    expect(togglePart(week('1000000000', '10000'), 0, 'morning')).toEqual(week('0000000000', '00000'));
  });

  it('every kind reads as lines, and nothing as none', async () => {
    const { i18n } = await render(ChildDataCard, { data: () => Promise.resolve([]) }, { studentId: 'leo' });
    const lines = (f: ChildField, value: ChildValue['value']) => linesOf(i18n, f, { value });
    expect(lines(field('form.skills'), { $case: 'text', text: 'Backen\nHolz' })).toEqual(['Backen', 'Holz']);
    const choice = field('form.travelcard', Kind.CHILD_FIELD_KIND_CHOICE, {
      options: [{ id: '1', name: '', builtin: 'HALF_FARE' }],
    });
    expect(lines(choice, { $case: 'text', text: '1' })).toEqual(['Halbtax']);
    expect(lines(choice, { $case: 'text', text: 'gone' })).toEqual([]);
    expect(lines(field('x', Kind.CHILD_FIELD_KIND_YES_NO), { $case: 'yesNo', yesNo: false })).toEqual(['Nein']);
    expect(lines(field('core.languages'), { $case: 'codes', codes: { codes: ['de', 'it'] } })).toEqual([
      'Deutsch, Italienisch',
    ]);
    expect(lines(field('schedules.week'), { $case: 'week', week: week('1100010000', '01000') })).toEqual([
      'Vormittag: Mo, Di',
      'Mittag: Mo, Di',
      'Nachmittag: Mo',
    ]);
    expect(lines(field('meals.lunch'), { $case: 'lunch', lunch: { weekdays: [1], menu: 'VEGAN' } })).toEqual([
      'Mo · Vegan',
    ]);
    const phones = [{ kind: PhoneKind.PHONE_KIND_MOBILE, number: '+41790001122' }];
    const address = { street: 'Dorfweg', buildingNumber: '3', postalCode: '9998', town: 'Lernwil', countryCode: 'CH' };
    expect(
      lines(field('core.own_contact'), { $case: 'ownContact', ownContact: { address, phones } }).map((l) =>
        l.replace(/\s/g, ' '),
      ),
    ).toEqual(['Dorfweg 3, 9998 Lernwil, CH', 'Mobile: +41 79 000 11 22']);
    expect(answered({ value: { $case: 'yesNo', yesNo: false } })).toBe(true);
    expect(answered(text(''))).toBe(false);
    expect(answered(undefined)).toBe(false);
  });

  it('countries and languages stand once, by their name', () => {
    const countries = allCodes({ key: 'core.nationalities' }, 'de-CH');
    expect(countries.find((c) => c.code === 'CH')?.name).toBe('Schweiz');
    expect(countries.some((c) => c.code === 'EU')).toBe(false);
    // The codes of today, never an old one with the same name.
    const code = (key: string, name: string) => allCodes({ key }, 'de-CH').find((c) => c.name === name)?.code;
    expect(['Kosovo', 'Vietnam', 'Zimbabwe', 'Vanuatu'].map((n) => code('core.nationalities', n))).toEqual([
      'XK',
      'VN',
      'ZW',
      'VU',
    ]);
    expect(['Rumänisch', 'Jiddisch'].map((n) => code('core.languages', n))).toEqual(['ro', 'yi']);
    expect(new Set(countries.map((c) => c.name)).size).toBe(countries.length);
    expect(allCodes({ key: 'core.languages' }, 'de-CH').find((c) => c.code === 'it')?.name).toBe('Italienisch');
  });

  it('a refusal is explained, and what it does not explain is not made up', () => {
    const bad = (m: string) => problemKey(refusal(GrpcStatus.INVALID_ARGUMENT, m), 'form.problem.other');
    expect(bad('ahv_number')).toBe('form.problem.ahv');
    expect(bad('phone: too short')).toBe('form.problem.phone');
    expect(bad('phone_number')).toBe('form.problem.phone');
    expect(bad('number')).toBe('form.problem.number');
    expect(bad('whatever')).toBe('form.problem.other');
    expect(problemKey(refusal(GrpcStatus.UNAVAILABLE, 'name'), 'form.problem.other')).toBe('form.problem.other');
    expect(problemKey(new Error('name'), 'form.problem.other')).toBe('form.problem.other');
  });
});

describe('the control of a value', () => {
  it('a date that is none is said, and a taken away one is no answer', async () => {
    const day = field('core.birth_date', Kind.CHILD_FIELD_KIND_DAY);
    const { page, type } = await render(ValueEdit, {}, { field: day });
    await type('form.edit.day', '31.02.2017');
    expect(page.noDate()).toBe(true);
    await type('form.edit.day', '15.03.2017');
    expect(page.noDate()).toBe(false);
    expect(page.value()).toEqual({ value: { $case: 'day', day: { year: 2017, month: 3, day: 15 } } });
    await type('form.edit.day', '');
    expect(page.value()).toBeUndefined();
  });

  it('codes are added and taken away, each once', async () => {
    const codes = field('core.languages', Kind.CHILD_FIELD_KIND_CODES);
    const { page, all, choose } = await render(ValueEdit, {}, { field: codes });
    await choose('form.edit.code', 'de');
    await choose('form.edit.code', 'it', 1);
    await choose('form.edit.code', 'de', 2);
    expect(page.value()?.value).toEqual({ $case: 'codes', codes: { codes: ['de', 'it'] } });
    await choose('form.edit.code', '');
    expect(page.value()?.value).toEqual({ $case: 'codes', codes: { codes: ['it'] } });
    expect(all('form.edit.code')).toHaveLength(2);
  });

  it('contacts change their place, their role and their numbers', async () => {
    const contacts = field('core.contacts', Kind.CHILD_FIELD_KIND_CONTACTS, {
      options: [{ id: 'aunt', name: 'Tante', builtin: '' }],
    });
    const { page, click, type, choose } = await render(ValueEdit, {}, { field: contacts });
    const names = () => {
      const v = page.value()?.value;
      return v?.$case === 'contacts' ? v.contacts.contacts : [];
    };
    await click('form.edit.contact.add');
    await type('form.edit.contact.name', 'Ruth');
    await type('form.edit.contact.phone', '079 000 11 22');
    await click('form.edit.contact.add');
    await type('form.edit.contact.name', 'Eva', 1);
    await choose('form.edit.contact.role', 'other', 1);
    expect(names().map((c) => c.roleId)).toEqual(['aunt', '']);
    await click('form.edit.contact.up');
    expect(names().map((c) => c.name)).toEqual(['Eva', 'Ruth']);
    expect(names()[1]!.phones[0]).toBe('079 000 11 22');
    await click('form.edit.contact.remove');
    expect(names().map((c) => c.name)).toEqual(['Ruth']);
  });

  it('phone numbers, her own contact and the lunch', async () => {
    const phones = await render(ValueEdit, {}, { field: field('comm.phones', Kind.CHILD_FIELD_KIND_PHONES) });
    await phones.click('form.edit.phone.add');
    await phones.type('form.edit.phone.label', 'Mami');
    await phones.type('form.edit.phone.number', '079');
    expect(phones.page.value()?.value).toEqual({
      $case: 'phones',
      phones: { phones: [{ label: 'Mami', number: '079' }] },
    });
    await phones.click('form.edit.phone.remove');
    expect(answered(phones.page.value())).toBe(false);

    TestBed.resetTestingModule();
    const own = await render(ValueEdit, {}, { field: field('core.own_contact', Kind.CHILD_FIELD_KIND_OWN_CONTACT) });
    await own.type('form.edit.ownPhone', '079', 0);
    await own.type('form.edit.town', 'Lernwil');
    const held = own.page.value()?.value;
    expect(held?.$case === 'ownContact' && [held.ownContact.address?.town, held.ownContact.phones.length]).toEqual([
      'Lernwil',
      1,
    ]);
    await own.type('form.edit.town', '');
    const empty = own.page.value()?.value;
    expect(empty?.$case === 'ownContact' && empty.ownContact.address).toBeUndefined();

    TestBed.resetTestingModule();
    const lunch = await render(ValueEdit, {}, { field: field('meals.lunch', Kind.CHILD_FIELD_KIND_LUNCH) });
    await lunch.click('form.edit.lunch.day', 3);
    await lunch.click('form.edit.lunch.day', 0);
    await lunch.choose('form.edit.lunch.menu', 'VEGAN');
    expect(lunch.page.value()?.value).toEqual({ $case: 'lunch', lunch: { weekdays: [1, 4], menu: 'VEGAN' } });
  });
});

describe('the form', () => {
  const answer = (more: object = {}, seen = 's1') =>
    GetFamilyFormResponse.fromPartial({
      state: { studentId: 'leo', firstName: 'Leo' },
      seen,
      sections: [
        {
          block: { id: 'b', builtin: 'SKILLS' },
          items: [{ field: field('form.skills'), value: text('Backen'), seen: 'v1', ...more }],
        },
      ],
    });

  it('keeps an answer with what she saw, and confirms with the code of the form', async () => {
    let now = answer();
    const kept: SaveFamilyFormAnswerRequest[] = [];
    const confirm = vi.fn(() => Promise.resolve({ changes: 1, toldNames: ['Thomas'] }));
    const p = await render(FamilyFormPage, {
      form: () => Promise.resolve(now),
      answer: (r: SaveFamilyFormAnswerRequest) => {
        kept.push(r);
        now = answer({ answer: { value: r.value, rowVersion: 1n } }, 's2');
        return Promise.resolve({ rowVersion: 1n, outdated: false });
      },
      confirm,
    });
    await p.click('form.field.edit');
    await p.type('form.edit.text', 'Klettern');
    await p.click('form.confirm.send');
    expect(p.texts('form.confirm.problem')[0]).toContain('Eine Angabe ist noch offen');
    expect(confirm).not.toHaveBeenCalled();
    await p.click('form.field.keep');
    expect(kept[0]).toMatchObject({ fieldKey: 'form.skills', seen: 'v1', rowVersion: 0n, value: text('Klettern') });
    expect(p.texts('form.confirm.summary')).toEqual(['Eine Änderung geht an das Sekretariat.']);
    await p.click('form.confirm.send');
    expect(confirm).toHaveBeenCalledWith(expect.objectContaining({ studentId: 'leo', seen: 's2' }));
    expect(p.texts('form.confirm.done')).toEqual([
      'Danke. Das Sekretariat prüft deine Änderungen. Informiert: Thomas.',
    ]);
  });

  it('what is typed stays when another device was faster, and goes over it knowingly', async () => {
    let now = answer();
    const kept: SaveFamilyFormAnswerRequest[] = [];
    const p = await render(FamilyFormPage, {
      form: () => Promise.resolve(now),
      answer: (r: SaveFamilyFormAnswerRequest) => {
        kept.push(r);
        if (kept.length > 1) return Promise.resolve({ rowVersion: 3n, outdated: false });
        now = answer({ answer: { value: text('Vom Telefon'), rowVersion: 2n }, seen: 'v2' });
        return Promise.reject(refusal(GrpcStatus.ABORTED, 'stale'));
      },
    });
    await p.click('form.field.edit');
    await p.type('form.edit.text', 'Vom Laptop');
    await p.click('form.field.keep');
    expect(p.texts('form.field')[0]).toContain('Auf einem anderen Gerät');
    expect((p.all('form.edit.text')[0] as HTMLTextAreaElement).value).toBe('Vom Laptop');
    await p.click('form.field.keep');
    expect(kept[1]).toMatchObject({ rowVersion: 2n, seen: 'v2', value: text('Vom Laptop') });
  });

  it('what somebody else changed is decided before the confirmation', async () => {
    const saved = vi.fn(() => Promise.resolve({ rowVersion: 2n, outdated: false }));
    const confirm = vi.fn();
    const more = { answer: { value: text('Klettern'), rowVersion: 1n, outdated: true } };
    const p = await render(FamilyFormPage, { form: () => Promise.resolve(answer(more)), answer: saved, confirm });
    await p.click('form.confirm.send');
    expect(p.texts('form.confirm.problem')[0]).toContain('Eine Angabe wurde inzwischen geändert');
    expect(confirm).not.toHaveBeenCalled();
    await p.click('form.field.again');
    expect(saved).toHaveBeenLastCalledWith(
      expect.objectContaining({ drop: false, seen: 'v1', value: text('Klettern') }),
    );
    await p.click('form.field.drop');
    expect(saved).toHaveBeenLastCalledWith(expect.objectContaining({ drop: true, rowVersion: 1n }));
  });

  it('a value for other readers is agreed to anew, and every block says who reads it', async () => {
    const saved = vi.fn(() => Promise.resolve({ rowVersion: 1n, outdated: false }));
    const more = { value: undefined, waiting: { changeId: 'c', value: text('079'), byName: 'Mirjam', lapsed: true } };
    const p = await render(FamilyFormPage, { form: () => Promise.resolve(answer(more)), answer: saved });
    expect(p.texts('form.block.readers')).toEqual([
      'Wer das liest: Sekretariat, Schulleitung, Coach und Lehrpersonen deines Kindes.',
    ]);
    expect(p.texts('form.field.waiting')[0]).toContain('Die Schule hat geändert, wer das liest.');
    await p.click('form.field.renew');
    expect(saved).toHaveBeenCalledWith(expect.objectContaining({ value: text('079'), rowVersion: 0n, drop: false }));
  });

  it('an answer that does not open can only be forgotten', async () => {
    const saved = vi.fn(() => Promise.resolve({ rowVersion: 0n, outdated: false }));
    const more = { answer: { rowVersion: 3n, outdated: true, unreadable: true } };
    const p = await render(FamilyFormPage, { form: () => Promise.resolve(answer(more)), answer: saved });
    expect(p.all('form.field.answer.unreadable')).toHaveLength(1);
    expect(p.all('form.field.again')).toHaveLength(0);
    expect(p.all('form.field.edit')).toHaveLength(0);
    await p.click('form.field.drop');
    expect(saved).toHaveBeenCalledWith(expect.objectContaining({ drop: true, rowVersion: 3n }));
  });

  it('what is typed for a block that the school took away goes, says so, and keeps nobody from confirming', async () => {
    let now = answer();
    const confirm = vi.fn(() => Promise.resolve({ changes: 0, toldNames: [] }));
    const p = await render(FamilyFormPage, { form: () => Promise.resolve(now), confirm });
    await p.click('form.field.edit');
    await p.type('form.edit.text', 'Klettern');
    now = GetFamilyFormResponse.fromPartial({ state: { studentId: 'leo', firstName: 'Leo' }, seen: 's9' });
    p.changed.set({ studentId: '' });
    await p.settle();
    expect(p.texts('form.confirm.problem')[0]).toContain('Was du zu Kenntnisse und Hobbies der Eltern gerade');
    await p.click('form.confirm.send');
    expect(confirm).toHaveBeenCalledWith(expect.objectContaining({ seen: 's9' }));
  });

  it('an unreadable value has no edit, and a right that ended leaves nothing on the screen', async () => {
    let ended = false;
    const p = await render(FamilyFormPage, {
      form: () =>
        ended
          ? Promise.reject(refusal(GrpcStatus.PERMISSION_DENIED, 'x'))
          : Promise.resolve(answer({ unreadable: true, value: undefined })),
    });
    expect(p.all('form.field.unreadable')).toHaveLength(1);
    expect(p.all('form.field.edit')).toHaveLength(0);
    ended = true;
    p.changed.set({ studentId: 'mael' });
    await p.settle();
    expect(p.all('form.block')).toHaveLength(1);
    p.changed.set({ studentId: 'leo' });
    await p.settle();
    expect(p.all('form.block')).toHaveLength(0);
    expect(p.all('form.missing')).toHaveLength(1);
  });
});

describe('the changes for the office', () => {
  const answer = (more: object = {}) =>
    GetFamilyFormChangesResponse.fromPartial({
      child: { studentId: 'leo', name: 'Leo Keller' },
      nextYear: { year: 2027, month: 8, day: 23 },
      changes: [
        {
          id: 'c1',
          field: field('schedules.week', Kind.CHILD_FIELD_KIND_WEEK, { dated: true }),
          blockBuiltin: 'HALF_DAYS',
          before: { value: { $case: 'week', week: { halfDays: '1111100000', middays: '' } } },
          after: { value: { $case: 'week', week: { halfDays: '1111110000', middays: '' } } },
          seen: 'x1',
          ...more,
        },
      ],
    });

  it('a dated change begins with the new school year, and one that breaks a rule asks for a reason', async () => {
    const asked: { fromDay?: unknown; reason: string }[] = [];
    const p = await render(FormChangesPage, {
      changesOf: () => Promise.resolve(answer()),
      decide: (r: { fromDay?: unknown; reason: string }) => {
        asked.push(r);
        return asked.length === 1
          ? Promise.reject(refusal(GrpcStatus.FAILED_PRECONDITION, 'reason_required'))
          : Promise.resolve({ waiting: 0 });
      },
    });
    await p.click('changes.take');
    expect((p.all('changes.day')[0] as HTMLInputElement).value).toBe('23.08.2027');
    await p.click('changes.send');
    expect(p.texts('changes.problem')[0]).toContain('weicht von den Regeln der Schule ab');
    await p.click('changes.send');
    expect(asked).toHaveLength(1);
    await p.type('changes.reason', 'So besprochen');
    await p.click('changes.send');
    expect(asked[1]).toMatchObject({ reason: 'So besprochen', fromDay: { year: 2027, month: 8, day: 23 }, seen: 'x1' });
    expect(p.texts('changes.done')).toEqual(['Übernommen. Alles ist entschieden.']);
  });

  it('no day is proposed while the next school year is in preparation, and the page says why', async () => {
    const p = await render(FormChangesPage, {
      changesOf: () => Promise.resolve({ ...answer(), nextYear: undefined, nextYearInPreparation: true }),
    });
    await p.click('changes.take');
    expect((p.all('changes.day')[0] as HTMLInputElement).value).toBe('');
    expect(p.texts('changes.change')[0]).toContain('Das nächste Schuljahr ist noch in Vorbereitung.');
  });

  it('declining needs a reason, and what somebody else decided is said', async () => {
    const decide = vi.fn(() => Promise.reject(refusal(GrpcStatus.FAILED_PRECONDITION, 'decided')));
    let now = answer();
    const p = await render(FormChangesPage, { changesOf: () => Promise.resolve(now), decide });
    await p.click('changes.decline');
    await p.click('changes.send');
    expect(decide).not.toHaveBeenCalled();
    await p.type('changes.reason', 'Nein');
    now = GetFamilyFormChangesResponse.fromPartial({ child: { name: 'Leo Keller' } });
    await p.click('changes.send');
    expect(p.texts('changes.problem')[0]).toContain('inzwischen geändert');
    expect(p.all('changes.empty')).toHaveLength(1);
  });

  it('a typed reason is asked for before another decision takes its place', async () => {
    const two = GetFamilyFormChangesResponse.fromPartial({
      child: { studentId: 'leo', name: 'Leo Keller' },
      changes: ['c1', 'c2'].map((id) => ({
        id,
        field: field('schedules.week', Kind.CHILD_FIELD_KIND_WEEK, { dated: true }),
        blockBuiltin: 'HALF_DAYS',
        before: { value: { $case: 'week', week: { halfDays: '1111100000', middays: '' } } },
        after: { value: { $case: 'week', week: { halfDays: '1111110000', middays: '' } } },
        seen: id,
      })),
    });
    const p = await render(FormChangesPage, { changesOf: () => Promise.resolve(two) });
    await p.click('changes.decline');
    await p.type('changes.reason', 'Zuerst besprechen');
    await p.click('changes.take');
    expect(p.all('changes.day')).toHaveLength(0);
    await p.click('shell.leave.stay');
    expect((p.all('changes.reason')[0] as HTMLTextAreaElement).value).toBe('Zuerst besprechen');
    await p.click('changes.take');
    await p.click('shell.leave.go');
    expect(p.all('changes.reason')).toHaveLength(0);
    expect(p.all('changes.day')).toHaveLength(1);
  });

  it('a week against the rules goes from the secretary to the school admins and waits on', async () => {
    const asked: { accept: boolean; passOn: boolean }[] = [];
    let now = answer();
    const p = await render(FormChangesPage, {
      changesOf: () => Promise.resolve(now),
      decide: (r: { accept: boolean; passOn: boolean }) => {
        asked.push(r);
        if (r.accept) return Promise.reject(refusal(GrpcStatus.FAILED_PRECONDITION, 'admin_only'));
        now = answer({ passedOn: true });
        return Promise.resolve({ waiting: 1 });
      },
    });
    await p.click('changes.take');
    await p.click('changes.send');
    expect(p.texts('changes.adminOnly')[0]).toContain('Darüber entscheidet die Schulleitung.');
    await p.click('changes.passOn');
    expect(asked[1]).toMatchObject({ accept: false, passOn: true });
    expect(p.texts('changes.done')[0]).toContain('Die Schulleitung ist informiert.');
    expect(p.all('changes.passedOn')).toHaveLength(1);
    expect(p.all('changes.passOn')).toHaveLength(0);
  });

  it('what the family agreed to for other readers can only be declined', async () => {
    const p = await render(FormChangesPage, { changesOf: () => Promise.resolve(answer({ lapsed: true })) });
    expect(p.all('changes.lapsed')).toHaveLength(1);
    expect(p.all('changes.take')).toHaveLength(0);
    expect(p.all('changes.decline')).toHaveLength(1);
  });

  it('without the second factor nothing stands there', async () => {
    const p = await render(FormChangesPage, {
      changesOf: () => Promise.reject(refusal(GrpcStatus.FAILED_PRECONDITION, 'STEP_UP_REQUIRED')),
    });
    expect(p.all('changes.closed')).toHaveLength(1);
    expect(p.all('changes.change')).toHaveLength(0);
  });
});

describe('the settings of the form', () => {
  const settings = () =>
    GetFamilyFormSettingsResponse.fromPartial({
      blocks: [
        { id: 'a', builtin: 'PERSONAL' },
        { id: 'b', builtin: 'SKILLS' },
        { id: 'c', title: 'Ausflüge', fields: [field('form.1', Kind.CHILD_FIELD_KIND_YES_NO, { name: 'Schwimmt' })] },
      ],
      levels: [{ levelId: 'l1', name: 'Mittelstufe', blockIds: ['a', 'b'], rowVersion: 4n }],
    });

  it('blocks are chosen and moved, and a level somebody else saved is not overwritten', async () => {
    const saveLevel = vi.fn((): Promise<void> => Promise.reject(refusal(GrpcStatus.ABORTED, 'stale')));
    const p = await render(FormSettingsPage, { settings: () => Promise.resolve(settings()), saveLevel });
    await p.click('form.settings.block.shown', 2);
    await p.click('form.settings.block.up', 2);
    await p.click('form.settings.block.shown', 0);
    expect(p.texts('form.settings.block.name')).toEqual([
      'Ausflüge',
      'Kenntnisse und Hobbies der Eltern',
      'Personalien',
    ]);
    await p.click('form.settings.save');
    expect(saveLevel).toHaveBeenCalledWith(expect.any(String), 'l1', 4n, ['c', 'b']);
    expect(p.texts('form.settings.failed')[0]).toContain('Es wurde nichts gespeichert');
    expect(p.texts('form.settings.block.name')[0]).toBe('Ausflüge');
  });

  it('a level can be saved after one of its blocks was removed, and a new block stands behind', async () => {
    let now = settings();
    const saveLevel = vi.fn(() => Promise.resolve());
    const p = await render(FormSettingsPage, { settings: () => Promise.resolve(now), saveLevel });
    await p.click('form.settings.block.shown', 2);
    now = settings();
    now.blocks = [...now.blocks.slice(0, 2), { ...now.blocks[2]!, id: 'd', title: 'Lager' }];
    p.changed.set({ studentId: '' });
    await p.settle();
    expect(p.texts('form.settings.block.name')).toEqual(['Personalien', 'Kenntnisse und Hobbies der Eltern', 'Lager']);
    await p.click('form.settings.save');
    expect(saveLevel).toHaveBeenCalledWith(expect.any(String), 'l1', 4n, ['a', 'b']);
  });

  it('a block of the school with a choice; one that families answered cannot go', async () => {
    const saveBlock = vi.fn(() => Promise.resolve());
    const removeBlock = () => Promise.reject(refusal(GrpcStatus.FAILED_PRECONDITION, 'in_use'));
    const p = await render(FormSettingsPage, { settings: () => Promise.resolve(settings()), saveBlock, removeBlock });
    await p.click('form.settings.own.add');
    await p.type('form.block.name', 'Sport');
    await p.choose('form.block.readers', String(FamilyFormReaders.FAMILY_FORM_READERS_TEACHERS));
    await p.type('form.block.field.name', 'Fährt');
    await p.choose('form.block.field.kind', String(Kind.CHILD_FIELD_KIND_CHOICE));
    await p.type('form.block.option', 'Ski');
    await p.type('form.block.option', 'Velo', 1);
    await p.click('form.block.option.add');
    await p.click('form.block.save');
    expect(saveBlock).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({
        title: 'Sport',
        readers: FamilyFormReaders.FAMILY_FORM_READERS_TEACHERS,
        fields: [
          expect.objectContaining({
            name: 'Fährt',
            options: [expect.objectContaining({ name: 'Ski' }), expect.objectContaining({ name: 'Velo' })],
          }),
        ],
      }),
    );
    await p.click('form.settings.own.remove');
    await p.click('form.settings.own.gone');
    expect(p.texts('form.settings.own.problem')[0]).toContain('Familien haben hier schon geantwortet');
  });
});

describe('the data on the page of a child', () => {
  it('shows what has no card of its own; without a right there is no card', async () => {
    const data = [
      {
        field: field('core.languages'),
        value: { value: { $case: 'codes', codes: { codes: ['de'] } } },
        unreadable: false,
      },
      { field: field('schedules.week', Kind.CHILD_FIELD_KIND_WEEK), value: undefined, unreadable: false },
      { field: field('core.ahv_number'), value: text('756'), unreadable: false },
      { field: field('form.skills'), value: undefined, unreadable: true },
    ];
    let denied = false;
    const read = () => (denied ? Promise.reject(refusal(GrpcStatus.PERMISSION_DENIED, 'x')) : Promise.resolve(data));
    const p = await render(ChildDataCard, { data: read }, { studentId: 'leo' });
    expect(p.texts('childData.name')).toEqual(['Muttersprache', 'Kenntnisse und Hobbies der Eltern']);
    expect(p.texts('childData.value')[1]).toContain('nicht öffnen');
    denied = true;
    p.changed.set({ studentId: 'leo' });
    await p.settle();
    expect(p.all('childData')).toHaveLength(0);
  });
});

describe('the form for brothers and sisters, and from paper', () => {
  const form = (more: object = {}) =>
    GetFamilyFormResponse.fromPartial({
      state: { studentId: 'leo', firstName: 'Leo', deadline: { year: 2027, month: 1, day: 29 } },
      siblings: [{ studentId: 'norah', firstName: 'Norah' }],
      seen: 's1',
      sections: [
        {
          block: { id: 'b', builtin: 'SKILLS' },
          items: [{ field: field('form.skills'), value: text('Backen'), seen: 'v1', sameFor: ['norah'], ...more }],
        },
      ],
    });
  const saved = () =>
    vi.fn<(r: SaveFamilyFormAnswerRequest) => Promise<unknown>>(() =>
      Promise.resolve({ rowVersion: 1n, outdated: false }),
    );

  it('one answer holds for all of them unless she unticks it', async () => {
    const answer = saved();
    const p = await render(FamilyFormPage, { form: () => Promise.resolve(form()), answer });
    expect(p.texts('form.deadline')[0]).toContain('29.01.2027');
    await p.click('form.field.edit');
    await p.type('form.edit.text', 'Holz');
    await p.click('form.field.keep');
    expect(answer.mock.lastCall![0]).toMatchObject({ alsoStudentIds: ['norah'], forUserId: '' });
    await p.click('form.field.edit');
    await p.type('form.edit.text', 'Metall');
    await p.click('form.field.forAll');
    await p.click('form.field.keep');
    expect(answer.mock.lastCall![0]).toMatchObject({ alsoStudentIds: [] });
  });

  it('the office enters for the guardian, with its second factor', async () => {
    const answer = saved();
    const read = vi.fn(() => Promise.resolve(form()));
    const stepUp = vi.fn((command: () => Promise<unknown>) => command());
    const more = { params: { guardian: 'sandra' }, stepUp };
    const p = await render(FamilyFormPage, { form: read, answer }, {}, more);
    expect(read).toHaveBeenCalledWith('leo', 'sandra');
    expect(stepUp).toHaveBeenCalledTimes(1);
    expect(p.all('form.paper')).toHaveLength(1);
    await p.click('form.field.edit');
    await p.type('form.edit.text', 'Holz');
    await p.click('form.field.keep');
    expect(answer.mock.lastCall![0]).toMatchObject({ forUserId: 'sandra' });
    expect(stepUp).toHaveBeenCalledTimes(2);
  });

  it('without the second factor nothing of the child is shown, and a live change does not ask again', async () => {
    const read = vi.fn(() => Promise.resolve(form()));
    const stepUp = vi.fn(() => Promise.reject(new StepUpCancelled()));
    const p = await render(FamilyFormPage, { form: read }, {}, { params: { guardian: 'sandra' }, stepUp });
    expect(p.all('form.field')).toHaveLength(0);
    p.changed.set({ studentId: 'leo' });
    await p.settle();
    expect(stepUp).toHaveBeenCalledTimes(1);
    expect(read).not.toHaveBeenCalled();
  });
});

describe('the yearly check', () => {
  const child = (studentId: string, lastName: string, levelId: string) => ({
    studentId,
    firstName: 'Mael',
    lastName,
    levelId,
    className: '3./4. Klasse',
    deadline: { year: 2027, month: 1, day: 29 },
    guardians: [{ userId: `of-${studentId}`, name: `Sandra ${lastName}`, signedIn: false }],
  });
  const data = (check: object | undefined, more: object = {}) =>
    GetFamilyFormCheckResponse.fromPartial({
      check: check && {
        id: 'c1',
        deadline: { year: 2027, month: 1, day: 29 },
        remindDays: [7, 0],
        entryDays: 14,
        rowVersion: 3n,
        ...check,
      },
      mayChange: true,
      asked: 3,
      confirmed: 1,
      open: [child('mael', 'Wyss', 'l1'), child('leo', 'Keller', 'l2')],
      ...more,
    });

  it('days are read as she types them', () => {
    expect(remindDays('7, 0')).toEqual([7, 0]);
    expect(remindDays(' ')).toEqual([]);
    expect(remindDays('7 7;1')).toEqual([7, 1]);
    for (const wrong of ['bald', '61', '-1', '1,2,3,4,5,6']) expect(remindDays(wrong)).toBeUndefined();
  });

  it('starts one, with what the school has to know first', async () => {
    let now = data(undefined, { open: [] });
    const saveCheck = vi.fn<(key: string, check: object, end: boolean) => Promise<unknown>>(() => {
      now = data({});
      return Promise.resolve({ guardians: 5 });
    });
    const p = await render(FormCheckPage, { check: () => Promise.resolve(now), saveCheck });
    expect(p.texts('check.line')[0]).toContain('Noch nie gestartet');
    await p.click('check.edit');
    await p.type('check.deadline', '29.01.2027');
    await p.type('check.remind', 'bald');
    await p.click('check.save');
    expect(saveCheck).not.toHaveBeenCalled();
    await p.type('check.remind', '3');
    await p.click('check.save');
    expect(saveCheck.mock.lastCall!.slice(1)).toEqual([
      expect.objectContaining({ id: '', deadline: { year: 2027, month: 1, day: 29 }, remindDays: [3], entryDays: 14 }),
      false,
    ]);
    expect(p.texts('check.head')).toEqual(['Frist: 29.01.2027', '1 von 3 bestätigt']);
    expect(p.all('check.deadline')).toHaveLength(0);
  });

  it('what she typed stays when somebody else was faster, and goes over it once she has seen it', async () => {
    let now = data({});
    const saveCheck = vi.fn<(key: string, check: object, end: boolean) => Promise<unknown>>(() => {
      if (saveCheck.mock.calls.length > 1) return Promise.resolve({ guardians: 0 });
      now = data({ rowVersion: 4n });
      return Promise.reject(refusal(GrpcStatus.ABORTED, 'stale'));
    });
    const p = await render(FormCheckPage, { check: () => Promise.resolve(now), saveCheck });
    await p.click('check.edit');
    await p.type('check.deadline', '05.02.2027');
    await p.click('check.save');
    expect(p.all('check.problem')).toHaveLength(1);
    expect((p.all('check.deadline')[0] as HTMLInputElement).value).toBe('05.02.2027');
    await p.click('check.save');
    expect(saveCheck.mock.lastCall![1]).toMatchObject({
      id: 'c1',
      rowVersion: 4n,
      deadline: { year: 2027, month: 2, day: 5 },
    });
  });

  it('ends it only when asked twice', async () => {
    let now = data({});
    const saveCheck = vi.fn<(key: string, check: object, end: boolean) => Promise<unknown>>(() => {
      now = data({ endedAt: new Date('2027-01-12T08:00:00Z') }, { open: [] });
      return Promise.resolve({ guardians: 0 });
    });
    const p = await render(FormCheckPage, { check: () => Promise.resolve(now), saveCheck });
    await p.click('check.end');
    expect(saveCheck).not.toHaveBeenCalled();
    await p.click('check.end.yes');
    expect(saveCheck.mock.lastCall![2]).toBe(true);
    expect(p.all('check.none')).toHaveLength(1);
    expect(p.all('check.end')).toHaveLength(0);
  });

  it('reminds whom the list shows, and the same families again under the same key after a failure', async () => {
    const remind = vi.fn<(key: string, ids: string[]) => Promise<unknown>>(() => {
      if (remind.mock.calls.length > 1) return Promise.resolve({ children: 1, unreached: 0 });
      return Promise.reject(new Error('offline'));
    });
    const p = await render(FormCheckPage, { check: () => Promise.resolve(data({}, { mayChange: false })), remind });
    expect(p.all('check.edit')).toHaveLength(0);
    expect(p.all('check.guardian.never')).toHaveLength(2);
    await p.type('search', 'wyss');
    expect(p.texts('check.child.name')).toEqual(['Mael Wyss']);
    await p.click('check.remindAll');
    expect(p.all('check.listProblem')).toHaveLength(1);
    await p.click('check.remindAll');
    expect(p.texts('check.told')).toEqual(['Erinnert für ein Kind.']);
    expect(remind.mock.calls[0]![1]).toEqual(['mael']);
    expect(remind.mock.calls[1]![0]).toBe(remind.mock.calls[0]![0]);
  });
});
