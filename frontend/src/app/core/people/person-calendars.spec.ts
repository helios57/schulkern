import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { of } from 'rxjs';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../rpc/session.store';
import { PersonCalendars } from './person-calendars';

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

describe('PersonCalendars', () => {
  it('is the tab Kalender of the people and offers no link for a locked account', async () => {
    const people = [person('Leo Keller'), { ...person('Nora Keller'), active: true, locked: true }];
    const transport = { request: () => of({ people, demo: false }) };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: SessionStore, useValue: { view: () => Role.ROLE_SECRETARY, features: () => ['epochs'] } },
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } },
      ],
    });
    const fixture = TestBed.createComponent(PersonCalendars);
    await fixture.whenStable();
    const tab = (fixture.nativeElement as HTMLElement).querySelector('[data-e2e="people.tab.calendars"]');
    expect(tab?.getAttribute('href')).toBe('/people/calendars');
    const rows = [...(fixture.nativeElement as HTMLElement).querySelectorAll('[data-e2e="calendars.row"]')];
    expect(rows.map((r) => r.querySelectorAll('[data-e2e="calendars.file"]').length)).toEqual([1, 1]);
    expect(rows.map((r) => r.querySelectorAll('[data-e2e="calendars.feed"]').length)).toEqual([1, 0]);
  });
});
