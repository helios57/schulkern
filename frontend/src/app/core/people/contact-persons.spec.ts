import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GetContactPersonsResponse } from '../../../gen/schulkern/core/v1/lists';
import { I18n } from '../i18n/i18n';
import { ListsApi } from '../lists/lists.api';
import { listsDictionary } from '../lists/lists.i18n';
import { ContactPersons } from './contact-persons';

// REQ-CUST-GOV-051, REQ-CUST-SAFE-012; UJ-17.S122, E120, E124.
describe('the contact persons on the page of a child', () => {
  const roles = [
    { id: 'm', name: 'Mutter' },
    { id: 'v', name: 'Vater' },
  ];
  const reto = { id: 'g1', guardian: true, firstName: 'Reto', lastName: 'Wyss', roleId: 'v', role: 'Vater' };
  const verena = { id: 'c1', firstName: 'Verena Muster', roleId: 'm', role: 'Mutter' };
  const urs = { id: 'c2', firstName: 'Urs Hug', role: 'Nachbar' };

  async function render(state: object) {
    let answer = GetContactPersonsResponse.fromPartial(state);
    let refuse = false;
    let down = false;
    const changes = signal(0);
    const calls: string[] = [];
    const call = (text: string) => {
      calls.push(text);
      return refuse ? Promise.reject(new Error('gone')) : Promise.resolve();
    };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        {
          provide: ListsApi,
          useValue: {
            changes,
            persons: () => (down ? Promise.reject(new Error('offline')) : Promise.resolve(answer)),
            setGuardianRole: (s: string, g: string, r: string) => call(`set ${s} ${g} ${r}`),
            clearRole: (s: string, c: string) => call(`clear ${s} ${c}`),
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('lists', listsDictionary);
    const fixture = TestBed.createComponent(ContactPersons);
    fixture.componentRef.setInput('studentId', 'mael');
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="people.persons.${id}"]`)];
    const select = () => all('role')[0] as HTMLSelectElement;
    return {
      all,
      calls,
      select,
      choose: async (role: string) => {
        select().value = role;
        select().dispatchEvent(new Event('change'));
        await fixture.whenStable();
      },
      click: async (id: string) => {
        all(id)[0]!.click();
        await fixture.whenStable();
      },
      become: (next: object) => (answer = GetContactPersonsResponse.fromPartial(next)),
      refuse: () => (refuse = true),
      reload: async (fails: boolean) => {
        down = fails;
        changes.update((n) => n + 1);
        await fixture.whenStable();
      },
    };
  }

  it('shows after a refusal what is stored, not what was tried', async () => {
    const p = await render({ persons: [reto], roles });
    expect(p.select().value).toBe('v');
    p.refuse();
    await p.choose('m');
    expect(p.calls).toEqual(['set mael g1 m']);
    expect(p.select().value).toBe('v');
    expect(p.all('failed')).toHaveLength(1);
    expect(p.select().disabled).toBe(false);
  });

  it('keeps the role that was saved', async () => {
    const p = await render({ persons: [reto], roles });
    p.become({ persons: [{ ...reto, roleId: 'm', role: 'Mutter' }], roles });
    await p.choose('m');
    expect(p.select().value).toBe('m');
    expect(p.all('failed')).toHaveLength(0);
  });

  it('takes a role away from an emergency contact, and only a role of the list', async () => {
    const p = await render({ persons: [verena, urs], roles });
    expect(p.all('words').map((e) => e.textContent!.trim())).toEqual(['Mutter', 'Nachbar']);
    expect(p.all('clear')).toHaveLength(1);
    p.become({ persons: [{ ...verena, roleId: '', role: '' }, urs], roles });
    await p.click('clear');
    expect(p.calls).toEqual(['clear mael c1']);
    expect(p.all('words').map((e) => e.textContent!.trim())).toEqual(['keine Rolle', 'Nachbar']);
    expect(p.all('clear')).toHaveLength(0);
  });

  it('says whom the child is not handed over to, and lets her role go', async () => {
    const p = await render({ persons: [{ ...reto, forbidden: true }, verena], roles, notTo: ['Karl Hug'] });
    expect(p.all('notTo').map((e) => e.textContent!.trim())).toEqual(['Nicht an Karl Hug übergeben']);
    expect(p.all('forbidden').map((e) => e.textContent!.trim())).toEqual([
      'Das Kind wird dieser Person nicht übergeben.',
    ]);
    p.become({ persons: [{ ...reto, forbidden: true, roleId: '', role: '' }, verena], roles });
    await p.choose('');
    expect(p.calls).toEqual(['set mael g1 ']);
    expect(p.select().value).toBe('');
  });

  it('says that it did not load until it loads again', async () => {
    const p = await render({ persons: [reto], roles });
    await p.reload(true);
    expect(p.all('notLoaded')).toHaveLength(1);
    expect(p.select().value).toBe('v');
    await p.reload(false);
    expect(p.all('notLoaded')).toHaveLength(0);
  });
});
