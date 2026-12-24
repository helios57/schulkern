import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { GuardianFlags, Person, SetGuardianFlagsRequest } from '../../../gen/schulkern/core/v1/people';
import { PickupRestriction, PickupRestrictionState } from '../../../gen/schulkern/core/v1/pickup';
import { familyDictionary } from '../family/family.i18n';
import { PickupApi } from '../family/pickup.api';
import { I18n } from '../i18n/i18n';
import { GuardianRightsPage } from './guardian-rights.page';
import { PeopleApi } from './people.api';
import { peopleDictionary } from './people.i18n';

// UJ-10.S2, S3, S52, E5: the form of a guardian's rights for one child.

const day = (year: number, month: number, d: number) => ({ year, month, day: d });

/** Mael with his father, whose rights hold at the version given. */
const mael = (flags: Partial<GuardianFlags>, rowVersion: bigint, more: object = {}) =>
  Person.fromPartial({
    id: 'mael',
    firstName: 'Mael',
    lastName: 'Wyss',
    guardians: [{ guardianId: 'reto', name: 'Reto Wyss', flags, rowVersion, changedByName: 'Ruth Ammann', ...more }],
  });

describe('GuardianRightsPage', () => {
  async function render(
    guardian: string,
    options: {
      people?: Person[];
      defaults?: Partial<GuardianFlags>;
      refuse?: GrpcError;
      restricted?: PickupRestrictionState[];
      unknown?: boolean;
    },
  ) {
    const people = [...(options.people ?? [])];
    const sent: Record<string, unknown>[] = [];
    let refuse = options.refuse;
    const answer = (request: Record<string, unknown>) => {
      sent.push(request);
      const error = refuse;
      refuse = undefined;
      return error ? Promise.reject(error) : Promise.resolve({ id: 'x' });
    };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: ActivatedRoute, useValue: { snapshot: { paramMap: convertToParamMap({ id: 'mael', guardian }) } } },
        {
          provide: PeopleApi,
          useValue: {
            person: () => Promise.resolve(people.length > 1 ? people.shift() : people[0]),
            guardianDefaults: () => Promise.resolve(GuardianFlags.fromPartial(options.defaults ?? {})),
            setGuardianFlags: answer,
            linkGuardian: answer,
          },
        },
        {
          provide: PickupApi,
          useValue: {
            restrictions: () =>
              options.unknown
                ? Promise.reject(new GrpcError(GrpcStatus.UNAVAILABLE, 'x'))
                : Promise.resolve(
                    (options.restricted ?? []).map((state) =>
                      PickupRestriction.fromPartial({
                        id: 'r',
                        guardianId: 'reto',
                        personName: 'Reto Wyss',
                        reference: 'KESB 2027-014',
                        state,
                      }),
                    ),
                  ),
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('people', peopleDictionary);
    await i18n.register('family', familyDictionary);
    const gone = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
    const fixture = TestBed.createComponent(GuardianRightsPage);
    fixture.autoDetectChanges();
    const settle = async () => {
      for (let i = 0; i < 4; i++) await fixture.whenStable();
    };
    await settle();
    const el: HTMLElement = fixture.nativeElement;
    const at = <T extends HTMLElement = HTMLElement>(id: string) =>
      el.querySelector<T>(`[data-e2e="people.rights.${id}"]`);
    return {
      at,
      sent,
      gone,
      ticked: () =>
        [...el.querySelectorAll<HTMLInputElement>('[data-e2e^="people.rights.flag."]')]
          .filter((x) => x.checked)
          .map((x) => x.getAttribute('data-e2e')!.split('.').at(-1)),
      tick: async (id: string) => {
        at(id)!.click();
        await settle();
      },
      type: async (id: string, text: string) => {
        const field = at<HTMLInputElement>(id)!;
        field.value = text;
        field.dispatchEvent(new Event('input'));
        await settle();
      },
      save: async () => {
        el.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }));
        await settle();
      },
    };
  }

  it('gives a new person no right by itself, only what the school proposes', async () => {
    expect((await render('new', { people: [mael({}, 1n)] })).ticked()).toEqual([]);
    TestBed.resetTestingModule();
    expect((await render('new', { people: [mael({}, 1n)], defaults: { pickup: true } })).ticked()).toEqual(['pickup']);
  });

  it('asks for the reason, then sends the version it was opened with', async () => {
    const page = await render('reto', { people: [mael({ custody: true, billing: true }, 3n)] });
    await page.tick('flag.custody');
    await page.save();
    expect(page.sent).toEqual([]);
    expect(page.at('status')!.textContent).toContain('Begründung');
    await page.type('reason', ' Gerichtsentscheid ');
    await page.type('from', '01.03.2027');
    await page.save();
    const sent = page.sent[0] as unknown as SetGuardianFlagsRequest;
    expect(sent.rowVersion).toBe(3n);
    expect(sent.reason).toBe('Gerichtsentscheid');
    expect(sent.validFrom).toEqual(day(2027, 3, 1));
    expect(sent.flags).toMatchObject({ custody: false, billing: true });
    expect(page.gone).toHaveBeenCalledWith(['/people', 'mael'], { replaceUrl: true });
  });

  it('shows what somebody else changed meanwhile, keeps the reason and saves on the new version', async () => {
    const page = await render('reto', {
      people: [mael({ custody: true }, 3n), mael({ pickup: true }, 4n)],
      refuse: new GrpcError(GrpcStatus.ABORTED, 'stale'),
    });
    await page.type('reason', 'Vereinbarung');
    await page.save();
    expect(page.gone).not.toHaveBeenCalled();
    expect(page.at('overtaken')!.textContent).toContain('Ruth Ammann');
    expect(page.ticked()).toEqual(['pickup']);
    expect(page.at<HTMLTextAreaElement>('reason')!.value).toBe('Vereinbarung');
    await page.save();
    const [first, second] = page.sent;
    expect(second!['rowVersion']).toBe(4n);
    expect(second!['idempotencyKey']).not.toBe(first!['idempotencyKey']);
  });

  it('opens with what is planned for a later day', async () => {
    const planned = { plannedFlags: { pickup: true }, plannedFrom: day(2027, 3, 1), validUntil: day(2027, 7, 31) };
    const page = await render('reto', { people: [mael({ infoOnly: true }, 2n, planned)] });
    expect(page.ticked()).toEqual(['pickup']);
    expect(page.at<HTMLInputElement>('from')!.value).toBe('01.03.2027');
    expect(page.at<HTMLInputElement>('untilDay')!.value).toBe('31.07.2027');
  });

  it('leads to the one form for a restriction, or to the recorded one while it is not over', async () => {
    const people = [mael({ custody: true }, 1n)];
    const { PICKUP_RESTRICTION_STATE_ACTIVE: active, PICKUP_RESTRICTION_STATE_OVER: over } = PickupRestrictionState;
    const free = await render('reto', { people, restricted: [over] });
    expect(free.at('restriction.record')!.getAttribute('href')).toBe('/people/restrictions?student=mael&guardian=reto');
    TestBed.resetTestingModule();
    const named = await render('reto', { people, restricted: [active] });
    expect(named.at('restriction.record')).toBeNull();
    expect(named.at('restriction.text')!.textContent).toContain('KESB 2027-014');
  });

  it('never says that there is no restriction while it does not know', async () => {
    const page = await render('reto', { people: [mael({}, 1n)], unknown: true });
    expect(page.at('restriction.unknown')!.textContent).toContain('konnte nicht geladen werden');
    expect(page.at('restriction.none')).toBeNull();
    expect(page.at('restriction.record')).toBeNull();
  });

  it('repeats an unchanged form with its key and sends a corrected one with a new key', async () => {
    const lost = new GrpcError(GrpcStatus.UNAVAILABLE, 'lost');
    const page = await render('reto', { people: [mael({ custody: true }, 3n)], refuse: lost });
    await page.type('reason', 'Vereinbarung');
    await page.save();
    await page.save();
    await page.type('untilDay', '31.07.2027');
    await page.save();
    const keys = page.sent.map((r) => r['idempotencyKey']);
    expect(keys[1]).toBe(keys[0]);
    expect(keys[2]).not.toBe(keys[0]);
  });

  it('warns before it saves somebody whom a restriction may name, until another person is typed', async () => {
    const page = await render('new', {
      people: [mael({}, 1n)],
      refuse: new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'restricted_person'),
    });
    await page.type('firstName', 'Peter');
    await page.type('lastName', 'Muster');
    await page.type('email', 'peter@example.ch');
    await page.save();
    expect(page.at('restricted')!.textContent).toContain('nicht abholen darf');
    expect(page.gone).not.toHaveBeenCalled();
    await page.type('firstName', 'Petra');
    expect(page.at('restricted')).toBeNull();
    await page.type('firstName', 'Peter');
    await page.tick('restricted.anyway');
    expect(page.sent.map((r) => r['restrictedPersonConfirmed'])).toEqual([false, true]);
    expect(page.sent[1]!['idempotencyKey']).not.toBe(page.sent[0]!['idempotencyKey']);
    expect(page.gone).toHaveBeenCalledWith(['/people', 'mael'], { replaceUrl: true });
  });

  it.each([
    [GrpcStatus.INVALID_ARGUMENT, 'period', 'Der erste Tag ist heute oder später'],
    [GrpcStatus.ALREADY_EXISTS, 'linked', 'verknüpft'],
    [GrpcStatus.INTERNAL, 'x', 'nicht gespeichert'],
  ])('says why it was not saved and keeps the form (%s %s)', async (code, message, text) => {
    const page = await render('reto', { people: [mael({}, 1n)], refuse: new GrpcError(code, message) });
    await page.type('reason', 'Vereinbarung');
    await page.save();
    expect(page.at('status')!.textContent!.toLowerCase()).toContain(text.toLowerCase());
    expect(page.at<HTMLTextAreaElement>('reason')!.value).toBe('Vereinbarung');
  });
});
