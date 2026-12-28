import { Role } from '../../../gen/schulkern/core/v1/session';
import type { I18nKey } from '../i18n/i18n';
import { familyView, officeView, staffMealView } from '../people/office';

/** The live event of a change of a child's absences; the day sheet follows it too (slice 6C.2). */
export const ABSENCES_EVENT = 'schulkern.absences.v1.AbsencesChanged';

/** A page of the daily area (design/AUTHORING §4): who is there (slice 7B.3), the absences, the announced visits (slice 7B.8), the lunch of a family and the lunch list of the team (slice 7B.7), the day sheet, the chores of the team and those of a family, who rides the bus. */
export interface DailyTab {
  id: 'attendance' | 'absences' | 'meals' | 'lunch' | 'daysheet' | 'visits' | 'chores' | 'ownChores' | 'bus';
  path: string;
  label: I18nKey;
}

/** The pages of the daily area that the view has with these features, in the order of the tabs; chores says whether a family has any to see. */
export function dailyTabs(view: Role, features: readonly string[], chores = false): DailyTab[] {
  const office = officeView(view);
  const teacher = view === Role.ROLE_TEACHER;
  const all: (DailyTab | false)[] = [
    (office || teacher || view === Role.ROLE_CARE_STAFF) &&
      features.includes('safety') && { id: 'attendance', path: '/attendance', label: 'shell.daily.attendance' },
    (office || teacher || view === Role.ROLE_GUARDIAN) &&
      features.includes('absences') && { id: 'absences', path: '/absences', label: 'shell.daily.absences' },
    view === Role.ROLE_GUARDIAN &&
      features.includes('meals') && { id: 'meals', path: '/meals', label: 'shell.nav.meals' },
    (office || teacher) &&
      features.includes('epochs') && { id: 'daysheet', path: '/modules/daysheet', label: 'shell.nav.daysheet' },
    office && features.includes('bus') && { id: 'bus', path: '/bus', label: 'shell.daily.bus' },
    (office || teacher || view === Role.ROLE_CARE_STAFF) && {
      id: 'visits',
      path: '/visits',
      label: 'shell.daily.visits',
    },
    (office || teacher || view === Role.ROLE_CARE_STAFF) && {
      id: 'chores',
      path: '/chores',
      label: 'shell.daily.chores',
    },
    familyView(view) && chores && { id: 'ownChores', path: '/chores/mine', label: 'shell.daily.chores' },
    (office || teacher || view === Role.ROLE_CARE_STAFF) &&
      features.includes('meals') && { id: 'lunch', path: '/lunch', label: 'shell.daily.lunch' },
    // Everybody else of the team reads who of the team does what (issue 565), not the sheet of the children.
    !office &&
      !teacher &&
      staffMealView(view) &&
      features.includes('epochs') && {
        id: 'daysheet',
        path: '/modules/daysheet/team',
        label: 'shell.nav.daysheet',
      },
  ];
  return all.filter((t) => t !== false);
}

/**
 * The entry of the menu that opens the daily area: none while the day sheet or the lunch is its only page beside the visits and the chores,
 * which keeps its own entry then; the visits and the chores are tabs on it.
 */
export function dailyEntry(
  view: Role,
  features: readonly string[],
  chores = false,
): { path: string; label: I18nKey } | undefined {
  const tabs = dailyTabs(view, features, chores);
  const first = tabs[0];
  const others = tabs.filter((t) => t.id !== 'visits' && t.id !== 'chores' && t.id !== 'ownChores');
  if (!first || (others.length === 1 && (first.id === 'daysheet' || first.id === 'meals'))) return undefined;
  if (view === Role.ROLE_TEACHER && others.length > 0) return { path: first.path, label: 'shell.nav.presence' };
  return { path: first.path, label: tabs.length === 1 ? first.label : 'shell.nav.daily' };
}
