import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { of } from 'rxjs';
import { Person } from '../../../gen/schulkern/core/v1/people';
import { PickupPersonMatch, PickupRestriction, PickupRestrictionState } from '../../../gen/schulkern/core/v1/pickup';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { StepUpCancelled } from '../auth/step-up';
import { I18n } from '../i18n/i18n';
import { PeopleApi } from '../people/people.api';
import { shellDictionary } from '../shell/shell.i18n';
import { peopleDictionary } from '../people/people.i18n';
import { SessionStore } from '../rpc/session.store';
import { familyDictionary } from './family.i18n';
import { PickupApi } from './pickup.api';
import { RestrictionsPage } from './restrictions.page';

// UJ-10.S3, S50, E51: the one form for a pickup restriction.

const { PICKUP_RESTRICTION_STATE_ACTIVE: active, PICKUP_RESTRICTION_STATE_OVER: over } = PickupRestrictionState;
const recorded = (reference: string, rowVersion: bigint, state = active) =>
  PickupRestriction.fromPartial({
    id: 'r1',
    studentName: 'Mael Wyss',
    personName: 'Reto Wyss',
    guardianId: 'reto',
    reference,
    validFrom: { year: 2027, month: 1, day: 11 },
    rowVersion,
    state,
  });

describe('RestrictionsPage', () => {
  async function render(view: Role, address: Record<string, string> = {}, first = [recorded('KESB 2027-014', 1n)]) {
    const store = {
      list: first,
      refuse: undefined as Error | undefined,
      read: undefined as Promise<void> | undefined,
      similar: [] as PickupPersonMatch[],
      wait: undefined as Promise<void> | undefined,
    };
    const sent: Record<string, unknown>[] = [];
    const answer = (request: Record<string, unknown>) => {
      sent.push(request);
      return store.refuse ? Promise.reject(store.refuse) : (store.wait ?? Promise.resolve());
    };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: ActivatedRoute, useValue: { queryParamMap: of(convertToParamMap(address)) } },
        {
          provide: SessionStore,
          useValue: { view: signal(view), me: signal({ today: { year: 2027, month: 1, day: 11 } }) },
        },
        {
          provide: PickupApi,
          useValue: {
            changes: signal(0),
            restrictions: () => (store.read ?? Promise.resolve()).then(() => store.list),
            save: answer,
            similar: () => Promise.resolve(store.similar),
            end: (r: PickupRestriction, mistaken: boolean, reason: string) =>
              answer({ ended: r.id, rowVersion: r.rowVersion, mistaken, reason }),
          },
        },
        {
          provide: PeopleApi,
          useValue: {
            list: () => Promise.resolve({ rows: [{ id: 'mael', firstName: 'Mael', lastName: 'Wyss' }] }),
            person: () =>
              Promise.resolve(Person.fromPartial({ guardians: [{ guardianId: 'reto', name: 'Reto Wyss' }] })),
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('people', peopleDictionary);
    await i18n.register('shell', shellDictionary);
    await i18n.register('family', familyDictionary);
    vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
    const fixture = TestBed.createComponent(RestrictionsPage);
    fixture.autoDetectChanges();
    const settle = async () => {
      for (let i = 0; i < 4; i++) await fixture.whenStable();
    };
    await settle();
    const el: HTMLElement = fixture.nativeElement;
    const at = <T extends HTMLElement = HTMLElement>(id: string) =>
      el.querySelector<T>(`[data-e2e="restrictions.${id}"]`);
    const click = async (id: string) => {
      at(id)!.click();
      await settle();
    };
    const type = async (id: string, text: string, event = 'input') => {
      const field = at<HTMLInputElement>(id)!;
      field.value = text;
      field.dispatchEvent(new Event(event));
      await settle();
    };
    const save = async () => {
      at('form')!.dispatchEvent(new Event('submit', { cancelable: true }));
      await settle();
    };
    const search = async (text: string) => {
      const field = el.querySelector<HTMLInputElement>('[data-e2e="search"]')!;
      field.value = text;
      field.dispatchEvent(new Event('input'));
      await settle();
    };
    return { at, click, search, type, save, sent, store, settle };
  }

  it('keeps the row that is being ended whatever is searched for', async () => {
    const page = await render(Role.ROLE_SCHOOL_ADMIN);
    await page.click('end');
    page.at<HTMLInputElement>('end.mistaken')!.click();
    await page.settle();
    await page.type('end.reason', 'Falsche Person');
    await page.search('niemand');
    expect(page.at<HTMLTextAreaElement>('end.reason')!.value).toBe('Falsche Person');
  });

  it('lets the secretary read and nothing else', async () => {
    const page = await render(Role.ROLE_SECRETARY, { student: 'mael' });
    expect(page.at('row.title')!.textContent!.trim()).toBe('Mael Wyss: nicht durch Reto Wyss');
    for (const id of ['form', 'record', 'edit', 'end']) expect(page.at(id), id).toBeNull();
  });

  it('opens from the rights of a guardian with the child, the person and today', async () => {
    const page = await render(Role.ROLE_SCHOOL_ADMIN, { student: 'mael', guardian: 'reto' });
    await page.type('form.reference', ' KESB 2027-015 ');
    await page.save();
    expect(page.sent).toHaveLength(1);
    expect(page.sent[0]).toMatchObject({
      studentId: 'mael',
      guardianId: 'reto',
      personName: '',
      reference: 'KESB 2027-015',
      validFrom: { year: 2027, month: 1, day: 11 },
      validUntil: undefined,
      rowVersion: 0n,
    });
    expect(page.at('note')!.textContent).toContain('Gespeichert');
  });

  it('opens no other form while one ends, so the answer clears nothing', async () => {
    const page = await render(Role.ROLE_SCHOOL_ADMIN, {}, [
      recorded('KESB 2027-014', 1n),
      PickupRestriction.fromPartial({ ...recorded('KESB 2027-015', 1n), id: 'r2', calendarEnded: true }),
    ]);
    expect(page.at('row.calendar')!.textContent).toContain('Kalender-Link des Kindes wurde beendet');
    let ended: () => void = () => undefined;
    page.store.wait = new Promise<void>((resolve) => (ended = resolve));
    await page.click('end');
    await page.click('end.confirm');
    // The other row has its buttons still; the first one is the row that ends.
    expect(page.at('edit')!.hasAttribute('disabled')).toBe(true);
    expect(page.at('record')!.hasAttribute('disabled')).toBe(true);
    ended();
    await page.settle();
    await page.click('edit');
    expect(page.at('form')).not.toBeNull();
  });

  it('takes the next click at once after a save, while the list is still read', async () => {
    const page = await render(Role.ROLE_SCHOOL_ADMIN);
    await page.click('edit');
    page.store.read = new Promise<void>(() => undefined);
    await page.save();
    expect(page.at('note')!.textContent).toContain('Gespeichert');
    await page.click('edit');
    expect(page.at('form.save')!.hasAttribute('disabled')).toBe(false);
  });

  it('sends the name of somebody without an account, and nothing before every field is right', async () => {
    const page = await render(Role.ROLE_SCHOOL_ADMIN);
    await page.click('record');
    await page.type('form.child', 'mael', 'change');
    await page.type('form.person', 'other', 'change');
    await page.type('form.reference', 'KESB 2027-020');
    await page.type('form.until', '10.01.2027');
    await page.save();
    expect(page.sent).toEqual([]);
    await page.type('form.name', 'Peter Muster');
    await page.type('form.until', '31.07.2027');
    await page.save();
    expect(page.sent[0]).toMatchObject({
      guardianId: '',
      personName: 'Peter Muster',
      validUntil: { year: 2027, month: 7, day: 31 },
    });
  });

  it('keeps what was typed when somebody else was faster, until the new state is loaded', async () => {
    const page = await render(Role.ROLE_SCHOOL_ADMIN);
    await page.click('edit');
    await page.type('form.reference', 'KESB 2027-030');
    page.store.refuse = new GrpcError(GrpcStatus.ABORTED, 'stale');
    page.store.list = [recorded('KESB 2027-031', 2n)];
    await page.save();
    expect(page.at('stale')).not.toBeNull();
    expect(page.at<HTMLInputElement>('form.reference')!.value).toBe('KESB 2027-030');
    expect(page.at<HTMLButtonElement>('form.save')!.disabled).toBe(true);
    await page.click('stale.reload');
    expect(page.at<HTMLInputElement>('form.reference')!.value).toBe('KESB 2027-031');
    page.store.refuse = undefined;
    await page.save();
    expect(page.sent.map((r) => r['rowVersion'])).toEqual([1n, 2n]);
  });

  it('asks who the person is when an account has the name, and sends the answer', async () => {
    const page = await render(Role.ROLE_SCHOOL_ADMIN);
    page.store.similar = [
      PickupPersonMatch.fromPartial({ userId: 'u1', name: 'Peter Muster', roles: [Role.ROLE_TEACHER] }),
      PickupPersonMatch.fromPartial({ userId: 'u2', name: 'Peter Hans Muster', children: ['Lina Graf'] }),
    ];
    await page.click('record');
    await page.type('form.child', 'mael', 'change');
    await page.type('form.person', 'other', 'change');
    await page.type('form.name', 'Peter Muster');
    await page.type('form.reference', 'KESB 2027-020');
    page.store.refuse = new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'similar_person');
    await page.save();
    expect(page.at('form.matches')!.textContent).toContain('Peter Muster (Lehrperson)');
    expect(page.at('form.matches')!.textContent).toContain('Kinder: Lina Graf');
    expect(page.at<HTMLInputElement>('form.reference')!.value).toBe('KESB 2027-020');
    page.store.refuse = undefined;
    await page.save();
    expect(page.sent).toHaveLength(1);
    expect(page.at('form.match.error')).not.toBeNull();
    await page.click('form.match.nobody');
    await page.save();
    expect(page.sent[1]).toMatchObject({ personName: 'Peter Muster', userId: '', otherUserIds: ['u1', 'u2'] });
  });

  it('says in red that an account with the name came later, until it is decided', async () => {
    const matches = [PickupPersonMatch.fromPartial({ userId: 'u1', name: 'Peter Muster' })];
    const later = { ...recorded('KESB 2027-020', 3n), personName: 'Peter Muster', guardianId: '', matches };
    const page = await render(Role.ROLE_SCHOOL_ADMIN, {}, [later]);
    expect(page.at('row.matches')!.textContent).toContain('Peter Muster');
    await page.click('row.matches.decide');
    await page.click('form.match');
    await page.save();
    expect(page.sent[0]).toMatchObject({ restrictionId: 'r1', rowVersion: 3n, userId: 'u1', otherUserIds: [] });
  });

  it('ends one that was recorded by mistake only with a reason, and shows it so', async () => {
    const page = await render(Role.ROLE_SCHOOL_ADMIN);
    await page.click('end');
    await page.click('end.mistaken');
    await page.click('end.confirm');
    expect(page.sent).toEqual([]);
    expect(page.at('end.error')!.textContent).toContain('was falsch war');
    await page.type('end.reason', ' Falsches Kind ');
    page.store.list = [{ ...recorded('KESB 2027-014', 2n, over), mistaken: true, endReason: 'Falsches Kind' }];
    await page.click('end.confirm');
    expect(page.sent[0]).toMatchObject({ mistaken: true, reason: 'Falsches Kind' });
    expect(page.at('row.state')!.textContent).toContain('Irrtümlich erfasst');
    expect(page.at('row.reason')!.textContent).toContain('Falsches Kind');
  });

  it('keeps what was typed when the second factor is not entered', async () => {
    const page = await render(Role.ROLE_SCHOOL_ADMIN);
    await page.click('edit');
    await page.type('form.until', '31.07.2027');
    page.store.refuse = new StepUpCancelled();
    await page.save();
    expect(page.at('form.error')).toBeNull();
    expect(page.at<HTMLInputElement>('form.until')!.value).toBe('31.07.2027');
  });

  it('asks before it ends one, and says so when it is over already', async () => {
    const page = await render(Role.ROLE_SCHOOL_ADMIN);
    await page.click('end');
    expect(page.sent).toEqual([]);
    page.store.refuse = new GrpcError(GrpcStatus.ABORTED, 'stale');
    page.store.list = [recorded('KESB 2027-014', 2n, over)];
    await page.click('end.confirm');
    expect(page.sent).toEqual([{ ended: 'r1', rowVersion: 1n, mistaken: false, reason: '' }]);
    await page.click('stale.reload');
    expect(page.at('note')!.textContent).toContain('inzwischen beendet');
    expect(page.at('edit')).toBeNull();
  });
});
