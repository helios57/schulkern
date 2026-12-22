import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { OverrideServiceDefinition, type OverrideRequest } from '../../frontend/src/gen/schulkern/core/v1/override';
import { EnrolmentAdminServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/enrolments';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import { rawRpc } from './rpc';

/**
 * The helpers of the journeys of the requests to the owners of soft rules (slice 2D.4; UJ-15.E2, E27, UJ-16.S24, UJ-17.S45,
 * S46, E21): the lists and decisions through a raw client, and the two commands that become a request.
 */
const overrides = OverrideServiceDefinition;
const plans = PlanServiceDefinition;
const admin = EnrolmentAdminServiceDefinition;

/** What a raw call answered: OK, or "<code>:<message>". */
export const outcome = (call: Promise<unknown>) =>
  call.then(
    () => 'OK',
    (error: { code?: number; message?: string }) => `${error.code}:${error.message}`,
  );

/** The requests the person of the page owns (the school admin: all), open or decided. */
export async function requestsOf(
  page: Page,
  server: { url: string },
  filter: { decided?: boolean; targetId?: string } = {},
): Promise<OverrideRequest[]> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return (
      await firstValueFrom(
        rpc.transport.request(overrides, overrides.methods.listOverrideRequests, {
          decided: filter.decided ?? false,
          studentId: '',
          targetId: filter.targetId ?? '',
        }),
      )
    ).requests;
  } finally {
    rpc.close();
  }
}

/** Decides a request through a raw client; the answer is OK or "<code>:<message>". */
export async function decideRaw(
  page: Page,
  server: { url: string },
  requestId: string,
  approve: boolean,
  reason: string,
): Promise<string> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await outcome(
      firstValueFrom(
        rpc.transport.request(overrides, overrides.methods.decideOverrideRequest, {
          idempotencyKey: crypto.randomUUID(),
          requestId,
          approve,
          reason,
        }),
      ),
    );
  } finally {
    rpc.close();
  }
}

/** The person of the page asks to remove an enrolment of a student after the window (the child's ID, '' for her own). */
export async function askToRemove(
  page: Page,
  server: { url: string },
  studentId: string,
  enrolmentId: string,
  reason = '',
): Promise<string> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const answer = await firstValueFrom(
      rpc.transport.request(plans, plans.methods.withdraw, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        enrolmentId,
        sendRequest: true,
        requestReason: reason,
        overrideReason: '',
      }),
    );
    return answer.requestId;
  } finally {
    rpc.close();
  }
}

/** The coach of a student asks for a place in a full offering; returns the request's ID. */
export async function askForPlace(
  page: Page,
  server: { url: string },
  studentId: string,
  offeringId: string,
  reason: string,
): Promise<string> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const answer = await firstValueFrom(
      rpc.transport.request(admin, admin.methods.enrolOverMaximum, {
        idempotencyKey: crypto.randomUUID(),
        offeringId,
        studentId,
        reason,
        sendRequest: true,
      }),
    );
    return answer.requestId;
  } finally {
    rpc.close();
  }
}

/** The enrolment of a student in an offering, as her plan lists it (id and status), or undefined. */
export async function enrolmentIn(
  page: Page,
  server: { url: string },
  studentId: string,
  offeringId: string,
  epochId = '',
): Promise<{ id: string; status: number } | undefined> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const plan = (await firstValueFrom(rpc.transport.request(plans, plans.methods.getPlan, { studentId, epochId })))
      .plan!;
    const found = plan.enrolments.find((e) => e.offeringId === offeringId);
    return found ? { id: found.id, status: found.status } : undefined;
  } finally {
    rpc.close();
  }
}
