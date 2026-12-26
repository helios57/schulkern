import { AuditEntry } from '../../../gen/schulkern/core/v1/people';
import { I18n, I18nKey } from '../i18n/i18n';

/** What was done with the documents of a member of the team (slice 9B.48); the entry names no kind and no file. */
const TEAM_DOCUMENTS: Readonly<Record<string, I18nKey>> = {
  SCHOOL_DOCUMENTS: 'people.audit.documents.SCHOOL_DOCUMENTS',
  DOCUMENT_OPENED: 'people.audit.documents.DOCUMENT_OPENED',
  DOCUMENT_SENT: 'people.audit.documents.DOCUMENT_SENT',
  DOCUMENT_CHECKED: 'people.audit.documents.DOCUMENT_CHECKED',
  DOCUMENT_RETURNED: 'people.audit.documents.DOCUMENT_RETURNED',
  DOCUMENT_REMOVED: 'people.audit.documents.DOCUMENT_REMOVED',
  DOCUMENT_RESTORED: 'people.audit.documents.DOCUMENT_RESTORED',
  DOCUMENT_CORRECTED: 'people.audit.documents.DOCUMENT_CORRECTED',
  DOCUMENT_NOTED: 'people.audit.documents.DOCUMENT_NOTED',
  RETENTION: 'people.audit.documents.RETENTION',
  DENIED: 'people.audit.documents.DENIED',
};

/** How long the diagnoses stay after a child left (slice 9B.17). */
const stay = (i18n: Pick<I18n, 't'>, years: string): string =>
  i18n.t(Number(years) ? 'people.audit.diagnoses.years' : 'people.audit.diagnoses.never', { n: years });

/** A kind of document as the trail keeps it (slice 9B.47): its name, and how long its documents stay after somebody left. */
function documentKind(i18n: Pick<I18n, 't'>, value: string): string {
  if (!value) return '–';
  const { name, kept_years: years } = JSON.parse(value) as { name: string; kept_years: number | null };
  return `${name} (${years === null ? stay(i18n, '0') : i18n.t('people.audit.diagnoses.years', { n: years })})`;
}

/** The entries about the emergency list and the diagnoses in the audit trail (slices 9B.16, 9B.17): a print names the places and the number of children, never whom. */
export function emergencyListChange(
  i18n: Pick<I18n, 't'>,
  entry: Pick<AuditEntry, 'action' | 'before' | 'after'>,
): string | undefined {
  if (entry.action === 'EMERGENCY_LIST_SETTINGS_CHANGED')
    return i18n.t('people.trail.change.emergencyListFoot', { before: entry.before, after: entry.after });
  if (entry.action === 'DIAGNOSIS_SETTINGS_CHANGED')
    return i18n.t('people.trail.change.emergencyListFoot', {
      before: stay(i18n, entry.before),
      after: stay(i18n, entry.after),
    });
  if (entry.action === 'DOCUMENT_KIND_CHANGED')
    return i18n.t('people.trail.change.emergencyListFoot', {
      before: documentKind(i18n, entry.before),
      after: documentKind(i18n, entry.after),
    });
  if (entry.action === 'CHILD_LIST_SEEN') {
    const [n, fields] = [entry.after.split('|', 1)[0]!, entry.after.slice(entry.after.indexOf('|') + 1)];
    const children = i18n.t(n === '1' ? 'people.audit.list.emergencyOne' : 'people.audit.list.emergencyMany', { n });
    return `${fields} · ${children}`;
  }
  if (entry.action === 'CHILD_LIST_TEMPLATE') return entry.after || i18n.t('people.audit.list.templateGone');
  if (entry.action === 'STAFF_DOCUMENTS') {
    const key = TEAM_DOCUMENTS[entry.after];
    return key ? i18n.t(key) : '';
  }
  const diagnoses = entry.action === 'DIAGNOSES_PRINTED';
  if (entry.action !== 'EMERGENCY_LIST_PRINTED' && !diagnoses) return undefined;
  const f = JSON.parse(entry.after) as {
    site?: string;
    level?: string;
    class?: string;
    only?: boolean;
    children: number;
    searched?: boolean;
  };
  return [
    i18n.t(diagnoses ? 'people.audit.list.diagnoses' : 'people.audit.list.emergency'),
    f.site,
    f.level,
    f.class,
    f.only ? i18n.t('people.audit.list.emergencyOnly') : '',
    i18n.t(f.children === 1 ? 'people.audit.list.emergencyOne' : 'people.audit.list.emergencyMany', { n: f.children }),
    f.searched ? i18n.t('people.export.audit.searched') : '',
  ]
    .filter(Boolean)
    .join(' · ');
}
