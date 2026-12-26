import { Module, ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import type { I18n, I18nKey } from '../../../core/i18n/i18n';

/** The kinds (*Modulform*) in the order the form offers them, with their name and their explanation. */
export const KINDS: readonly { kind: ModuleKind; name: I18nKey; help: I18nKey }[] = [
  { kind: ModuleKind.MODULE_KIND_GUIDED, name: 'modules.kind.guided', help: 'modules.kind.guided.help' },
  {
    kind: ModuleKind.MODULE_KIND_GUIDED_TASKS,
    name: 'modules.kind.guidedTasks',
    help: 'modules.kind.guidedTasks.help',
  },
  { kind: ModuleKind.MODULE_KIND_TASKS, name: 'modules.kind.tasks', help: 'modules.kind.tasks.help' },
  { kind: ModuleKind.MODULE_KIND_SELF, name: 'modules.kind.self', help: 'modules.kind.self.help' },
  { kind: ModuleKind.MODULE_KIND_STUDY_TIME, name: 'modules.kind.studyTime', help: 'modules.kind.studyTime.help' },
  { kind: ModuleKind.MODULE_KIND_OFFER, name: 'modules.kind.offer', help: 'modules.kind.offer.help' },
];

/** The kinds without weekly hours: *Blockzeit* and the *Modulform Angebot*. */
export function noHours(kind: ModuleKind | undefined): boolean {
  return kind === ModuleKind.MODULE_KIND_STUDY_TIME || kind === ModuleKind.MODULE_KIND_OFFER;
}

/** The weekly hours the form offers, in tenths (1, 1,5, 2 and 3 WS). */
export const WORKLOADS: readonly number[] = [10, 15, 20, 30];

/** The name of a kind; the own name of the school for *Blockzeit* where it has one (I18n.setStudyTimeName). */
export function kindName(i18n: I18n, kind: ModuleKind): string {
  const k = KINDS.find((x) => x.kind === kind);
  return k ? i18n.t(k.name) : '';
}

/** Weekly hours in tenths as the boards write them: "1", "1,5" (a decimal comma; "1.5" in English). */
export function hours(i18n: I18n, tenths: number): string {
  const text = String(tenths / 10);
  return i18n.locale() === 'en' ? text : text.replace('.', ',');
}

/** The subject of a module, "ohne Fach" without one. */
export function subjectName(i18n: I18n, m: Module): string {
  return m.subjectName || i18n.t('modules.noSubject');
}

/** "Technik · Treffpunkt · 1 WS"; *Blockzeit* and *Angebot* without weekly hours. */
export function meta(i18n: I18n, m: Module): string {
  const parts = [subjectName(i18n, m), kindName(i18n, m.kind)];
  if (!noHours(m.kind)) parts.push(i18n.t('modules.ws', { n: hours(i18n, m.workloadTenths) }));
  return parts.join(' · ');
}
