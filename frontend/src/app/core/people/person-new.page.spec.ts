import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { TrialChild } from '../../../gen/schulkern/core/v1/letters';
import { I18n } from '../i18n/i18n';
import { LettersApi } from '../letters/letters.api';
import { SessionStore } from '../rpc/session.store';
import { PeopleApi } from './people.api';
import { peopleDictionary } from './people.i18n';
import { PersonNewPage } from './person-new.page';

// UJ-19.S52: a student who came for a trial is added with her first day, and only the office says whose the address of the trial is.
describe('PersonNewPage', () => {
  const address = { street: 'Ahornweg', buildingNumber: '4', postalCode: '9998', town: 'Lernwil', countryCode: 'CH' };
  const lina = TrialChild.fromPartial({ id: 'lina', firstName: 'Lina', lastName: 'Baumann', address });

  async function render(asked: string, trialChildren: () => Promise<unknown>) {
    vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    const sent: Record<string, unknown>[] = [];
    let refuse: GrpcError | undefined;
    const params = convertToParamMap(asked ? { trial: asked } : {});
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: ActivatedRoute, useValue: { snapshot: { queryParamMap: params } } },
        { provide: SessionStore, useValue: { view: () => Role.ROLE_SCHOOL_ADMIN, me: () => null, features: () => [] } },
        {
          provide: PeopleApi,
          useValue: {
            classes: () => Promise.resolve({ classes: [{ id: 'c1', name: '5. Klasse' }], teachers: [] }),
            createStudent: (request: Record<string, unknown>) => (
              sent.push(request),
              refuse ? Promise.reject(refuse) : Promise.resolve('new')
            ),
          },
        },
      ],
    });
    TestBed.overrideComponent(PersonNewPage, {
      set: { providers: [{ provide: LettersApi, useValue: { trialChildren } }] },
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('people', peopleDictionary);
    vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
    const fixture = TestBed.createComponent(PersonNewPage);
    const el: HTMLElement = fixture.nativeElement;
    const settle = async () => {
      for (let turn = 0; turn < 5; turn++) await fixture.whenStable();
    };
    await settle();
    const one = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
    const set = async (id: string, value: string, event = 'input') => {
      const input = one(id) as HTMLInputElement;
      input.value = value;
      input.dispatchEvent(new Event(event));
      await settle();
    };
    const click = async (id: string) => {
      one(id)!.click();
      await settle();
    };
    return {
      el,
      one,
      set,
      click,
      sent,
      refuseWith: (message: string) => (refuse = new GrpcError(GrpcStatus.INVALID_ARGUMENT, message)),
      placed: async () => {
        await set('people.new.grade', '5', 'change');
        await set('people.new.class', 'c1', 'change');
      },
    };
  }

  it('asks for the first day, and gives the address of the trial only to whom it is said to belong', async () => {
    const p = await render('lina', () => Promise.resolve({ children: [lina] }));
    await p.placed();
    for (const [first, here] of [
      ['Eva', true],
      ['Jan', false],
    ] as const) {
      await p.set('people.new.gFirst', first);
      await p.set('people.new.gLast', 'Baumann');
      await p.set('people.new.gEmail', `${first.toLowerCase()}@example.ch`);
      expect((p.one('people.new.gAddress') as HTMLInputElement).checked).toBe(false);
      if (here) await p.click('people.new.gAddress');
      await p.click('people.new.gAdd');
    }
    expect(p.el.querySelectorAll('[data-e2e="people.new.guardian.address"]')).toHaveLength(1);
    await p.click('people.new.save');
    expect(p.el.textContent).toContain('Bitte gib den ersten Schultag ein.');
    expect(p.sent).toEqual([]);
    await p.set('people.new.entered', '8.3.2027');
    p.refuseWith('entered_on');
    await p.click('people.new.save');
    expect(p.one('people.new.status')!.textContent).toContain('Bitte prüfe den ersten Schultag.');
    expect(p.sent[0]).toMatchObject({
      trialChildId: 'lina',
      enteredOn: { year: 2027, month: 3, day: 8 },
      guardians: [
        { firstName: 'Eva', trialAddress: true },
        { firstName: 'Jan', trialAddress: false },
      ],
    });
  });

  it('does not save before the trial child is loaded', async () => {
    let answer = () => Promise.reject(new GrpcError(GrpcStatus.UNAVAILABLE, 'x')) as Promise<unknown>;
    const p = await render('lina', () => answer());
    expect(p.one('trial.note')!.textContent).toContain('konnten nicht geladen werden');
    expect((p.one('people.new.save') as HTMLButtonElement).disabled).toBe(true);
    answer = () => Promise.resolve({ children: [lina] });
    await p.click('trial.retry');
    expect((p.one('people.new.firstName') as HTMLInputElement).value).toBe('Lina');
    expect((p.one('people.new.save') as HTMLButtonElement).disabled).toBe(false);
  });

  it('names an open trial child of the same name and takes her over', async () => {
    const p = await render('', () => Promise.resolve({ children: [lina] }));
    expect(p.one('trial.named')).toBeNull();
    await p.set('people.new.firstName', 'lina');
    await p.set('people.new.lastName', 'Baumann');
    expect(p.one('trial.named')!.textContent).toContain('Lina Baumann ist als Schnupperkind erfasst');
    await p.placed();
    await p.click('trial.take');
    expect(p.one('trial.named')).toBeNull();
    await p.set('people.new.entered', '8.3.2027');
    await p.click('people.new.save');
    expect(p.sent[0]).toMatchObject({ trialChildId: 'lina', firstName: 'Lina' });
  });
});
