import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Module, OfferingLink } from '../../../../gen/schulkern/epochs/v1/modules';
import { Offering, OfferingStatus } from '../../../../gen/schulkern/epochs/v1/offerings';
import { I18n } from '../../../core/i18n/i18n';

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

/** The teachers of some offerings, each once. */
export function teachersOf(offerings: readonly { readonly teacherNames: readonly string[] }[]): string[] {
  return [...new Set(offerings.flatMap((o) => o.teacherNames))];
}

/** Who wrote a module and who teaches it (wish 479; UJ-14.S41): one person who does both is named once. */
export function byline(i18n: I18n, m: Module, teachers: readonly string[]): string {
  const names = teachers.join(', ');
  if (m.ownerName && names === m.ownerName) return i18n.t('modules.by.both', { name: names });
  return [
    m.ownerName ? i18n.t('modules.by.owner', { name: m.ownerName }) : '',
    names ? i18n.t('modules.by.teachers', { names }) : '',
  ]
    .filter(Boolean)
    .join(' · ');
}

/** The caller's offerings of a module in the epochs of the school year, without the shown epoch and the cancelled ones, in their order. */
export function elsewhere(
  offerings: readonly Offering[],
  moduleId: string,
  epochs: readonly Epoch[],
  shown: string | undefined,
): Offering[] {
  const year = new Map(epochs.map((e) => [e.id, e.number]));
  const at = (o: Offering) => year.get(o.fields?.epochId ?? '') ?? 0;
  return offerings
    .filter(
      (o) =>
        o.moduleId === moduleId &&
        at(o) > 0 &&
        o.fields?.epochId !== shown &&
        o.status !== OfferingStatus.OFFERING_STATUS_CANCELLED,
    )
    .sort((a, b) => at(a) - at(b));
}
