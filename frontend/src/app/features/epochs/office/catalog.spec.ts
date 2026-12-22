import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { Offering, OfferingFields, OfferingStatus } from '../../../../gen/schulkern/epochs/v1/offerings';
import { TimeGrid } from '../../../../gen/schulkern/core/v1/settings';
import type { I18n } from '../../../core/i18n/i18n';
import {
  CatalogFilter,
  NO_FILTER,
  canEdit,
  dayOf,
  enrolledText,
  filterOfferings,
  filtered,
  hintLook,
  inGrid,
  mostUsedGrid,
  openingGrid,
  placesText,
  stateLook,
  subjectsOf,
  workloadText,
} from './catalog';

/** An I18n that answers the key and its parameters, enough to see which text was chosen. */
const i18n = {
  t: (key: string, params?: Record<string, string | number>) =>
    params ? `${key}(${Object.values(params).join(',')})` : key,
  locale: () => 'de-CH',
} as unknown as I18n;

const offering = (patch: Partial<Offering>, fields: Partial<OfferingFields> = {}): Offering =>
  Offering.fromPartial({
    moduleTitle: 'Töpfern',
    subjectName: 'Gestalten',
    moduleKind: ModuleKind.MODULE_KIND_GUIDED,
    status: OfferingStatus.OFFERING_STATUS_RELEASED,
    workloadTenths: 10,
    ...patch,
    fields: { weekday: 2, firstWindow: 4, lastWindow: 4, ...fields },
  });

describe('the office catalog', () => {
  it('opens on the weekday of ?day= (Zu den Angeboten of a time window) and on every day otherwise', () => {
    expect(dayOf('1')).toBe(1);
    expect(dayOf('5')).toBe(5);
    for (const other of [null, '', '0', '6', '2.5', 'none', 'x']) expect(dayOf(other)).toBe('all');
  });

  const toepfern = offering({}, { minParticipants: 6 });
  const lesen = offering(
    { moduleTitle: 'Lesetagebuch', subjectName: 'Deutsch', moduleKind: ModuleKind.MODULE_KIND_TASKS },
    { noFixedTime: true, weekday: 0 },
  );
  const lernzeit = offering(
    { moduleTitle: 'Lernzeit', subjectName: '', moduleKind: ModuleKind.MODULE_KIND_STUDY_TIME, workloadTenths: 0 },
    { weekday: 1 },
  );
  const all = [lernzeit, toepfern, lesen];

  it('filters by weekday, without a fixed time, subject and kind', () => {
    expect(filtered(NO_FILTER)).toBe(false);
    expect(filterOfferings(all, NO_FILTER)).toEqual(all);
    expect(filterOfferings(all, { ...NO_FILTER, day: 2 })).toEqual([toepfern]);
    expect(filterOfferings(all, { ...NO_FILTER, day: 'none' })).toEqual([lesen]);
    expect(filterOfferings(all, { ...NO_FILTER, subject: 'Gestalten' })).toEqual([toepfern]);
    expect(filterOfferings(all, { ...NO_FILTER, day: 'none', subject: 'Gestalten' })).toEqual([]);
    expect(filterOfferings(all, { ...NO_FILTER, kind: String(ModuleKind.MODULE_KIND_TASKS) })).toEqual([lesen]);
    expect(filtered({ ...NO_FILTER, kind: '1' })).toBe(true);
  });

  it('searches the module, the group, the topic and the teachers, together with the filters', () => {
    const list = [
      Offering.fromPartial({
        moduleTitle: 'Werken',
        teacherNames: ['Lukas Meier'],
        fields: { topic: 'Vogelhaus', weekday: 1 },
      }),
      Offering.fromPartial({
        moduleTitle: 'Vogelkunde',
        teacherNames: ['Petra Lang'],
        fields: { groupLabel: 'G2', weekday: 2 },
      }),
    ];
    const found = (f: Partial<CatalogFilter>) =>
      filterOfferings(list, { ...NO_FILTER, ...f }).map((o) => o.moduleTitle);
    expect(found({ query: ' vogel ' })).toEqual(['Werken', 'Vogelkunde']);
    expect(found({ query: 'LANG' })).toEqual(['Vogelkunde']);
    expect(found({ query: 'g2' })).toEqual(['Vogelkunde']);
    expect(found({ query: 'vogel', day: 1 })).toEqual(['Werken']);
    expect(filtered({ ...NO_FILTER, query: ' ' })).toBe(false);
    expect(filtered({ ...NO_FILTER, query: 'x' })).toBe(true);
  });

  it('offers Bearbeiten only on an offering the person may change and that is not cancelled', () => {
    const released = OfferingStatus.OFFERING_STATUS_RELEASED;
    expect(canEdit(Offering.fromPartial({ editable: true, status: released }))).toBe(true);
    expect(canEdit(Offering.fromPartial({ editable: false, status: released }))).toBe(false);
    expect(canEdit(Offering.fromPartial({ editable: true, status: OfferingStatus.OFFERING_STATUS_CANCELLED }))).toBe(
      false,
    );
  });

  it('lists the subjects by name, ohne Fach last', () => {
    expect(subjectsOf(all)).toEqual(['Deutsch', 'Gestalten', '']);
  });

  it('writes places, enrolments and weekly hours as the board does', () => {
    expect(placesText(i18n, toepfern)).toBe('epochs.catalog.places.min(6)');
    expect(placesText(i18n, offering({}, { maxParticipants: 8 }))).toBe('epochs.catalog.places.max(8)');
    expect(placesText(i18n, offering({}, { minParticipants: 6, maxParticipants: 12 }))).toBe('6–12');
    expect(placesText(i18n, lesen)).toBe('epochs.catalog.places.open');
    expect(enrolledText(i18n, toepfern)).toBe('epochs.catalog.noneYet');
    expect(enrolledText(i18n, offering({ enrolled: 3 }))).toBe('3');
    expect(enrolledText(i18n, offering({ requested: 11 }))).toBe('epochs.catalog.requested(11)');
    expect(workloadText(i18n, toepfern)).toBe('1');
    expect(workloadText(i18n, offering({ workloadTenths: 15 }))).toBe('1,5');
    expect(workloadText(i18n, lernzeit)).toBe('epochs.catalog.ws.none');
  });

  it('shows the state and the hints of a released offering', () => {
    expect(stateLook(toepfern).key).toBe('epochs.catalog.state.released');
    expect(stateLook(offering({ status: OfferingStatus.OFFERING_STATUS_DRAFT })).key).toBe(
      'epochs.catalog.state.draft',
    );
    expect(stateLook(offering({ status: OfferingStatus.OFFERING_STATUS_CANCELLED })).key).toBe(
      'epochs.catalog.state.cancelled',
    );
    expect(hintLook(toepfern)?.key).toBe('epochs.catalog.hint.low');
    expect(hintLook(offering({ enrolled: 3 }, { minParticipants: 6 }))?.key).toBe('epochs.catalog.hint.low');
    expect(hintLook(offering({ requested: 11 }, { maxParticipants: 8 }))?.key).toBe('epochs.catalog.hint.draw');
    expect(hintLook(offering({ requested: 6 }, { maxParticipants: 8 }))).toBeNull();
    expect(hintLook(offering({ status: OfferingStatus.OFFERING_STATUS_DRAFT }, { minParticipants: 6 }))).toBeNull();
  });
});

describe('mostUsedGrid and inGrid', () => {
  const grids = [
    TimeGrid.fromPartial({ id: 'g0', name: 'Standard', isDefault: true }),
    TimeGrid.fromPartial({ id: 'g1', name: 'Spielhausen' }),
  ];
  const inG = (id: string) => offering({}, { gridId: id });

  it('takes the grid most offerings use', () => {
    expect(mostUsedGrid([inG('g1'), inG('g1'), inG('g0')], grids)).toBe('g1');
  });

  it('opens on a grid of the chosen level and site, also when they have no offering', () => {
    const list = [inG('g0'), inG('g0'), inG('g1')];
    expect(openingGrid(list, grids, [])).toBe('g0');
    expect(openingGrid(list, grids, ['g1'])).toBe('g1');
    expect(openingGrid([inG('g0')], grids, ['g1'])).toBe('g1');
  });

  it('takes the default grid on a tie or without offerings', () => {
    expect(mostUsedGrid([inG('g1'), inG('g0')], grids)).toBe('g0');
    expect(mostUsedGrid([], grids)).toBe('g0');
    expect(mostUsedGrid([], [])).toBe('');
  });

  it('filters by grid, or keeps everything without one', () => {
    const list = [inG('g1'), inG('g0')];
    expect(inGrid(list, 'g1')).toHaveLength(1);
    expect(inGrid(list, '')).toHaveLength(2);
  });
});
