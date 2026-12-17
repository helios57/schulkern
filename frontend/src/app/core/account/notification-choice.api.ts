import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  AccountServiceDefinition,
  NotificationChoice,
  NotificationTopic,
} from '../../../gen/schulkern/account/v1/account';

/** The own choice how a topic is mailed (AccountService, slice 2E.3; REQ-CUST-COMM-011; board Account; UJ-11.S10, E10). */
@Injectable()
export class NotificationChoiceApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = AccountServiceDefinition;

  /** The topics of the enabled features with the person's choice, named in her language. */
  async topics(locale: string): Promise<readonly NotificationTopic[]> {
    return (
      await firstValueFrom(
        this.transport.request(this.service, this.service.methods.getNotificationPreferences, { locale }),
      )
    ).topics;
  }

  /** Saves the choice for one topic. */
  async choose(topic: string, choice: NotificationChoice, locale: string): Promise<NotificationTopic> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.setNotificationPreference, { topic, choice, locale }),
    );
    return answer.saved!;
  }
}
