import type { LevelBand } from '../../../../gen/schulkern/epochs/v1/catalog';
import { formatWs, minimum } from '../../../core/settings/bands';

/** The bands a level has without its own (slice 2D.25; REQ-CUST-ACAD-048): 16–18, 22–24 and 28 WS, in tenths of a WS. */
export const DEFAULT_BANDS: readonly LevelBand[] = [
  { fromTenths: 160, toTenths: 180 },
  { fromTenths: 220, toTenths: 240 },
  { fromTenths: 280, toTenths: 280 },
];

/** One band as written: "16–18", and "28" for a fixed value. */
export function bandRange(b: LevelBand, locale: string): string {
  return b.fromTenths === b.toTenths
    ? formatWs(b.fromTenths, locale)
    : `${formatWs(b.fromTenths, locale)}–${formatWs(b.toTenths, locale)}`;
}

/** The bands of a level as its row reads them: "16–18 · 22–24 · 28". */
export function rangesText(bands: readonly LevelBand[], locale: string): string {
  return bands.map((b) => bandRange(b, locale)).join(' · ');
}

/** The lowest value of the bands of a level in tenths: the minimum of a plan without an individual target. */
export function lowest(bands: readonly LevelBand[]): number {
  return minimum(bands);
}
