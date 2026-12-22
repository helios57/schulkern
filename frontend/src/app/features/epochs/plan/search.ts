import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { Offering, OfferingType } from '../../../../gen/schulkern/epochs/v1/offerings';
import { Enrolment, EnrolmentStatus, Plan, SearchOfferingsRequest } from '../../../../gen/schulkern/epochs/v1/plans';

/** The day filter: every day (''), one weekday ('1' Monday … '5') or the offerings without a fixed time. */
export type Day = '' | '1' | '2' | '3' | '4' | '5' | 'none';

export const DAY_VALUES: readonly Day[] = ['1', '2', '3', '4', '5', 'none'];

/** The text and the filters of the search list (board Browse). */
export interface Filters {
  q: string;
  /** The name of a subject; empty for all. */
  subject: string;
  day: Day;
  kind: ModuleKind;
  /** An *Art* of the student's time grid (its ID; slice 2D.11); empty for none. It stands instead of the kind. */
  type: string;
  /** *Nur freie Zeitfenster*: on by default. */
  free: boolean;
  /** *Noch Plätze frei*. */
  places: boolean;
  /** The epoch to list (slice 2B.4): empty for the one to plan. */
  epoch: string;
}

export const DEFAULT_FILTERS: Filters = {
  q: '',
  subject: '',
  day: '',
  kind: ModuleKind.MODULE_KIND_UNSPECIFIED,
  type: '',
  free: true,
  places: false,
  epoch: '',
};

/** The kinds the Art filter offers: the five kinds, as numbers 1–5 in the address. */
const KIND_VALUES: readonly ModuleKind[] = [
  ModuleKind.MODULE_KIND_GUIDED,
  ModuleKind.MODULE_KIND_GUIDED_TASKS,
  ModuleKind.MODULE_KIND_TASKS,
  ModuleKind.MODULE_KIND_SELF,
  ModuleKind.MODULE_KIND_STUDY_TIME,
  ModuleKind.MODULE_KIND_OFFER,
];

/** The filters of an address: what it does not say is the default; a value it cannot read is ignored. */
export function parseFilters(get: (key: string) => string | null): Filters {
  const day = get('day') as Day;
  const kind = Number(get('kind')) as ModuleKind;
  return {
    q: get('q') ?? '',
    subject: get('subject') ?? '',
    day: DAY_VALUES.includes(day) ? day : '',
    kind: KIND_VALUES.includes(kind) ? kind : ModuleKind.MODULE_KIND_UNSPECIFIED,
    type: get('type') ?? '',
    free: get('free') !== '0',
    places: get('places') === '1',
    epoch: get('epoch') ?? '',
  };
}

/** The query parameters of the filters: only what differs from the default, null for the rest. */
export function filterParams(f: Filters): Record<string, string | null> {
  return {
    q: f.q || null,
    subject: f.subject || null,
    day: f.day || null,
    kind: f.kind === ModuleKind.MODULE_KIND_UNSPECIFIED ? null : String(f.kind),
    type: f.type || null,
    free: f.free ? null : '0',
    places: f.places ? '1' : null,
    epoch: f.epoch || null,
  };
}

/** The same without the nulls, as a path's query. */
export function setParams(f: Filters): Record<string, string> {
  return Object.fromEntries(Object.entries(filterParams(f)).filter((e): e is [string, string] => e[1] !== null));
}

/** True when something differs from the default (the count then reads "n von m Modulen"). */
export function isFiltered(f: Filters): boolean {
  return !!(f.q.trim() || f.subject || f.day || f.kind || f.type || f.free || f.places);
}

/** The call for the filters. */
export function toRequest(f: Filters): Partial<SearchOfferingsRequest> {
  return {
    query: f.q,
    subject: f.subject,
    weekday: f.day && f.day !== 'none' ? Number(f.day) : 0,
    noFixedTime: f.day === 'none',
    kind: f.kind,
    onlyFreeWindows: f.free,
    onlyWithPlaces: f.places,
    epochId: f.epoch,
  };
}

/** The enrolment the plan holds for an offering, if any. */
export function enrolmentOf(plan: Plan | undefined, offeringId: string): Enrolment | undefined {
  return plan?.enrolments.find(
    (e) => e.offeringId === offeringId && e.status !== EnrolmentStatus.ENROLMENT_STATUS_CANCELLED,
  );
}

/** The kinds of the Art filter. */
export const KINDS_FILTER: readonly ModuleKind[] = KIND_VALUES;

/**
 * Whether an offering meets the *Art* the filter names (slice 2D.11; REQ-CUST-ACAD-039). The kind must be the same.
 * One of the student's grid matches by its own *Art*; one of a grid unlocked for her matches when its *Art* has the
 * same label (without regard to case), else when its label is none of the filter's own options of that kind (or it
 * has none): the same kind then stands for it. `options` are the *Arten* of the student's grid.
 */
export function artMatches(o: Offering, art: OfferingType, options: readonly OfferingType[]): boolean {
  if (o.moduleKind !== art.kind) return false;
  if (o.typeId === art.id) return true;
  const label = o.typeLabel.toLowerCase();
  if (label === art.label.toLowerCase()) return true;
  return !options.some((x) => x.kind === art.kind && x.label.toLowerCase() === label);
}
