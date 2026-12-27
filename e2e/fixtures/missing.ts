import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition, PersonKind } from '../../frontend/src/gen/schulkern/core/v1/people';
import { DayPart } from '../../frontend/src/gen/schulkern/core/v1/staff_plan';
import { Visit, VisitServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/visits';
import { withRpc } from './catalog';
import { phones } from './comm';
import type { Server } from './harness';
import type { Mail } from './mail';
import { guardianAccepts } from './week';

/** The family of a child who is missing after a drill (UJ-09.S89, S91): Julia Widmer, her mother Katrin and her father Urs. */
export const KATRIN = 'katrin.widmer@example.ch';
export const URS = { name: 'Urs Widmer', email: 'urs.widmer@example.ch' };
export const DANIEL = 'daniel.ryser@example.ch';

const people = MasterDataServiceDefinition;

/** The office adds Urs with custody and his number, and he accepts the invitation. */
export async function addFather(office: Page, urs: Page, server: Server, mail: Mail): Promise<void> {
  await withRpc(office, server, async ({ transport }) => {
    const { rows } = await firstValueFrom(
      transport.request(
        people,
        people.methods.listPeople,
        people.methods.listPeople.requestType.fromPartial({
          kind: PersonKind.PERSON_KIND_STUDENT,
          query: 'Julia Widmer',
          limit: 5,
        }),
      ),
    );
    await firstValueFrom(
      transport.request(people, people.methods.linkGuardian, {
        idempotencyKey: crypto.randomUUID(),
        studentId: rows[0]!.id,
        firstName: 'Urs',
        lastName: 'Widmer',
        email: URS.email,
        flags: {
          custody: true,
          academicView: true,
          billing: false,
          pickup: true,
          consentAuthority: true,
          infoOnly: false,
        },
        trialAddress: false,
        validFrom: undefined,
        validUntil: undefined,
        invite: false,
        restrictedPersonConfirmed: false,
      }),
    );
  });
  await phones(office, server, URS.name, { mobile: '079 000 11 22' });
  await guardianAccepts(office, urs, server, mail, URS, 'Noch nicht eingeladen');
}

/** A visit at Lernwil on Tuesday 2027-01-12, all day. */
export async function announceVisit(
  office: Page,
  server: Server,
  who: { firstName: string; lastName: string; eats?: boolean },
): Promise<void> {
  const service = VisitServiceDefinition;
  await withRpc(office, server, async ({ transport }) => {
    const { places, kinds } = await firstValueFrom(
      transport.request(service, service.methods.listVisits, { day: undefined }),
    );
    const visit = Visit.fromPartial({
      ...who,
      day: { year: 2027, month: 1, day: 12 },
      siteId: places!.sites.find((s) => s.name === 'Lernwil')!.id,
      parts: [DayPart.DAY_PART_MORNING, DayPart.DAY_PART_MIDDAY, DayPart.DAY_PART_AFTERNOON],
      kindId: kinds[0]!.id,
    });
    const request = { idempotencyKey: crypto.randomUUID(), visit };
    await firstValueFrom(transport.request(service, service.methods.saveVisit, request));
  });
}
