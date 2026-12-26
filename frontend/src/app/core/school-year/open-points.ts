import { YearOpenKind, YearOpenPoint } from '../../../gen/schulkern/core/v1/school_year';
import { I18n, I18nKey } from '../i18n/i18n';
import { gradeLabel } from '../people/labels';
import { kids } from './children';

// What is still open before the release (*Noch offen*, slice 11A.2c; UJ-07.S24): each point in words, and the children it opens.

const TITLES: Partial<Record<YearOpenKind, I18nKey>> = {
  [YearOpenKind.YEAR_OPEN_KIND_NO_CLASS]: 'schoolyear.show.noClass',
  [YearOpenKind.YEAR_OPEN_KIND_NO_COACH]: 'schoolyear.show.noCoach',
  [YearOpenKind.YEAR_OPEN_KIND_CLASS_FULL]: 'schoolyear.open.full',
  [YearOpenKind.YEAR_OPEN_KIND_NO_LEVEL]: 'schoolyear.mark.noLevel',
  [YearOpenKind.YEAR_OPEN_KIND_LEVEL_KEPT]: 'schoolyear.mark.levelKept',
  [YearOpenKind.YEAR_OPEN_KIND_CHANGED]: 'schoolyear.show.changed',
  [YearOpenKind.YEAR_OPEN_KIND_INCOMPLETE]: 'schoolyear.mark.incomplete',
  [YearOpenKind.YEAR_OPEN_KIND_LEAVES]: 'schoolyear.open.leaves',
  [YearOpenKind.YEAR_OPEN_KIND_NEW_GROUP]: 'schoolyear.open.newGroup',
  [YearOpenKind.YEAR_OPEN_KIND_GROUP_DIFFERS]: 'schoolyear.open.differs',
};

/** How many names stand beside a point; the page behind it has them all. */
const NAMED = 5;

function names(i18n: I18n, p: YearOpenPoint): string {
  const more = p.names.length - NAMED;
  const shown = p.names.slice(0, more > 0 ? NAMED : undefined).join(', ');
  return more > 0 ? i18n.t('schoolyear.open.more', { names: shown, n: more }) : shown;
}

/** The heading of a point: "Klasse zu gross: OS 7/8", "Coach oder Klassenlehrperson tritt aus: Simon Hunziker". */
export function openTitle(i18n: I18n, p: YearOpenPoint): string {
  const key = TITLES[p.kind];
  return key
    ? i18n.t(key, {
        class: p.classNames.join(', '),
        name: p.personName,
        grade: gradeLabel(i18n, p.grade),
      })
    : '';
}

/** What stands under it: how many children and which, the places of a full class, what a person who leaves would hold, where the rule sends a group. */
export function openText(i18n: I18n, p: YearOpenPoint): string {
  const n = kids(i18n, p.studentIds.length);
  switch (p.kind) {
    case YearOpenKind.YEAR_OPEN_KIND_CLASS_FULL:
      return i18n.t('schoolyear.class.places', { children: n, places: p.places });
    case YearOpenKind.YEAR_OPEN_KIND_LEAVES:
      return [
        p.classNames.length && i18n.t('schoolyear.open.leads', { classes: p.classNames.join(', ') }),
        p.names.length && i18n.t('schoolyear.open.coaches', { names: names(i18n, p) }),
      ]
        .filter(Boolean)
        .join(' · ');
    case YearOpenKind.YEAR_OPEN_KIND_GROUP_DIFFERS:
      return p.ruleClassName
        ? i18n.t('schoolyear.group.differs', { class: p.ruleClassName })
        : i18n.t('schoolyear.group.differs.open');
    default:
      return `${n}: ${names(i18n, p)}`;
  }
}
