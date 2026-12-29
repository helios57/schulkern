/** The weekly hours a plan should reach, in tenths. */
interface WorkloadBand {
  readonly fromTenths: number;
  readonly toTenths: number;
}

/** A workload band as the form edits it: both values as typed ("15,5"). */
export interface BandDraft {
  from: string;
  to: string;
}

/** The highest value a band takes: 99.9 WS. */
const MAX_TENTHS = 999;

/** A value in tenths of a WS as the page shows it: "16", "15,5" (a point in English). */
export function formatWs(tenths: number, locale: string): string {
  const whole = Math.trunc(tenths / 10);
  const rest = tenths % 10;
  return rest === 0 ? String(whole) : `${whole}${locale === 'en' ? '.' : ','}${rest}`;
}

/** A typed value in tenths ("15,5" or "15.5" → 155); undefined unless it is above 0 with at most one decimal. */
export function parseWs(text: string): number | undefined {
  const t = text.trim().replace(',', '.');
  if (!/^\d{1,2}(\.\d)?$/.test(t)) return undefined;
  const tenths = Math.round(Number(t) * 10);
  return tenths > 0 && tenths <= MAX_TENTHS ? tenths : undefined;
}

/** The form of the saved bands. */
export function bandDrafts(bands: readonly WorkloadBand[], locale: string): BandDraft[] {
  return bands.map((b) => ({ from: formatWs(b.fromTenths, locale), to: formatWs(b.toTenths, locale) }));
}

/** The bands of a draft, or the indexes of the bands to correct ("von" above "bis", or not a number). */
export function checkBands(drafts: readonly BandDraft[]): { bands: WorkloadBand[] | null; bad: ReadonlySet<number> } {
  const bad = new Set<number>();
  const bands = drafts.map((d, i) => {
    const from = parseWs(d.from);
    const to = parseWs(d.to);
    if (from === undefined || to === undefined || to < from) bad.add(i);
    return { fromTenths: from ?? 0, toTenths: to ?? 0 };
  });
  return { bands: bad.size ? null : bands, bad };
}

/** The lowest value of all bands: the minimum of a plan. */
export function minimum(bands: readonly WorkloadBand[]): number {
  return bands.length ? Math.min(...bands.map((b) => b.fromTenths)) : 0;
}
