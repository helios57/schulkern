import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CalendarFeed,
  CalendarKind,
  CalendarServiceDefinition,
  ExportCalendarResponse,
  ListCalendarFeedsResponse,
} from '../../../gen/schulkern/account/v1/calendar';

/** The own calendar file and subscription links (CalendarService, slice 2E.2; boards MyWeek, TeacherWeek, Account). */
@Injectable()
export class CalendarApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = CalendarServiceDefinition;

  /** The calendars the person has, with whether a subscription link exists, and whether she is a demo visitor (no links). */
  list(): Promise<ListCalendarFeedsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listCalendarFeeds, {}));
  }

  /** The one-time file of today's state. */
  file(kind: CalendarKind): Promise<ExportCalendarResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.exportCalendar, { kind }));
  }

  /** Creates the subscription; the path of its URL is returned this once. */
  async create(kind: CalendarKind): Promise<{ feed: CalendarFeed; path: string }> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.createCalendarFeed, { kind }),
    );
    return { feed: answer.feed!, path: answer.path };
  }

  /** Replaces the secret of the subscription: the old URL is dead at once, the new path is returned this once. */
  async renew(kind: CalendarKind): Promise<{ feed: CalendarFeed; path: string }> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.renewCalendarFeed, { kind }),
    );
    return { feed: answer.feed!, path: answer.path };
  }
}
