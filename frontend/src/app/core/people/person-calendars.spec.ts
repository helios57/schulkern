import { TestBed } from '@angular/core/testing';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { of } from 'rxjs';
import { PersonCalendars, matching } from './person-calendars';

const person = (name: string) => ({
  personId: name,
  name,
  className: '',
  grade: 0,
  active: false,
  since: undefined,
  locked: false,
  enrolled: true,
});

describe('the search of the calendars', () => {
  const people = ['Tim Aebi', 'Leo Keller', 'Nora Keller', 'Léa Köhli'].map(person);

  it('finds every word of the search, in any order and case', () => {
    expect(matching(people, '').length).toBe(4);
    expect(matching(people, 'KELLER').map((p) => p.name)).toEqual(['Leo Keller', 'Nora Keller']);
    expect(matching(people, ' keller  le ').map((p) => p.name)).toEqual(['Leo Keller', 'Nora Keller']);
    expect(matching(people, 'keller leo').map((p) => p.name)).toEqual(['Leo Keller']);
    expect(matching(people, 'kö').map((p) => p.name)).toEqual(['Léa Köhli']);
    expect(matching(people, 'meier')).toEqual([]);
  });
});

describe('PersonCalendars', () => {
  it('offers no link for a locked account', async () => {
    const people = [person('Leo Keller'), { ...person('Nora Keller'), active: true, locked: true }];
    const transport = { request: () => of({ people, demo: false }) };
    TestBed.configureTestingModule({
      providers: [{ provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } }],
    });
    const fixture = TestBed.createComponent(PersonCalendars);
    await fixture.whenStable();
    const rows = [...(fixture.nativeElement as HTMLElement).querySelectorAll('[data-e2e="calendars.row"]')];
    expect(rows.map((r) => r.querySelectorAll('[data-e2e="calendars.file"]').length)).toEqual([1, 1]);
    expect(rows.map((r) => r.querySelectorAll('[data-e2e="calendars.feed"]').length)).toEqual([1, 0]);
  });
});
