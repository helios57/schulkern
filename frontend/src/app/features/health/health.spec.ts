import { type Provider, Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Observable, of } from 'rxjs';
import { vi } from 'vitest';
import { PhoneKind } from '../../../gen/schulkern/core/v1/people';
import { EmergencyContact, SaveEmergencyContactRequest } from '../../../gen/schulkern/core/v1/contacts';
import { MyChild } from '../../../gen/schulkern/core/v1/family';
import { Role } from '../../../gen/schulkern/core/v1/session';
import {
  AccessLogCheck,
  GetHealthProfileResponse,
  HealthAccessAction,
  ListHealthAccessRequest,
  ListHealthAccessResponse,
  OpenEmergencyCardInEmergencyResponse,
  OpenEmergencyCardResponse,
  ReadHealthInSingleCaseResponse,
  SaveHealthDataRequest,
  SaveHealthDataResponse,
} from '../../../gen/schulkern/health/v1/health';
import { SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { StepUp } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { peopleDictionary } from '../../core/people/people.i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { SettingsApi } from '../../core/settings/settings.api';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { HealthAccessPage } from './access.page';
import { EmergencyCardPage } from './card.page';
import { SHOWN_MS, SingleCasePage } from './case.page';
import { ContactsCard } from './contacts-card';
import { DiagnosesApi } from './diagnoses.api';
import { DiagnosisCard } from './diagnosis-card';
import { DiagnosisSettings } from './diagnosis-settings';
import { EmergencyListApi } from './emergency-list.api';
import { EmergencyPage } from './emergency.page';
import { matches } from './health';
import { Change, HealthApi } from './health.api';
import { healthDictionary } from './health.i18n';
import { ImportantFamily } from './important-family';
import { EmergencyListSettings } from './list-settings';
import { HealthProfilePage } from './profile.page';
import { HealthSettingsPanel } from './settings-panel';

const refused = (code: GrpcStatus, message: string) => Promise.reject(new GrpcError(code, message));
const LEO = { id: 'leo', firstName: 'Leo', lastName: 'Keller', className: '3a', grade: 5, coachName: 'Lukas Meier' };

/** Renders a page or card of the feature against the answers in api; health and contacts are the live changes. */
async function render<T>(
  component: Type<T>,
  api: Record<string, unknown>,
  view = Role.ROLE_GUARDIAN,
  more: Provider[] = [],
) {
  const health = signal<Change | null>(null);
  const contacts = signal<Change | null>(null);
  const connected = signal(true);
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      ...more,
      {
        provide: HealthApi,
        useValue: { health, contacts, connected, contactList: () => Promise.resolve({ canEdit: false }), ...api },
      },
      { provide: SessionStore, useValue: { view: () => view, name: () => 'Karin Tobler', me: () => null } },
      { provide: StepUp, useValue: { run: (command: () => Promise<unknown>) => command() } },
      {
        provide: ActivatedRoute,
        useValue: {
          snapshot: { queryParamMap: convertToParamMap({ student: 'leo' }) },
          paramMap: of(convertToParamMap({ id: 'leo' })),
        },
      },
    ],
  });
  // The emergency list has a spec of its own (emergency-list.spec.ts): here its parts wait for their data.
  const never = () => new Promise(() => undefined);
  const list = { info: signal(null), changes: signal(0), important: never, settings: never };
  // The diagnoses have tests of their own (diagnoses.spec.ts).
  const diagnoses = {
    child: signal(null),
    get: () => new Promise(() => undefined),
    settings: () => new Promise(() => undefined),
  };
  for (const part of [DiagnosisCard, DiagnosisSettings])
    TestBed.overrideComponent(part as Type<unknown>, {
      set: { providers: [{ provide: DiagnosesApi, useValue: diagnoses }] },
    });
  for (const part of [ImportantFamily, EmergencyListSettings])
    TestBed.overrideComponent(part as Type<unknown>, {
      set: { providers: [{ provide: EmergencyListApi, useValue: list }] },
    });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('health', healthDictionary);
  await i18n.register('people', peopleDictionary);
  await i18n.register('settings', settingsDictionary);
  const fixture = TestBed.createComponent(component);
  if (component === (ContactsCard as unknown)) fixture.componentRef.setInput('studentId', 'leo');
  const el: HTMLElement = fixture.nativeElement;
  const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
  const settle = async () => {
    for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
  };
  await settle();
  return {
    at,
    el,
    health,
    contacts,
    connected,
    settle,
    text: (id: string) => at(id)?.textContent?.trim() ?? '',
    all: (id: string) =>
      [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)].map((e) => e.textContent?.trim() ?? ''),
    click: async (id: string) => {
      at(id)!.click();
      await settle();
    },
    type: async (id: string, text: string) => {
      const input = at(id) as HTMLInputElement;
      input.value = text;
      input.dispatchEvent(new Event('input'));
      await settle();
    },
    choose: async (id: string, label: string) => {
      const select = at(id) as HTMLSelectElement;
      select.selectedIndex = [...select.options].findIndex((o) => o.text === label);
      select.dispatchEvent(new Event('change'));
      await settle();
    },
    children: () => [...el.querySelectorAll<HTMLElement>('[data-e2e="health.child"]')],
    input: async (name: string, value: string) => {
      fixture.componentRef.setInput(name, value);
      await settle();
    },
    typed: (id: string) => (at(id) as HTMLInputElement | null)?.value,
    destroy: () => fixture.destroy(),
    page: fixture.componentInstance,
  };
}

beforeEach(() => vi.spyOn(console, 'warn').mockImplementation(() => undefined));

describe('Gesundheit und Notfall', () => {
  let stored: GetHealthProfileResponse;
  let loads: string[];
  const api = () => ({
    children: () => Promise.resolve([MyChild.fromPartial({ studentId: 'leo', firstName: 'Leo', custody: true })]),
    profile: (id: string) => {
      loads.push(id);
      return Promise.resolve(stored);
    },
  });
  beforeEach(() => {
    loads = [];
    stored = GetHealthProfileResponse.fromPartial({
      student: LEO,
      consentGiven: true,
      canChange: true,
      decidesFromGrade: 9,
      consentAt: new Date('2027-01-11T07:00:00Z'),
      consentByName: 'Mirjam Keller',
      rowVersion: 3n,
      allergies: [{ allergen: 5, lifeThreatening: true }],
      emergencyHint: { text: 'EpiPen' },
      parentsNote: { text: 'Arzt' },
    });
  });

  it('keeps what is typed when the other parent saves, and asks before it takes the new state', async () => {
    const sent: SaveHealthDataRequest[] = [];
    const page = await render(HealthProfilePage, {
      ...api(),
      save: (request: SaveHealthDataRequest) => {
        sent.push(request);
        return refused(GrpcStatus.ABORTED, 'stale');
      },
    });
    await page.click('health.data.edit');
    await page.type('health.form.hint', 'EpiPen im Rucksack');
    stored = {
      ...stored,
      rowVersion: 4n,
      emergencyHint: { text: 'EpiPen im Schrank', unreadable: false, givenUp: false },
    };
    page.health.set({ studentId: 'leo', rowVersion: 4n });
    await page.settle();
    expect(loads).toHaveLength(2);
    expect(page.typed('health.form.hint')).toBe('EpiPen im Rucksack');
    await page.click('health.form.save');
    // Sent on the version the form was opened on, so the server sees that it is old.
    expect(sent.map((r) => r.rowVersion)).toEqual([3n]);
    expect(page.typed('health.form.hint')).toBe('EpiPen im Rucksack');
    expect(page.at('health.unsaved.reload')).not.toBeNull();
    await page.click('health.unsaved.reload');
    expect(page.typed('health.form.hint')).toBe('EpiPen im Schrank');
  });

  it('sends the same content with the same key and other content with another', async () => {
    const keys: string[] = [];
    const page = await render(HealthProfilePage, {
      ...api(),
      save: (request: SaveHealthDataRequest) => {
        keys.push(request.idempotencyKey);
        return refused(GrpcStatus.UNAVAILABLE, 'gone');
      },
    });
    await page.click('health.data.edit');
    await page.click('health.form.save');
    await page.click('health.form.save');
    await page.type('health.form.note', 'Neue Ärztin');
    await page.click('health.form.save');
    expect(keys[1]).toBe(keys[0]);
    expect(keys[2]).not.toBe(keys[1]);
  });

  it('asks nothing again for the own save or another child, because every look is logged', async () => {
    const page = await render(HealthProfilePage, api());
    page.health.set({ studentId: 'leo', rowVersion: 3n });
    await page.settle();
    page.health.set({ studentId: 'nora', rowVersion: 9n });
    await page.settle();
    expect(loads).toEqual(['leo']);
    page.health.set({ studentId: 'leo', rowVersion: 4n });
    await page.settle();
    expect(loads).toEqual(['leo', 'leo']);
  });

  describe('while the own save is on its way', () => {
    let answer: (saved: Partial<SaveHealthDataResponse>) => void;
    let refuse: (error: unknown) => void;
    const saving = async () => {
      const page = await render(HealthProfilePage, {
        ...api(),
        save: () =>
          new Promise((resolve, reject) => {
            answer = (saved) => resolve({ rowVersion: 4n, savedAt: new Date('2027-01-11T07:00:00Z'), ...saved });
            refuse = reject;
          }),
      });
      await page.click('health.data.edit');
      await page.type('health.form.note', 'Neue Ärztin');
      await page.click('health.form.save');
      const comes = async (change: Change) => {
        page.health.set(change);
        await page.settle();
      };
      return { page, comes };
    };

    it('asks nothing again for its own event, whether it is here before the answer or after it', async () => {
      const { page, comes } = await saving();
      await comes({ studentId: 'leo', rowVersion: 4n });
      answer({});
      await page.settle();
      expect(page.text('health.data.note')).toContain('Neue Ärztin');
      await comes({ studentId: 'leo', rowVersion: 4n });
      expect(loads).toEqual(['leo']);
    });

    it('reads what the other parent saved right after her once her answer is here, whatever comes behind it', async () => {
      const { page, comes } = await saving();
      await comes({ studentId: 'leo', rowVersion: 5n });
      await comes({ studentId: 'nora', rowVersion: 9n });
      expect(loads).toEqual(['leo']);
      answer({});
      await page.settle();
      expect(loads).toEqual(['leo', 'leo']);
    });

    it('reads a revoked consent and a gap in the stream in any case', async () => {
      for (const change of [{ studentId: 'leo', rowVersion: 0n }, { studentId: undefined }]) {
        loads = [];
        const { page, comes } = await saving();
        await comes(change);
        await comes({ studentId: 'leo', rowVersion: 4n });
        answer({});
        await page.settle();
        expect(loads).toEqual(['leo', 'leo']);
        page.destroy();
        TestBed.resetTestingModule();
      }
    });

    it('reads the change that waited when the save fails or is refused as stale, and keeps what is typed', async () => {
      for (const code of [GrpcStatus.UNAVAILABLE, GrpcStatus.ABORTED]) {
        loads = [];
        const { page, comes } = await saving();
        await comes({ studentId: 'leo', rowVersion: 4n });
        expect(loads).toEqual(['leo']);
        refuse(new GrpcError(code, 'stale'));
        await page.settle();
        expect(loads).toEqual(['leo', 'leo']);
        expect(page.typed('health.form.note')).toBe('Neue Ärztin');
        page.destroy();
        TestBed.resetTestingModule();
      }
    });
  });

  it('opens the form after the consent, whichever answer comes first', async () => {
    stored = {
      ...stored,
      consentGiven: false,
      rowVersion: 0n,
      allergies: [],
      emergencyHint: undefined,
      parentsNote: undefined,
    };
    const waiting: ((data: GetHealthProfileResponse) => void)[] = [];
    let slow = false;
    const page = await render(HealthProfilePage, {
      ...api(),
      profile: () => (slow ? new Promise((resolve) => waiting.push(resolve)) : Promise.resolve(stored)),
      give: () => Promise.resolve(),
    });
    slow = true;
    page.at('health.consent.give')!.click();
    await page.settle();
    // The live event of the own consent asks again and wins over the answer the click waits for.
    page.health.set({ studentId: 'leo', rowVersion: 0n });
    await page.settle();
    expect(waiting).toHaveLength(2);
    waiting[0]({ ...stored, consentGiven: true });
    await page.settle();
    expect(page.at('health.form')).toBeNull();
    waiting[1]({ ...stored, consentGiven: true });
    await page.settle();
    expect(page.at('health.form')).not.toBeNull();
  });

  it('lets a student below the grade of the school read, says why, and offers no change', async () => {
    stored = { ...stored, canChange: false };
    const page = await render(HealthProfilePage, api(), Role.ROLE_STUDENT_OS);
    expect(page.text('health.consent.decides')).toBe(
      'Du kannst die Angaben lesen. Ab OS 7 darfst du die Einwilligung auch selbst geben und zurückziehen; bis dahin tun es deine Eltern.',
    );
    expect(page.text('health.data.hint')).toContain('EpiPen');
    for (const id of ['health.consent.revoke', 'health.data.edit', 'health.consent.give'])
      expect(page.at(id), id).toBeNull();
  });

  it('tells the parents from when the child decides', async () => {
    const page = await render(HealthProfilePage, api());
    expect(page.text('health.consent.decides')).toContain('Ab OS 7 darf Leo die Einwilligung auch selbst geben');
    stored = { ...stored, decidesAlone: true, rowVersion: 4n };
    page.health.set({ studentId: 'leo', rowVersion: 4n });
    await page.settle();
    expect(page.text('health.consent.decides')).toContain('Leo darf die Einwilligung auch selbst geben');
  });

  it('names the student who withdrew herself, asks her instead of giving, and says that she got a notice', async () => {
    stored = {
      ...stored,
      consentGiven: false,
      revokedByStudent: true,
      decidesAlone: true,
      studentReachable: true,
    };
    const asked: string[] = [];
    const page = await render(HealthProfilePage, {
      ...api(),
      askForConsent: (_: string, id: string) => {
        asked.push(id);
        return Promise.resolve();
      },
    });
    expect(page.text('health.consent.decides')).toBe(
      'Leo hat die Einwilligung selbst zurückgezogen. Nur Leo kann sie wieder geben.',
    );
    expect(page.at('health.consent.give')).toBeNull();
    await page.click('health.consent.ask');
    expect(asked).toEqual(['leo']);
    expect(page.text('health.consent.asked')).toBe('Leo hat eine Mitteilung bekommen.');
  });

  it('sends the parents to the school when the student who withdrew cannot sign in', async () => {
    stored = { ...stored, consentGiven: false, revokedByStudent: true, decidesAlone: true };
    const page = await render(HealthProfilePage, api());
    expect(page.text('health.consent.decides')).toContain('Bitte wende dich an das Sekretariat.');
    expect(page.at('health.consent.ask')).toBeNull();
  });

  it('asks which allergy is life-threatening instead of dropping the row and saying that it is saved', async () => {
    const saves: number[][] = [];
    const page = await render(HealthProfilePage, {
      ...api(),
      save: (r: { allergies: { allergen: number }[] }) => {
        saves.push(r.allergies.map((x) => x.allergen));
        return Promise.resolve({ rowVersion: 4n, savedAt: new Date('2027-01-11T07:00:00Z') });
      },
    });
    const last = (id: string) => [...page.el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)].at(-1)!;
    await page.click('health.data.edit');
    await page.click('health.form.add');
    last('health.form.life').click();
    await page.click('health.form.save');
    expect(page.text('health.form.which')).toContain('Wähl aus, welche Allergie lebensbedrohlich ist.');
    expect(saves).toEqual([]);
    last('health.form.removeRow').click();
    await page.settle();
    expect(page.at('health.form.which')).toBeNull();
    await page.click('health.form.save');
    expect(saves).toHaveLength(1);
  });

  it('goes on after an answer only for the child it was about', async () => {
    const waiting: (() => void)[] = [];
    const slowly = () => new Promise<void>((resolve) => waiting.push(resolve));
    const page = await render(HealthProfilePage, {
      ...api(),
      children: () =>
        Promise.resolve(
          ['leo', 'nora'].map((id) => MyChild.fromPartial({ studentId: id, firstName: id, custody: true })),
        ),
      profile: (id: string) => {
        loads.push(id);
        return Promise.resolve({ ...stored, student: { ...LEO, id } });
      },
      save: () => slowly().then(() => ({ rowVersion: 9n, savedAt: new Date('2027-01-11T07:00:00Z') })),
      give: slowly,
      revoke: slowly,
    });
    const [leo, nora] = [0, 1].map((n) => () => {
      page.children()[n].click();
      return page.settle();
    });
    // Saving for Leo, then Nora is chosen: her form and her note stay as they are.
    await page.click('health.data.edit');
    await page.click('health.form.save');
    await nora();
    await page.click('health.data.edit');
    waiting.shift()!();
    await page.settle();
    expect(page.at('health.form')).not.toBeNull();
    expect(page.all('health.saved').join('')).toBe('');
    // Revoking for Nora, then Leo: nothing loads for Nora any more, and Leo's question stays open.
    await leo();
    await nora();
    await page.click('health.consent.revoke');
    await page.click('health.revoke.confirm');
    await leo();
    await page.click('health.consent.revoke');
    const before = [...loads];
    waiting.shift()!();
    await page.settle();
    expect(loads).toEqual(before);
    expect(page.at('health.revoke.confirm')).not.toBeNull();
    // Giving for Leo, then Nora: no form opens for her.
    stored = { ...stored, consentGiven: false, allergies: [], emergencyHint: undefined, parentsNote: undefined };
    await nora();
    await leo();
    await page.click('health.consent.give');
    stored = { ...stored, consentGiven: true };
    await nora();
    waiting.shift()!();
    await page.settle();
    expect(loads.at(-1)).toBe('nora');
    expect(page.at('health.form')).toBeNull();
  });

  it('shows a value it cannot read as such, never as empty, and offers no form over it', async () => {
    stored = { ...stored, emergencyHint: { text: '', unreadable: true, givenUp: false } };
    const page = await render(HealthProfilePage, api());
    expect(page.at('health.broken')).not.toBeNull();
    expect(page.at('health.data.edit')).toBeNull();
    expect(page.text('health.data.hint')).toContain('Nicht lesbar');
    expect(page.text('health.data.note')).toContain('Arzt');
  });
});

describe('Notfallkontakte', () => {
  const roles = [{ id: 'g', name: 'Grossmutter' }];
  const contact = (id: string, guardian: boolean) =>
    EmergencyContact.fromPartial({ id, name: id, guardian, phones: ['+41790001122'] });

  it('keeps the typed contact when somebody else changed the list, and sends it on the new one', async () => {
    let list = { rowVersion: 1n, contacts: [contact('Mirjam', true)] };
    const sent: SaveEmergencyContactRequest[] = [];
    const page = await render(ContactsCard, {
      contactList: () => Promise.resolve({ list, canEdit: true, roles }),
      saveContact: (request: SaveEmergencyContactRequest) => {
        sent.push(request);
        if (request.rowVersion < list.rowVersion) return refused(GrpcStatus.ABORTED, 'stale');
        list = { rowVersion: 3n, contacts: [...list.contacts, contact('Ruth', false)] };
        return Promise.resolve(list);
      },
    });
    expect(page.at('health.contact.remove')).toBeNull();
    await page.click('health.contacts.add');
    await page.type('health.contacts.form.name', 'Ruth');
    await page.type('health.contacts.form.phone', '044 000 33 44');
    await page.choose('health.contacts.form.role', 'Grossmutter');
    list = { rowVersion: 2n, contacts: [contact('Mirjam', true), contact('Paul', false)] };
    await page.click('health.contacts.form.save');
    expect(page.typed('health.contacts.form.name')).toBe('Ruth');
    expect(page.all('health.contact.name')).toEqual(['Mirjam', 'Paul']);
    await page.click('health.contacts.form.save');
    expect(sent.map((r) => r.rowVersion)).toEqual([1n, 2n]);
    expect(page.at('health.contacts.form')).toBeNull();
    expect(page.all('health.contact.name')).toEqual(['Mirjam', 'Paul', 'Ruth']);
  });

  // REQ-CUST-GOV-051: a role of the school or the family's own words, and what each number is.
  it('asks for a role, takes the words of the family instead, and says what a number is', async () => {
    const own = EmergencyContact.fromPartial({
      id: 'x',
      name: 'Paul',
      relationship: 'Götti',
      phones: ['+41440003344'],
      phoneKinds: [PhoneKind.PHONE_KIND_WORK],
      email: 'paul@example.ch',
    });
    const sent: SaveEmergencyContactRequest[] = [];
    const list = { rowVersion: 1n, contacts: [own] };
    const page = await render(ContactsCard, {
      contactList: () => Promise.resolve({ list, canEdit: true, roles }),
      saveContact: (request: SaveEmergencyContactRequest) => {
        sent.push(request);
        return request.email === 'kein' ? refused(GrpcStatus.INVALID_ARGUMENT, 'email') : Promise.resolve(list);
      },
    });
    expect(page.text('health.contact.meta')).toBe('Götti · +41 44 000 33 44 · paul@example.ch');
    await page.click('health.contact.edit');
    expect(page.typed('health.contacts.form.relationship')).toBe('Götti');
    await page.type('health.contacts.form.relationship', ' ');
    await page.type('health.contacts.form.phone2', '079 000 33 44');
    await page.click('health.contacts.form.save');
    expect(page.text('health.contacts.form')).toContain('Bitte eine Rolle wählen.');
    await page.choose('health.contacts.form.role', 'Grossmutter');
    expect(page.at('health.contacts.form.relationship')).toBeNull();
    await page.type('health.contacts.form.email', 'kein');
    await page.click('health.contacts.form.save');
    expect(page.text('health.contacts.form')).toContain('Bitte eine gültige E-Mail-Adresse eingeben.');
    await page.type('health.contacts.form.email', '');
    await page.click('health.contacts.form.save');
    expect(sent.map((r) => [r.roleId, r.relationship, r.phoneKinds])).toEqual(
      [1, 2].map(() => ['g', '', [PhoneKind.PHONE_KIND_WORK, PhoneKind.PHONE_KIND_MOBILE]]),
    );
  });

  it('shows and keeps nothing of the child before', async () => {
    const waiting: ((list: unknown) => void)[] = [];
    const page = await render(ContactsCard, {
      contactList: (id: string) =>
        Promise.resolve({ list: { rowVersion: 1n, contacts: [contact(id, true)] }, canEdit: true, roles }),
      saveContact: () => new Promise((resolve) => waiting.push(resolve)),
    });
    await page.click('health.contacts.add');
    await page.type('health.contacts.form.name', 'Ruth');
    await page.type('health.contacts.form.phone', '044 000 33 44');
    await page.choose('health.contacts.form.role', 'Grossmutter');
    await page.click('health.contacts.form.save');
    await page.input('studentId', 'nora');
    expect(page.at('health.contacts.form')).toBeNull();
    waiting[0]({ rowVersion: 2n, contacts: [contact('leo', true), contact('Ruth', false)] });
    await page.settle();
    expect(page.all('health.contact.name')).toEqual(['nora']);
  });
});

describe('Einzelfall', () => {
  afterEach(() => vi.useRealTimers());

  it('takes what was read off the page after ten minutes, and when the family changes something', async () => {
    const answer = ReadHealthInSingleCaseResponse.fromPartial({ student: LEO, emergencyHint: { text: 'EpiPen' } });
    const page = await render(SingleCasePage, { singleCase: () => Promise.resolve(answer) }, Role.ROLE_SCHOOL_ADMIN);
    const read = async () => {
      await page.type('case.reason', 'Rettungsdienst');
      await page.click('case.confirm');
    };
    await page.click('case.confirm');
    expect(page.text('case.ask')).toContain('Bitte einen Grund angeben.');
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    await read();
    expect(page.text('case.hint')).toBe('EpiPen');
    vi.advanceTimersByTime(SHOWN_MS - 1);
    await page.settle();
    expect(page.at('case.read')).not.toBeNull();
    vi.advanceTimersByTime(1);
    await page.settle();
    expect(page.at('case.read')).toBeNull();
    expect(page.typed('case.reason')).toBe('');
    await read();
    page.health.set({ studentId: 'nora' });
    await page.settle();
    expect(page.at('case.read')).not.toBeNull();
    page.health.set({ studentId: 'leo' });
    await page.settle();
    expect(page.at('case.read')).toBeNull();
  });
});

describe('Notfall', () => {
  it('sends the key of a tap that got no answer again, and a new one for the next time', async () => {
    const keys: string[] = [];
    let online = false;
    const page = await render(
      EmergencyPage,
      {
        atSchool: () => Promise.resolve([LEO]),
        emergency: (key: string) => {
          keys.push(key);
          const card = { student: LEO, readAt: new Date('2027-01-11T07:13:00Z') };
          return online
            ? Promise.resolve(
                OpenEmergencyCardInEmergencyResponse.fromPartial({
                  card,
                  toldNames: ['Mirjam Keller'],
                  schoolAdminsTold: true,
                }),
              )
            : refused(GrpcStatus.UNAVAILABLE, 'gone');
        },
      },
      Role.ROLE_TEACHER,
    );
    expect(page.at('emergency.student')).toBeNull();
    await page.type('emergency.search', 'KELL');
    await page.click('emergency.student');
    online = true;
    await page.click('emergency.student');
    expect(page.text('emergency.name')).toBe('Leo Keller');
    expect(page.text('emergency.logged')).toContain('Mirjam Keller');
    await page.click('emergency.another');
    await page.type('emergency.search', 'leo');
    await page.click('emergency.student');
    expect(keys[1]).toBe(keys[0]);
    expect(keys[2]).not.toBe(keys[1]);
  });

  it('tells the family once when the child is tapped again while her card loads', async () => {
    const keys: string[] = [];
    const lost: ((error: unknown) => void)[] = [];
    const page = await render(
      EmergencyPage,
      {
        atSchool: () => Promise.resolve([LEO]),
        emergency: (key: string) => {
          keys.push(key);
          return new Promise((_, reject) => lost.push(reject));
        },
      },
      Role.ROLE_TEACHER,
    );
    await page.type('emergency.search', 'leo');
    await page.click('emergency.student');
    await page.click('emergency.student');
    expect(keys).toHaveLength(1);
    // The answer got lost: the third tap is still the same opening.
    lost[0](new GrpcError(GrpcStatus.UNAVAILABLE, 'gone'));
    await page.settle();
    await page.click('emergency.student');
    expect(keys).toEqual([keys[0], keys[0]]);
  });

  it('keeps the key of a child while she looks for another one and comes back', async () => {
    const NORA = { ...LEO, id: 'nora', firstName: 'Nora' };
    const asked: [string, string][] = [];
    const waiting: (() => void)[] = [];
    const page = await render(
      EmergencyPage,
      {
        atSchool: () => Promise.resolve([LEO, NORA]),
        emergency: (key: string, id: string) => {
          asked.push([id, key]);
          return new Promise((resolve) =>
            waiting.push(() =>
              resolve(
                OpenEmergencyCardInEmergencyResponse.fromPartial({ card: { student: id === 'leo' ? LEO : NORA } }),
              ),
            ),
          );
        },
      },
      Role.ROLE_TEACHER,
    );
    const tap = async (name: string) => {
      await page.type('emergency.search', name);
      await page.click('emergency.student');
    };
    await tap('leo');
    await tap('nora');
    waiting.shift()!();
    await page.settle();
    await tap('leo');
    waiting.shift()!();
    await page.settle();
    expect(asked.map(([id]) => id)).toEqual(['leo', 'nora', 'leo']);
    expect(asked[2][1]).toBe(asked[0][1]);
    expect(asked[1][1]).not.toBe(asked[0][1]);
  });
});

describe('the open card', () => {
  const contact = (name: string) => EmergencyContact.fromPartial({ id: name, name, phones: ['+41790001122'] });
  const card = (hint: string, names: string[]) => ({
    student: LEO,
    emergencyHint: { text: hint, unreadable: false, givenUp: false },
    contacts: names.map(contact),
  });

  it('is read once more when the family changes something while it loads', async () => {
    const waiting: ((answer: OpenEmergencyCardResponse) => void)[] = [];
    let contacts = ['Mirjam'];
    const page = await render(
      EmergencyCardPage,
      {
        openCard: () => new Promise((resolve) => waiting.push(resolve)),
        contactList: () => Promise.resolve({ list: { contacts: contacts.map(contact) } }),
      },
      Role.ROLE_TEACHER,
    );
    page.health.set({ studentId: 'leo', rowVersion: 2n });
    await page.settle();
    expect(waiting).toHaveLength(2);
    contacts = ['Ruth', 'Mirjam'];
    page.contacts.set({ studentId: 'leo' });
    await page.settle();
    waiting[0](OpenEmergencyCardResponse.fromPartial({ card: card('alt', ['Mirjam']) }));
    await page.settle();
    expect(page.at('card.hint.text')).toBeNull();
    waiting[1](OpenEmergencyCardResponse.fromPartial({ card: card('neu', ['Mirjam']) }));
    await page.settle();
    expect(page.text('card.hint.text')).toBe('neu');
    expect(page.all('card.contact.name')).toEqual(['Ruth', 'Mirjam']);
  });

  it('never brings a child back whose answer comes late, and names whom to call', async () => {
    const nora = { ...LEO, id: 'nora', firstName: 'Nora' };
    const waiting: [string, (answer: OpenEmergencyCardInEmergencyResponse) => void][] = [];
    const page = await render(
      EmergencyPage,
      {
        atSchool: () => Promise.resolve([LEO, nora]),
        emergency: (_: string, id: string) => new Promise((resolve) => waiting.push([id, resolve])),
      },
      Role.ROLE_TEACHER,
    );
    const open = async (name: string) => {
      await page.type('emergency.search', name);
      await page.click('emergency.student');
    };
    const answer = (student: typeof LEO) =>
      OpenEmergencyCardInEmergencyResponse.fromPartial({
        card: { ...card('x', ['Mirjam']), student },
        schoolAdminsTold: true,
        callNames: ['Reto Wyss'],
      });
    await open('leo');
    await open('nora');
    waiting[0][1](answer(LEO));
    await page.settle();
    expect(page.at('emergency.name')).toBeNull();
    expect(waiting.map(([id]) => id)).toEqual(['leo', 'nora']);
    waiting[1][1](answer(nora));
    await page.settle();
    expect(page.text('emergency.name')).toBe('Nora Keller');
    expect(page.text('emergency.logged')).toContain(
      'Alle Schulleitungen sind informiert, ohne Angabe zur Gesundheit. Ruf Reto Wyss an.',
    );
    // A change of the family reads the card again; she goes on to another child before the answer comes.
    page.health.set({ studentId: 'nora', rowVersion: 5n });
    await page.settle();
    await page.click('emergency.another');
    waiting[2][1](answer(nora));
    await page.settle();
    expect(page.at('emergency.name')).toBeNull();
    expect(page.at('emergency.search')).not.toBeNull();
  });

  it('follows the contacts and the family in an emergency too, also while it loads, and tells nobody again', async () => {
    const keys: string[] = [];
    const waiting: ((answer: OpenEmergencyCardInEmergencyResponse) => void)[] = [];
    const page = await render(
      EmergencyPage,
      {
        atSchool: () => Promise.resolve([LEO]),
        emergency: (key: string) => {
          keys.push(key);
          return new Promise((resolve) => waiting.push(resolve));
        },
      },
      Role.ROLE_TEACHER,
    );
    await page.type('emergency.search', 'leo');
    await page.click('emergency.student');
    page.health.set({ studentId: 'leo', rowVersion: 2n });
    await page.settle();
    waiting[0](OpenEmergencyCardInEmergencyResponse.fromPartial({ card: card('alt', ['Mirjam']) }));
    await page.settle();
    expect(waiting).toHaveLength(2);
    waiting[1](OpenEmergencyCardInEmergencyResponse.fromPartial({ card: card('neu', ['Mirjam']) }));
    await page.settle();
    expect(page.text('card.hint.text')).toBe('neu');
    expect(page.text('emergency.logged')).toContain(
      'Niemand ist informiert. Ruf auch die Schulleitung an. Ruf die Eltern an.',
    );
    page.contacts.set({ studentId: 'leo' });
    await page.settle();
    waiting[2](OpenEmergencyCardInEmergencyResponse.fromPartial({ card: card('neu', ['Ruth', 'Mirjam']) }));
    await page.settle();
    expect(page.all('card.contact.name')).toEqual(['Ruth', 'Mirjam']);
    expect(new Set(keys).size).toBe(1);
    page.contacts.set({ studentId: 'nora' });
    await page.settle();
    expect(waiting).toHaveLength(3);
  });
});

describe('Notfall ohne Verbindung', () => {
  const answer = (hint: string) =>
    OpenEmergencyCardInEmergencyResponse.fromPartial({
      card: { student: LEO, emergencyHint: { text: hint } },
      schoolAdminsTold: true,
    });

  it('says so, tries again at once and opens the card she tapped for when it is back, with one key', async () => {
    const calls: { key: string; id: string; stopped: boolean }[] = [];
    let reconnects = 0;
    let lists = 0;
    const answers: ((a: OpenEmergencyCardInEmergencyResponse) => void)[] = [];
    const page = await render(
      EmergencyPage,
      {
        atSchool: () => (++lists === 1 ? refused(GrpcStatus.UNAVAILABLE, 'gone') : Promise.resolve([LEO])),
        reconnect: () => reconnects++,
        emergency: (key: string, id: string, stop: Observable<unknown>) =>
          new Promise((resolve, reject) => {
            const call = { key, id, stopped: false };
            calls.push(call);
            answers.push(resolve);
            stop.subscribe(() => {
              call.stopped = true;
              reject(new Error('taken back'));
            });
          }),
      },
      Role.ROLE_TEACHER,
    );
    expect(page.at('emergency.failed')).not.toBeNull();
    page.connected.set(false);
    await page.settle();
    expect(page.text('emergency.offline')).toContain('Die Karten lassen sich jetzt nicht öffnen.');
    page.connected.set(true);
    await page.settle();
    // The list came with the second try, and the message of the first one is gone.
    expect(page.at('emergency.failed')).toBeNull();
    await page.type('emergency.search', 'leo');
    page.connected.set(false);
    await page.settle();
    expect([calls.length, reconnects]).toEqual([0, 0]);
    await page.click('emergency.student');
    expect([calls.length, reconnects]).toEqual([0, 1]);
    expect(page.text('emergency.offline')).toContain('Die Karte von Leo Keller öffnet sich');

    page.connected.set(true);
    await page.settle();
    expect(calls).toHaveLength(1);
    expect(page.text('emergency.opening')).toBe('Die Karte wird geöffnet …');
    // It goes again while the card is on its way: the call is taken back and made again, as the same opening.
    page.connected.set(false);
    await page.settle();
    expect(calls[0].stopped).toBe(true);
    expect(page.text('emergency.offline')).toContain('Es wird weiter versucht');
    page.connected.set(true);
    await page.settle();
    expect(calls).toHaveLength(2);
    expect(calls[1].key).toBe(calls[0].key);
    answers[1](answer('neu'));
    await page.settle();
    expect(page.text('card.hint.text')).toBe('neu');
  });

  it('names the child she went on from: whose card was opened, and who knows', async () => {
    const NORA = { ...LEO, id: 'nora', firstName: 'Nora' };
    const calls: { key: string; id: string; done: (a: OpenEmergencyCardInEmergencyResponse) => void }[] = [];
    const page = await render(
      EmergencyPage,
      {
        atSchool: () => Promise.resolve([LEO, NORA]),
        reconnect: () => undefined,
        emergency: (key: string, id: string, stop: Observable<unknown>) =>
          new Promise((done, reject) => {
            calls.push({ key, id, done });
            stop.subscribe(() => reject(new Error('taken back')));
          }),
      },
      Role.ROLE_TEACHER,
    );
    const opened = (student: typeof LEO) =>
      OpenEmergencyCardInEmergencyResponse.fromPartial({
        card: { student },
        schoolAdminsTold: true,
        toldNames: ['Mirjam Keller'],
      });
    await page.type('emergency.search', 'keller');
    const [leo, nora] = [0, 1].map((n) => () => {
      (page.el.querySelectorAll('[data-e2e="emergency.student"]')[n] as HTMLElement).click();
      return page.settle();
    });
    await leo();
    await nora();
    calls[0].done(opened(LEO));
    await page.settle();
    expect(page.text('emergency.also')).toBe(
      'Auch die Karte von Leo Keller wurde geöffnet. Alle Schulleitungen und Mirjam Keller sind informiert, ohne Angabe zur Gesundheit.',
    );
    expect(page.at('emergency.also.open')).toBeNull();
    calls[1].done(opened(NORA));
    await page.settle();
    expect(page.text('emergency.also')).toContain('Leo Keller');
  });

  describe('with a second child', () => {
    const NORA = { ...LEO, id: 'nora', firstName: 'Nora' };
    const setUp = async () => {
      const calls: { key: string; id: string; done: (student: typeof LEO) => void; fail: (e: unknown) => void }[] = [];
      const page = await render(
        EmergencyPage,
        {
          atSchool: () => Promise.resolve([LEO, NORA]),
          reconnect: () => undefined,
          emergency: (key: string, id: string, stop: Observable<unknown>) =>
            new Promise((resolve, reject) => {
              const done = (student: typeof LEO) =>
                resolve(
                  OpenEmergencyCardInEmergencyResponse.fromPartial({ card: { student }, schoolAdminsTold: true }),
                );
              calls.push({ key, id, done, fail: reject });
              stop.subscribe(() => reject(new Error('taken back')));
            }),
        },
        Role.ROLE_TEACHER,
      );
      await page.type('emergency.search', 'keller');
      const tap = async (n: number) => {
        page.el.querySelectorAll<HTMLElement>('[data-e2e="emergency.student"]')[n]!.click();
        await page.settle();
      };
      return { page, calls, leo: () => tap(0), nora: () => tap(1) };
    };
    const UNCLEAR = 'Unklar, ob die Karte von Leo Keller geöffnet wurde. Die Eltern sind vielleicht informiert.';

    it('says that Leo’s card may be open when she taps Nora only after the connection broke', async () => {
      const { page, calls, leo, nora } = await setUp();
      await leo();
      page.connected.set(false);
      await page.settle();
      // While the page still tries for Leo it says that, and nothing beside it.
      expect(page.text('emergency.offline')).toContain('Die Karte von Leo Keller öffnet sich');
      expect(page.at('emergency.also')).toBeNull();
      await nora();
      expect(page.text('emergency.also')).toBe(UNCLEAR);
      page.connected.set(true);
      await page.settle();
      expect(calls.map((c) => c.id)).toEqual(['leo', 'nora']);
      calls[1].done(NORA);
      await page.settle();
      expect([page.text('emergency.name'), page.text('emergency.also')]).toEqual(['Nora Keller', UNCLEAR]);
      // The same opening, whenever she asks for it.
      await page.click('emergency.also.open');
      expect(calls[2].key).toBe(calls[0].key);
      calls[2].done(LEO);
      await page.settle();
      expect([page.text('emergency.name'), page.at('emergency.also')]).toEqual(['Leo Keller', null]);
    });

    /** Nora's card is open, and nobody can tell whether Leo's was opened. */
    const noraOpen = async () => {
      const all = await setUp();
      await all.leo();
      await all.nora();
      all.page.connected.set(false);
      await all.page.settle();
      all.page.connected.set(true);
      await all.page.settle();
      all.calls[1].done(NORA);
      await all.page.settle();
      expect(all.page.text('emergency.name')).toBe('Nora Keller');
      return all;
    };

    it('never leaves Nora’s card standing while Leo’s is on its way or did not open', async () => {
      const { page, calls } = await noraOpen();
      await page.click('emergency.also.open');
      expect(page.at('emergency.name')).toBeNull();
      expect(page.text('emergency.opening')).toBe('Die Karte wird geöffnet …');
      calls[2].fail(new GrpcError(GrpcStatus.INTERNAL, 'broken'));
      await page.settle();
      expect(page.at('emergency.name')).toBeNull();
      expect(page.at('emergency.failed')).not.toBeNull();
      expect(page.text('emergency.also')).toBe(UNCLEAR);
    });

    it('says at once that Leo’s card is opened while Nora’s is being refreshed, and follows Nora’s until then', async () => {
      const { page, calls } = await noraOpen();
      page.health.set({ studentId: 'nora' });
      await page.settle();
      expect(calls.map((c) => c.id)).toEqual(['leo', 'nora', 'nora']);
      await page.click('emergency.also.open');
      expect([page.text('emergency.name'), page.text('emergency.opening')]).toEqual([
        'Nora Keller',
        'Die Karte wird geöffnet …',
      ]);
      // What came for Nora is hers, not a card beside another one.
      calls[2].done({ ...NORA, className: '3b' });
      await page.settle();
      expect(page.at('emergency.name')).toBeNull();
      expect(calls[3].id).toBe('leo');
      calls[3].done(LEO);
      await page.settle();
      expect([page.text('emergency.name'), page.at('emergency.also')]).toEqual(['Leo Keller', null]);
      // Nora's card was read: a call for her that breaks is no question any more.
      page.health.set({ studentId: 'leo' });
      await page.settle();
      expect(calls[4].id).toBe('leo');
      calls[4].done(LEO);
      await page.settle();
      expect(page.text('emergency.name')).toBe('Leo Keller');
    });

    it('never calls a card unclear that she has read', async () => {
      const { page, calls, nora } = await noraOpen();
      await page.click('emergency.another');
      await page.type('emergency.search', 'keller');
      await nora();
      expect(calls[2].id).toBe('nora');
      page.connected.set(false);
      await page.settle();
      await page.type('emergency.search', 'leo');
      page.el.querySelector<HTMLElement>('[data-e2e="emergency.student"]')!.click();
      await page.settle();
      expect(page.all('emergency.also').join()).not.toContain('Nora');
    });

    it('keeps Nora’s card without a connection, says so, and asks before Leo’s takes its place', async () => {
      const { page, calls } = await noraOpen();
      page.connected.set(false);
      await page.settle();
      expect(page.at('emergency.offline')).toBeNull();
      await page.click('emergency.also.open');
      expect(page.text('emergency.name')).toBe('Nora Keller');
      expect(page.text('emergency.offline')).toContain('Die Karten lassen sich jetzt nicht öffnen.');
      page.connected.set(true);
      await page.settle();
      expect([calls.length, page.text('emergency.name')]).toEqual([2, 'Nora Keller']);
      expect(page.text('emergency.ask')).toContain('Karte von Leo Keller jetzt öffnen?');
      await page.click('emergency.ask.open');
      calls[2].done(LEO);
      await page.settle();
      expect(page.text('emergency.name')).toBe('Leo Keller');
    });
  });

  it('takes everything back when she leaves, also the child she tapped second', async () => {
    const calls: { id: string; stopped: boolean }[] = [];
    const page = await render(
      EmergencyPage,
      {
        atSchool: () => Promise.resolve([LEO, { ...LEO, id: 'nora', firstName: 'Nora' }]),
        reconnect: () => undefined,
        emergency: (_: string, id: string, stop: Observable<unknown>) =>
          new Promise((_, reject) => {
            const call = { id, stopped: false };
            calls.push(call);
            stop.subscribe(() => {
              call.stopped = true;
              reject(new Error('taken back'));
            });
          }),
      },
      Role.ROLE_TEACHER,
    );
    await page.type('emergency.search', 'leo');
    await page.click('emergency.student');
    await page.type('emergency.search', 'nora');
    await page.click('emergency.student');
    page.destroy();
    for (let turn = 0; turn < 10; turn++) await Promise.resolve();
    page.connected.set(false);
    page.connected.set(true);
    for (let turn = 0; turn < 10; turn++) await Promise.resolve();
    expect(calls).toEqual([{ id: 'leo', stopped: true }]);
  });

  it('takes the tap back when she wants to leave, also when the way elsewhere does not open', async () => {
    const opened: string[] = [];
    const page = await render(
      EmergencyPage,
      {
        atSchool: () => Promise.resolve([LEO]),
        reconnect: () => undefined,
        emergency: (_: string, id: string) => {
          opened.push(id);
          return Promise.resolve(answer('neu'));
        },
      },
      Role.ROLE_TEACHER,
    );
    await page.type('emergency.search', 'leo');
    page.connected.set(false);
    await page.settle();
    await page.click('emergency.student');
    await TestBed.inject(Router)
      .navigateByUrl('/health/cards')
      .catch(() => false);
    await page.settle();
    expect(page.text('emergency.offline')).toContain('Die Karten lassen sich jetzt nicht öffnen.');
    page.connected.set(true);
    await page.settle();
    expect(opened).toEqual([]);
    await page.click('emergency.student');
    expect(opened).toEqual(['leo']);
  });

  it('tries once for repeated taps, and asks before it opens when the tap is older than two minutes', async () => {
    vi.useFakeTimers({ toFake: ['Date'] });
    try {
      let reconnects = 0;
      const opened: string[] = [];
      const page = await render(
        EmergencyPage,
        {
          atSchool: () => Promise.resolve([LEO]),
          reconnect: () => reconnects++,
          emergency: (_: string, id: string) => {
            opened.push(id);
            return Promise.resolve(answer('neu'));
          },
        },
        Role.ROLE_TEACHER,
      );
      await page.type('emergency.search', 'leo');
      page.connected.set(false);
      await page.settle();
      await page.click('emergency.student');
      await page.click('emergency.student');
      expect(reconnects).toBe(1);
      vi.setSystemTime(Date.now() + 121_000);
      page.connected.set(true);
      await page.settle();
      expect(opened).toEqual([]);
      expect(page.text('emergency.ask')).toContain('Karte von Leo Keller jetzt öffnen?');
      // It goes once more: the page tries again and asks again, it never opens by itself any more.
      page.connected.set(false);
      await page.settle();
      expect(page.at('emergency.ask')).toBeNull();
      page.connected.set(true);
      await page.settle();
      expect(opened).toEqual([]);
      await page.click('emergency.ask.open');
      expect(opened).toEqual(['leo']);
      expect(page.text('card.hint.text')).toBe('neu');
    } finally {
      vi.useRealTimers();
    }
  });

  it('keeps an open card when a refresh fails, and takes it away when it is refused', async () => {
    let next: () => Promise<OpenEmergencyCardInEmergencyResponse> = () => Promise.resolve(answer('alt'));
    const page = await render(
      EmergencyPage,
      { atSchool: () => Promise.resolve([LEO]), emergency: () => next() },
      Role.ROLE_TEACHER,
    );
    await page.type('emergency.search', 'leo');
    await page.click('emergency.student');
    next = () => refused(GrpcStatus.UNAVAILABLE, 'gone');
    page.health.set({ studentId: 'leo', rowVersion: 2n });
    await page.settle();
    expect(page.text('card.hint.text')).toBe('alt');
    page.connected.set(false);
    page.health.set({ studentId: 'leo', rowVersion: 3n });
    await page.settle();
    expect(page.text('card.hint.text')).toBe('alt');
    page.connected.set(true);
    next = () => refused(GrpcStatus.PERMISSION_DENIED, 'not_on_duty');
    page.health.set({ studentId: undefined });
    await page.settle();
    expect(page.at('card.hint.text')).toBeNull();
    expect(page.at('emergency.off')).not.toBeNull();
  });
});

describe('Zugriffe auf Gesundheitsdaten', () => {
  it('names every break and the backup that must be kept, and is not green when the check is too old', async () => {
    let check = AccessLogCheck.fromPartial({
      entries: 8n,
      brokenAt: 7n,
      brokenNos: [7n, 9n],
      backupName: '20270110T020000',
      goodExportAt: new Date('2027-01-10T01:00:00Z'),
    });
    const page = await render(
      HealthAccessPage,
      {
        accesses: () => Promise.resolve(ListHealthAccessResponse.fromPartial({})),
        check: () => Promise.resolve(check),
      },
      Role.ROLE_DPO_AUDITOR,
    );
    await page.click('access.check');
    expect(page.text('access.broken.text')).toContain('Betroffen sind 2 Einträge: 7, 9.');
    expect(page.text('access.broken.alert')).toContain('vor dem Vorfall ist 20270110T020000 vom 10.01.2027');
    expect(page.text('access.broken.alert')).toContain('Sie bleibt aufbewahrt, bis der Vorfall abgeschlossen ist');
    check = AccessLogCheck.fromPartial({ entries: 8n, lostIncidents: 1 });
    await page.click('access.check');
    expect(page.text('access.chain')).toBe('Vorfälle fehlen');
    expect(page.text('access.broken.text')).toBe('Im Protokoll fehlt 1 früherer Vorfall.');
    check = AccessLogCheck.fromPartial({ entries: 8n, lostIncidents: 3 });
    await page.click('access.check');
    expect(page.text('access.broken.text')).toBe('Im Protokoll fehlen 3 frühere Vorfälle.');
    check = AccessLogCheck.fromPartial({ entries: 8n, overdue: true, incidents: 2 });
    await page.click('access.check');
    expect(page.text('access.chain')).toBe('Nicht aktuell');
    expect(page.text('access.overdue')).toContain('mehr als 26 Stunden');
    expect(page.text('access.closed')).toBe('2 Vorfälle abgeschlossen');
  });

  it('shows the answer to the last filter, not to the one that came last', async () => {
    const waiting: ((answer: ListHealthAccessResponse) => void)[] = [];
    const asked: ListHealthAccessRequest[] = [];
    const page = await render(
      HealthAccessPage,
      {
        accesses: (request: ListHealthAccessRequest) => {
          asked.push(request);
          return new Promise((resolve) => waiting.push(resolve));
        },
        check: () => Promise.resolve(AccessLogCheck.fromPartial({ entries: 8n, brokenAt: 7n })),
      },
      Role.ROLE_DPO_AUDITOR,
    );
    const answer = (no: bigint, studentName: string) =>
      ListHealthAccessResponse.fromPartial({
        entries: [
          {
            no,
            studentName,
            aboutStudent: true,
            actorName: 'Lukas Meier',
            actorRoles: ['TEACHER'],
            action: HealthAccessAction.HEALTH_ACCESS_ACTION_READ,
            fields: ['emergency_card'],
            purpose: 'EMERGENCY_CARD',
          },
        ],
      });
    waiting[0](answer(9n, 'Alle'));
    await page.settle();
    for (const name of ['Nora', 'Leo']) {
      await page.type('access.child', name);
      page.at('access.child')!.dispatchEvent(new Event('change'));
      await page.settle();
    }
    expect(asked.map((r) => r.studentName)).toEqual(['', 'Nora', 'Leo']);
    waiting[2](answer(7n, 'Leo Keller'));
    await page.settle();
    waiting[1](answer(8n, 'Nora Keller'));
    await page.settle();
    expect(page.all('access.row.child')).toEqual(['Leo Keller']);
    expect(page.text('access.row')).toContain('Notfallkarte');
    await page.click('access.check');
    expect(page.at('access.broken')).not.toBeNull();
  });
});

describe('the grade in the settings', () => {
  const school = (coDecideGrade: number) => SchoolSettings.fromPartial({ version: 4n, coDecideGrade });

  async function panel(api: Record<string, unknown>) {
    const settings = signal(school(9));
    const page = await render(HealthSettingsPanel, {}, Role.ROLE_SCHOOL_ADMIN, [
      { provide: SettingsApi, useValue: { settings, load: () => Promise.resolve(), ...api } },
    ]);
    // The card shows once its texts are there.
    await TestBed.inject(I18n).register('health', healthDictionary);
    await page.settle();
    return { settings, page };
  }

  it('keeps the chosen grade when somebody else saved another one, until the new state is loaded', async () => {
    const { settings, page } = await panel({ save: () => refused(GrpcStatus.ABORTED, 'stale') });
    expect(page.text('settings.health.grade.value')).toBe('OS 7');
    expect(page.text('settings.health')).toContain(
      'Ab dieser Klasse gibt ein Kind mit eigener Anmeldung die Einwilligung',
    );
    await page.click('settings.health.edit');
    const select = page.at('settings.health.grade') as HTMLSelectElement;
    select.value = '11';
    select.dispatchEvent(new Event('change'));
    settings.set(school(10));
    await page.settle();
    await page.click('settings.health.save');
    expect((page.at('settings.health.grade') as HTMLSelectElement).value).toBe('11');
    await page.click('settings.health.failed.reload');
    expect((page.at('settings.health.grade') as HTMLSelectElement).value).toBe('10');
  });
});

describe('matches', () => {
  it('finds a name however it is written', () => {
    expect(matches('Leo Keller', ' LEO k')).toBe(true);
    expect(matches('Leo Keller', 'nora')).toBe(false);
  });
});
