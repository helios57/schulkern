import { AuditEntry, PersonKind } from '../../../gen/schulkern/core/v1/people';
import { roleFromJSON } from '../../../gen/schulkern/core/v1/session';
import { I18n, I18nKey } from '../i18n/i18n';
import { ROLE_KEYS } from '../shell/shell';
import { FIELD_KEYS, flagKeys, zurichDateTime } from './labels';

/** The sections of the school settings as an audit entry names them (slices 1B.1, 1B.2). */
const SETTINGS_SECTIONS: Readonly<Record<string, I18nKey>> = {
  school: 'people.audit.settings.school',
  calendar: 'people.audit.settings.calendar',
  sign_in: 'people.audit.settings.sign_in',
  time_windows: 'people.audit.settings.time_windows',
};

/** The lists of the settings (slice 1B.2): an entry added, renamed or removed. */
const LIST_ENTRIES: Readonly<Record<string, { added: I18nKey; renamed: I18nKey; removed: I18nKey }>> = {
  room: {
    added: 'people.audit.room.added',
    renamed: 'people.audit.room.renamed',
    removed: 'people.audit.room.removed',
  },
  subject: {
    added: 'people.audit.subject.added',
    renamed: 'people.audit.subject.renamed',
    removed: 'people.audit.subject.removed',
  },
  site: {
    added: 'people.audit.site.added',
    renamed: 'people.audit.site.renamed',
    removed: 'people.audit.site.removed',
  },
};

/** A class or a room moved to another site: its name and the site before or after. */
const MOVED: Readonly<Record<string, I18nKey>> = {
  class_site: 'people.audit.classSite',
  room_site: 'people.audit.roomSite',
};

/** The name of each action of the trail (the chip of the Aktion column). */
const ACTIONS: Readonly<Record<string, I18nKey>> = {
  PERSON_CREATED: 'people.trail.action.PERSON_CREATED',
  PERSON_UPDATED: 'people.trail.action.PERSON_UPDATED',
  FIELD_CORRECTED: 'people.trail.action.FIELD_CORRECTED',
  CORRECTION_REMOVED: 'people.trail.action.CORRECTION_REMOVED',
  GUARDIAN_LINKED: 'people.trail.action.GUARDIAN_LINKED',
  GUARDIAN_FLAGS_CHANGED: 'people.trail.action.GUARDIAN_FLAGS_CHANGED',
  GUARDIAN_UNLINKED: 'people.trail.action.GUARDIAN_UNLINKED',
  ACCOUNT_LOCKED: 'people.trail.action.ACCOUNT_LOCKED',
  ACCOUNT_UNLOCKED: 'people.trail.action.ACCOUNT_UNLOCKED',
  INVITATION_SENT: 'people.trail.action.INVITATION_SENT',
  ROLES_CHANGED: 'people.trail.action.ROLES_CHANGED',
  COACH_CHANGED: 'people.trail.action.COACH_CHANGED',
  SETTINGS_CHANGED: 'people.trail.action.SETTINGS_CHANGED',
};

/** The choices of the action filter: the overrides, then the actions in groups (UJ-17.S25). */
export interface ActionGroup {
  id: string;
  key: I18nKey;
  actions: readonly string[];
  overrides: boolean;
}

export const ACTION_GROUPS: readonly ActionGroup[] = [
  { id: 'override', key: 'people.trail.group.override', actions: [], overrides: true },
  {
    id: 'corrections',
    key: 'people.trail.group.corrections',
    actions: ['FIELD_CORRECTED', 'CORRECTION_REMOVED', 'PERSON_UPDATED'],
    overrides: false,
  },
  { id: 'created', key: 'people.trail.group.created', actions: ['PERSON_CREATED'], overrides: false },
  {
    id: 'guardians',
    key: 'people.trail.group.guardians',
    actions: ['GUARDIAN_LINKED', 'GUARDIAN_FLAGS_CHANGED', 'GUARDIAN_UNLINKED'],
    overrides: false,
  },
  { id: 'locks', key: 'people.trail.group.locks', actions: ['ACCOUNT_LOCKED', 'ACCOUNT_UNLOCKED'], overrides: false },
  { id: 'invitations', key: 'people.trail.group.invitations', actions: ['INVITATION_SENT'], overrides: false },
  { id: 'roles', key: 'people.trail.group.roles', actions: ['ROLES_CHANGED'], overrides: false },
  { id: 'coaches', key: 'people.trail.group.coaches', actions: ['COACH_CHANGED'], overrides: false },
  { id: 'settings', key: 'people.trail.group.settings', actions: ['SETTINGS_CHANGED'], overrides: false },
];

function placed(value: string): { name: string; site: string } {
  try {
    const parsed = JSON.parse(value) as { name?: unknown; site?: unknown };
    return { name: String(parsed.name ?? ''), site: String(parsed.site ?? '') };
  } catch {
    return { name: '', site: value };
  }
}

/**
 * The texts of an audit entry in the reader's language: the dashboard's one-line summary (what) and
 * the columns of the full trail (board AuditTrail). The trail stores IDs, field names and values;
 * the names are read on the server when the trail is listed.
 */
export class AuditText {
  constructor(private readonly i18n: Pick<I18n, 't'>) {}

  /** The rights of an entry's value: the flags by their server names, "custody,academic_view". */
  rights(names: string): string {
    const set = new Set(names.split(','));
    const granted = flagKeys({
      custody: set.has('custody'),
      academicView: set.has('academic_view'),
      billing: set.has('billing'),
      pickup: set.has('pickup'),
      consentAuthority: set.has('consent_authority'),
      infoOnly: set.has('info_only'),
    }).granted.map((key) => this.i18n.t(key));
    return granted.length > 0 ? granted.join(', ') : this.i18n.t('people.none');
  }

  /** Roles by their server names ("TEACHER,SECRETARY") in the reader's language. */
  roleNames(names: string): string {
    return names
      .split(',')
      .map((name) => ROLE_KEYS[roleFromJSON('ROLE_' + name)])
      .filter((key) => key !== undefined)
      .map((key) => this.i18n.t(key))
      .join(', ');
  }

  /** A field's value as the trail shows it: a date as dd.MM.yyyy, nothing as "keine". */
  shown(field: string, text: string): string {
    if (!text) return this.i18n.t('people.none');
    return field === 'birth_date' ? text.split('-').reverse().join('.') : text;
  }

  named(name: string): string {
    return name || this.i18n.t('people.audit.gone');
  }

  field(entry: AuditEntry): string {
    const key = FIELD_KEYS[entry.field];
    return key ? this.i18n.t(key) : entry.field;
  }

  /** A change of the school settings, without a person's name. */
  settings(entry: AuditEntry): string {
    const list = LIST_ENTRIES[entry.field];
    if (list) {
      if (!entry.before) return this.i18n.t(list.added, { name: entry.after });
      if (!entry.after) return this.i18n.t(list.removed, { name: entry.before });
      return this.i18n.t(list.renamed, { before: entry.before, after: entry.after });
    }
    const moved = MOVED[entry.field];
    if (moved) {
      const was = placed(entry.before);
      const is = placed(entry.after);
      return this.i18n.t(moved, { name: is.name || was.name, before: was.site, after: is.site });
    }
    // field is the section saved (slice 1B.1): school, calendar or sign_in; time_windows (1B.2).
    const section = SETTINGS_SECTIONS[entry.field];
    return this.i18n.t('people.audit.settings', { section: section ? this.i18n.t(section) : entry.field });
  }

  /** The time of an entry: "11.01.2027, 08:00" in Zurich. */
  when(entry: AuditEntry): string {
    return zurichDateTime(entry.at);
  }

  /** Who acted: the name now, "gelöscht" for an account that is gone, the system for the operator or an import. */
  actor(entry: AuditEntry): string {
    if (entry.actorName) return entry.actorName;
    return this.i18n.t(entry.actorRoles.length > 0 ? 'people.audit.gone' : 'people.trail.system');
  }

  /** The roles the actor's session held. */
  roles(entry: AuditEntry): string {
    return entry.actorRoles
      .map((role) => ROLE_KEYS[role])
      .filter((key) => key !== undefined)
      .map((key) => this.i18n.t(key))
      .join(', ');
  }

  /** The action's name; an override is shown as one (Ausnahme). */
  action(entry: AuditEntry): string {
    if (entry.override) return this.i18n.t('people.audit.override');
    const key = ACTIONS[entry.action];
    return key ? this.i18n.t(key) : entry.action;
  }

  /** What an entry concerns: the person, or the school's settings. */
  subject(entry: AuditEntry): string {
    if (entry.subjectKind === PersonKind.PERSON_KIND_UNSPECIFIED) return this.i18n.t('people.trail.school');
    return this.named(entry.subjectName);
  }

  /** The change, before → after where the entry has both. */
  change(entry: AuditEntry): string {
    const child = this.named(entry.relatedName);
    switch (entry.action) {
      case 'FIELD_CORRECTED':
      case 'PERSON_UPDATED':
      case 'CORRECTION_REMOVED':
        return this.i18n.t('people.trail.change.field', {
          field: this.field(entry),
          before: this.shown(entry.field, entry.before),
          after: this.shown(entry.field, entry.after),
        });
      case 'ROLES_CHANGED':
        return this.i18n.t('people.trail.change.roles', {
          before: this.roleNames(entry.before) || this.i18n.t('people.none'),
          after: this.roleNames(entry.after) || this.i18n.t('people.none'),
        });
      case 'GUARDIAN_LINKED':
        return this.i18n.t('people.trail.change.linked', { child, rights: this.rights(entry.after) });
      case 'GUARDIAN_FLAGS_CHANGED':
        return this.i18n.t('people.trail.change.flags', {
          child,
          before: this.rights(entry.before),
          after: this.rights(entry.after),
        });
      case 'GUARDIAN_UNLINKED':
        return this.i18n.t('people.trail.change.unlinked', { child });
      case 'ACCOUNT_LOCKED':
        return this.i18n.t('people.trail.change.locked');
      case 'ACCOUNT_UNLOCKED':
        return this.i18n.t('people.trail.change.unlocked');
      case 'INVITATION_SENT':
        return this.i18n.t('people.trail.change.invited');
      case 'COACH_CHANGED':
        return this.i18n.t('people.trail.change.coach', { before: entry.before, after: entry.after });
      case 'PERSON_CREATED':
        return entry.after
          ? this.i18n.t('people.trail.change.createdWithRoles', { roles: this.roleNames(entry.after) })
          : this.i18n.t('people.trail.change.created');
      case 'SETTINGS_CHANGED':
        return this.settings(entry);
    }
    return entry.action;
  }

  /** The reason, or "keine nötig" where none was required. */
  reason(entry: AuditEntry): string {
    return entry.reason || this.i18n.t('people.trail.noReason');
  }
}

/** The byte order mark that tells Excel the file is UTF-8. */
export const BOM = String.fromCharCode(0xfeff);

/** One cell of a CSV line: quoted, with a leading formula character neutralised. */
function cell(text: string): string {
  const safe = /^[=+\-@\t\r]/.test(text) ? `'${text}` : text;
  return `"${safe.replaceAll('"', '""')}"`;
}

/** The trail as CSV (semicolons, as Excel in Switzerland opens it; a BOM for UTF-8), the columns of the table. */
export function auditCsv(text: AuditText, i18n: Pick<I18n, 't'>, entries: readonly AuditEntry[]): string {
  const header = [
    'people.trail.col.time',
    'people.trail.col.person',
    'people.trail.col.role',
    'people.trail.col.action',
    'people.trail.col.subject',
    'people.trail.col.change',
    'people.trail.col.reason',
  ] as const satisfies readonly I18nKey[];
  const lines = [header.map((key) => cell(i18n.t(key))).join(';')];
  for (const e of entries) {
    lines.push(
      [text.when(e), text.actor(e), text.roles(e), text.action(e), text.subject(e), text.change(e), text.reason(e)]
        .map(cell)
        .join(';'),
    );
  }
  return BOM + lines.join('\r\n') + '\r\n';
}
