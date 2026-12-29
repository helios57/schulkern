import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { OverrideServiceDefinition, type OverrideRequest } from '../../frontend/src/gen/schulkern/core/v1/override';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import { rawRpc } from './rpc';

/**
 * The helpers of the journeys of the requests to the owners of soft rules (slice 2D.4; UJ-03.E8): the lists and decisions through a raw
 * client, and the removal by the coach after the window (UJ-15.E2).
 */
const overrides = OverrideServiceDefinition;
const plans = PlanServiceDefinition;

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
  filter: { decided?: boolean } = {},
): Promise<OverrideRequest[]> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return (
      await firstValueFrom(
        rpc.transport.request(overrides, overrides.methods.listOverrideRequests, {
          decided: filter.decided ?? false,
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

/** The coach of the page removes an enrolment of a student after the window with a reason (UJ-15.E2). */
export async function removeAsCoach(
  page: Page,
  server: { url: string },
  studentId: string,
  enrolmentId: string,
  reason: string,
): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const answer = await firstValueFrom(
      rpc.transport.request(plans, plans.methods.withdraw, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        enrolmentId,
        overrideReason: reason,
      }),
    );
    if (answer.warnings.length > 0) throw new Error(`nothing was removed: ${answer.warnings.join(', ')}`);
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
