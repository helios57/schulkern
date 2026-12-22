import { TestBed } from '@angular/core/testing';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { of } from 'rxjs';
import { CalendarKind } from '../../../gen/schulkern/account/v1/calendar';
import { CalendarApi } from './calendar.api';
import { CalendarExport } from './calendar-export';

/** The own calendar of a student who has left the school: her page says that a link shows nothing, and offers no new one. */
describe('CalendarExport', () => {
  const shown = async (left: boolean, active: boolean) => {
    const feeds = [{ kind: CalendarKind.CALENDAR_KIND_STUDENT, active, since: undefined, children: [], left }];
    TestBed.resetTestingModule();
    TestBed.configureTestingModule({
      providers: [
        CalendarApi,
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request: () => of({ feeds }) }) } },
      ],
    });
    const fixture = TestBed.createComponent(CalendarExport);
    fixture.componentRef.setInput('kind', CalendarKind.CALENDAR_KIND_STUDENT);
    fixture.detectChanges();
    // The dictionary of the account is loaded first.
    await vi.waitFor(() => {
      fixture.detectChanges();
      expect((fixture.nativeElement as HTMLElement).querySelector('[data-e2e="cal"]')).not.toBeNull();
    });
    return ['left', 'subscribe', 'renew'].filter(
      (id) => (fixture.nativeElement as HTMLElement).querySelector(`[data-e2e="cal.${id}"]`) !== null,
    );
  };

  it('says that a student has left and offers no new link', async () => {
    expect(await shown(false, false)).toEqual(['subscribe']);
    expect(await shown(true, false)).toEqual(['left']);
    expect(await shown(true, true)).toEqual(['left', 'renew']);
  });
});
