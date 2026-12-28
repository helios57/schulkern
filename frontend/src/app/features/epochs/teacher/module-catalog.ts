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

/** The offerings of a module in one epoch on a card of *Meine Module* (issue 540; REQ-CUST-ACAD-106). */
export interface EpochGroup {
  readonly epoch: Epoch;
  /** Hers, also a cancelled one of the epoch she plans. */
  readonly own: readonly Offering[];
  /** The released ones that others give. */
  readonly others: readonly OfferingLink[];
  readonly count: number;
  readonly over: boolean;
  readonly running: boolean;
  /** Open by itself: the running epoch, without one the next to come. */
  readonly open: boolean;
}

/** The offerings of a module by epoch, in their order; an epoch without any is left out. */
export function epochGroups(
  moduleId: string,
  epochs: readonly Epoch[],
  offerings: readonly Offering[],
  released: readonly OfferingLink[],
  planned: string | undefined,
): EpochGroup[] {
  const open = epochs.find((e) => e.state === EpochState.EPOCH_STATE_RUNNING) ?? firstComing(epochs);
  const mine = new Set(offerings.map((o) => o.id));
  return epochs
    .map((epoch) => {
      const own = offerings
        .filter(
          (o) =>
            o.moduleId === moduleId &&
            o.fields?.epochId === epoch.id &&
            (epoch.id === planned || o.status !== OfferingStatus.OFFERING_STATUS_CANCELLED),
        )
        .sort((a, b) => (a.fields?.groupLabel ?? '').localeCompare(b.fields?.groupLabel ?? '', 'de'));
      const others = released.filter(
        (l) => l.moduleId === moduleId && l.epochNumber === epoch.number && !mine.has(l.offeringId),
      );
      return {
        epoch,
        own,
        others,
        count: own.length + others.length,
        over: epoch.state === EpochState.EPOCH_STATE_DONE,
        running: epoch.state === EpochState.EPOCH_STATE_RUNNING,
        open: epoch.id === open?.id,
      };
    })
    .filter((g) => g.count > 0);
}

/** The first epoch that has not begun. */
function firstComing(epochs: readonly Epoch[]): Epoch | undefined {
  return epochs.find((e) => e.state !== EpochState.EPOCH_STATE_DONE && e.state !== EpochState.EPOCH_STATE_RUNNING);
}
