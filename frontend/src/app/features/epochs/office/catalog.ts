import type { TimeGrid } from '../../../../gen/schulkern/core/v1/settings';
import { Offering, OfferingStatus } from '../../../../gen/schulkern/epochs/v1/offerings';
import type { I18n, I18nKey } from '../../../core/i18n/i18n';
import type { ChipTone } from '../../../ui/chip';
import type { IconName } from '../../../ui/icon';
import { hours, noHours } from '../teacher/labels';

/** The rows the catalog shows at first and adds with each *Weitere … laden*. */
export const PAGE = 20;

/** The weekday filter: every day, one day (1 Monday … 5 Friday) or *Ohne feste Zeit*. */
export type DayFilter = 'all' | 'none' | 1 | 2 | 3 | 4 | 5;

/** The filters of the catalog: text ("" all), weekday, subject name ("" all) and *Modulform* ("" all). */
export interface CatalogFilter {
  query: string;
  day: DayFilter;
  subject: string;
  kind: string;
}

export const NO_FILTER: CatalogFilter = { query: '', day: 'all', subject: '', kind: '' };

/** The weekday filter of a ?day= parameter: 1 … 5, anything else is every day. */
export function dayOf(param: string | null): DayFilter {
  const n = Number(param);
  return Number.isInteger(n) && n >= 1 && n <= 5 ? (n as DayFilter) : 'all';
}

export function filtered(f: CatalogFilter): boolean {
  return f.query.trim() !== '' || f.day !== 'all' || f.subject !== '' || f.kind !== '';
}

/** The text occurs in the module's title, the group, the topic or a teacher's name (*Suchen*, UJ-14.S35). */
function matches(o: Offering, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  const hay = [o.moduleTitle, o.fields?.groupLabel ?? '', o.fields?.topic ?? '', ...o.teacherNames];
  return hay.some((text) => text.toLowerCase().includes(q));
}

/** The offering has the action *Bearbeiten*: the caller may change it, and it is not cancelled. */
export function canEdit(o: Offering): boolean {
  return o.editable && o.status !== OfferingStatus.OFFERING_STATUS_CANCELLED;
}

/** The offerings that pass the filter, in the server's order. */
export function filterOfferings(list: readonly Offering[], f: CatalogFilter): Offering[] {
  return list.filter((o) => {
    const day = o.fields?.noFixedTime ? 'none' : (o.fields?.weekday ?? 0);
    return (
      matches(o, f.query) &&
      (f.day === 'all' || f.day === day) &&
      (f.subject === '' || o.subjectName === f.subject) &&
      (f.kind === '' || String(o.moduleKind) === f.kind)
    );
  });
}

/** The subjects of the epoch's offerings, by name ("" for *ohne Fach* comes last). */
export function subjectsOf(list: readonly Offering[]): string[] {
  const names = [...new Set(list.map((o) => o.subjectName))];
  return names.sort((a, b) => (a === '' ? 1 : b === '' ? -1 : a.localeCompare(b, 'de')));
}

/** *Plätze*: "offen", "max. 8", "min. 6", "6–12". */
export function placesText(i18n: I18n, o: Offering): string {
  const min = o.fields?.minParticipants ?? 0;
  const max = o.fields?.maxParticipants ?? 0;
  if (min > 0 && max > 0) return `${min}–${max}`;
  if (max > 0) return i18n.t('epochs.catalog.places.max', { n: max });
  if (min > 0) return i18n.t('epochs.catalog.places.min', { n: min });
  return i18n.t('epochs.catalog.places.open');
}

/** *Eingeschrieben*: the confirmed students, the requested ones while a draw is pending, or "noch keine". */
export function enrolledText(i18n: I18n, o: Offering): string {
  if (o.requested > 0) return i18n.t('epochs.catalog.requested', { n: o.requested });
  if (o.enrolled > 0) return String(o.enrolled);
  return i18n.t('epochs.catalog.noneYet');
}

/** *WS*: the weekly hours, "–" for *Blockzeit* and *Angebot*. */
export function workloadText(i18n: I18n, o: Offering): string {
  return noHours(o.moduleKind) || o.workloadTenths === 0
    ? i18n.t('epochs.catalog.ws.none')
    : hours(i18n, o.workloadTenths);
}

/** How a chip shows: its word, tone and icon. */
export interface Look {
  key: I18nKey;
  tone: ChipTone;
  icon: IconName;
}

export function stateLook(o: Offering): Look {
  switch (o.status) {
    case OfferingStatus.OFFERING_STATUS_RELEASED:
      return { key: 'epochs.catalog.state.released', tone: 'ok', icon: 'check' };
    case OfferingStatus.OFFERING_STATUS_CANCELLED:
      return { key: 'epochs.catalog.state.cancelled', tone: 'danger', icon: 'close' };
    default:
      return { key: 'epochs.catalog.state.draft', tone: 'neutral', icon: 'edit' };
  }
}

/**
 * The hint of a released offering: *Ziehung nötig* when more students asked than it has places,
 * *Lehrperson fehlt* for a copy whose teacher left, *Unter Mindestgrösse* when fewer are enrolled than its minimum; none otherwise.
 */
export function hintLook(o: Offering): Look | null {
  if (o.noLead && o.status !== OfferingStatus.OFFERING_STATUS_CANCELLED)
    return { key: 'epochs.catalog.hint.noLead', tone: 'warn', icon: 'alert' };
  if (o.status !== OfferingStatus.OFFERING_STATUS_RELEASED) return null;
  const max = o.fields?.maxParticipants ?? 0;
  const min = o.fields?.minParticipants ?? 0;
  if (max > 0 && o.requested > max) return { key: 'epochs.catalog.hint.draw', tone: 'accent', icon: 'clock' };
  if (min > 0 && o.enrolled + o.requested < min) return { key: 'epochs.catalog.hint.low', tone: 'warn', icon: 'alert' };
  return null;
}

/**
 * The grid the catalog opens on (slice 2D.10): the one most of the epoch's offerings use; on a tie, or with no
 * offering, the default grid (the first one, else the first of the list). "" without grids.
 */
export function mostUsedGrid(list: readonly Offering[], grids: readonly TimeGrid[]): string {
  const fallback = (grids.find((g) => g.isDefault) ?? grids[0])?.id ?? '';
  const counts = new Map<string, number>();
  for (const o of list) {
    const id = o.fields?.gridId ?? '';
    if (grids.some((g) => g.id === id)) counts.set(id, (counts.get(id) ?? 0) + 1);
  }
  const top = Math.max(0, ...counts.values());
  const best = [...counts].filter(([, n]) => n === top).map(([id]) => id);
  return top > 0 && best.length === 1 ? best[0] : fallback;
}

/** The grid the page opens on: of the level and site the person has chosen (`scope`, empty for all), the one most of their offerings use. */
export function openingGrid(list: readonly Offering[], grids: readonly TimeGrid[], scope: readonly string[]): string {
  if (scope.length === 0) return mostUsedGrid(list, grids);
  return mostUsedGrid(
    list,
    grids.filter((g) => scope.includes(g.id)),
  );
}

/** The offerings of one grid; every offering when the school has one grid or none is chosen. */
export function inGrid(list: readonly Offering[], gridId: string): Offering[] {
  return gridId ? list.filter((o) => o.fields?.gridId === gridId) : [...list];
}
