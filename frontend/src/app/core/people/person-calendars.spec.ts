import { TestBed } from '@angular/core/testing';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { of } from 'rxjs';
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
