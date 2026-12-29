import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CalendarGroup,
  ExportPersonCalendarResponse,
  ListPersonCalendarsResponse,
  OfficeCalendarServiceDefinition,
  PersonCalendar,
} from '../../../gen/schulkern/core/v1/calendars';

/** The calendars of other people for the office (OfficeCalendarService, slice 5A.4; board PersonCalendars). */
@Injectable()
export class PersonCalendarsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = OfficeCalendarServiceDefinition;

  /** The people of a group with whether they have a subscription link. */
  list(group: CalendarGroup): Promise<ListPersonCalendarsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listPersonCalendars, { group }));
  }

  /** The person's calendar as a file. */
  file(group: CalendarGroup, personId: string): Promise<ExportPersonCalendarResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.exportPersonCalendar, { group, personId }),
    );
  }

  /** Creates or renews the person's link; its path is returned this once. */
  async link(
    group: CalendarGroup,
    personId: string,
    renew: boolean,
  ): Promise<{ person: PersonCalendar; path: string }> {
    const answer = await firstValueFrom(
      renew
        ? this.transport.request(this.service, this.service.methods.renewPersonCalendarFeed, { group, personId })
        : this.transport.request(this.service, this.service.methods.createPersonCalendarFeed, { group, personId }),
    );
    return { person: answer.person!, path: answer.path };
  }
}
