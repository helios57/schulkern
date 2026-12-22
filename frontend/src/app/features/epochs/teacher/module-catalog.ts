import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Module, OfferingLink } from '../../../../gen/schulkern/epochs/v1/modules';

/** *Alle Module der Schule* by epoch (wish 357; REQ-CUST-ACAD-007; UJ-14.S14, S36, E35). */

/** The choice *Alle Epochen*: the whole catalog. */
export const ALL_EPOCHS = 'all';

/** The epoch the list shows first: the running one, in the holidays the next one of the year, else the last. */
export function firstEpoch(epochs: readonly Epoch[]): Epoch | undefined {
  return (
    epochs.find((e) => e.state === EpochState.EPOCH_STATE_RUNNING) ??
    epochs.find((e) => e.state !== EpochState.EPOCH_STATE_DONE) ??
    epochs[epochs.length - 1]
  );
}

/** The released offerings of the shown epoch by module; none for *Alle Epochen* (0). */
export function byModule(links: readonly OfferingLink[], epoch: number): ReadonlyMap<string, readonly OfferingLink[]> {
  const out = new Map<string, OfferingLink[]>();
  for (const l of links) {
    if (l.epochNumber === epoch) out.set(l.moduleId, [...(out.get(l.moduleId) ?? []), l]);
  }
  return out;
}

/** Who offers a module: the teachers of its offerings in the epoch, each once; for *Alle Epochen* its author. */
export function offeredBy(m: Module, epoch: number, links: readonly OfferingLink[]): string {
  return epoch === 0 ? m.ownerName : [...new Set(links.flatMap((l) => l.teacherNames))].join(', ');
}
