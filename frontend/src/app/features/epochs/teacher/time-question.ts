import type { GetOfferingTimeWarningsRequest, TeamWarning } from '../../../../gen/schulkern/epochs/v1/teamday';
import type { ModulesApi } from './modules.api';

/**
 * What does not fit about the time of an offering for its teachers, asked before it is saved or released, from the form and from the list alike (REQ-CUST-GOV-104).
 * `named`: another offering of the teacher (TEACHER_BUSY) is named with the release and asks for a reason there, so it is no second question here.
 */
export async function unfitTime(
  api: Pick<ModulesApi, 'timeWarnings'>,
  request: GetOfferingTimeWarningsRequest,
  named: () => boolean,
): Promise<TeamWarning[]> {
  if (!request.startsAt || !request.endsAt) return [];
  try {
    const found = await api.timeWarnings(request);
    return named() ? found.filter((w) => w.outside || (!w.title && !w.unnamed)) : found;
  } catch (error) {
    // A question that fails never stands in the way of saving.
    console.warn('checking the time of the offering failed', error);
    return [];
  }
}
