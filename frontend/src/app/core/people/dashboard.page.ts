import { ChangeDetectionStrategy, Component, computed, effect, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { AuditEntry, GetDashboardResponse, PersonKind } from '../../../gen/schulkern/core/v1/people';
import { roleFromJSON } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { longDate } from '../format/local-date';
import { I18n, I18nKey } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { ROLE_KEYS } from '../shell/shell';
import { FIELD_KEYS, Text, flagKeys, zurichDateTime } from './labels';
import { PeopleApi } from './people.api';

/** The sections of the school settings as an audit entry names them (slice 1B.1). */
const SETTINGS_SECTIONS: Readonly<Record<string, I18nKey>> = {
  school: 'people.audit.settings.school',
  calendar: 'people.audit.settings.calendar',
  sign_in: 'people.audit.settings.sign_in',
};

/**
 * The office's dashboard (board Dashboard, UJ-17.S1): what needs attention (open invitations, people
 * without an invitation), quick links and, for the school admin, the newest entries of the audit
 * trail. It loads again when the people change (live). Import issues, undeliverable addresses and a
 * feature's open work join with their slices.
 */
@Component({
  selector: 'sk-dashboard-page',
  imports: [RouterLink, Button, Chip, Icon],
  templateUrl: './dashboard.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DashboardPage {
  protected readonly i18n = inject(I18n);
  private readonly session = inject(SessionStore);
  private readonly api = inject(PeopleApi);

  protected readonly data = signal<GetDashboardResponse | null>(null);
  protected readonly failed = signal(false);
  protected readonly today = computed(() => {
    const today = this.session.me()?.today;
    return today ? longDate(today, this.i18n.locale()) : '';
  });
  /** The row about invitations: shown while someone waits for one or has not accepted it. */
  protected readonly invitations = computed(() => {
    const d = this.data();
    if (!d || d.invitationsOpen + d.notInvited === 0) return null;
    return {
      title: {
        key:
          d.invitationsOpen === 1 ? 'people.dashboard.invitationsOpen.one' : 'people.dashboard.invitationsOpen.other',
        params: { n: d.invitationsOpen },
      } satisfies Text,
      hint: {
        key: d.notInvited === 1 ? 'people.dashboard.notInvited.one' : 'people.dashboard.notInvited.other',
        params: { n: d.notInvited },
      } satisfies Text,
    };
  });

  constructor() {
    let latest = 0;
    effect(() => {
      this.api.changes();
      const call = ++latest;
      this.api.dashboard().then(
        (d) => {
          if (call === latest) this.data.set(d);
        },
        (error: unknown) => {
          console.warn('the dashboard did not load', error);
          if (call === latest) this.failed.set(true);
        },
      );
    });
  }

  /** The rights of an entry's value: the flags by their server names, "custody,academic_view". */
  private rights(names: string): string {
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
  private roleNames(names: string): string {
    return names
      .split(',')
      .map((name) => ROLE_KEYS[roleFromJSON('ROLE_' + name)])
      .filter((key) => key !== undefined)
      .map((key) => this.i18n.t(key))
      .join(', ');
  }

  /** A field's value as the trail shows it: a date as dd.MM.yyyy, nothing as "keine". */
  private shown(field: string, text: string): string {
    if (!text) return this.i18n.t('people.none');
    return field === 'birth_date' ? text.split('-').reverse().join('.') : text;
  }

  /** What an audit entry says, in the reader's language. */
  protected what(entry: AuditEntry): string {
    const name = this.named(entry.subjectName);
    const child = this.named(entry.relatedName);
    const fieldKey = FIELD_KEYS[entry.field];
    const field = fieldKey ? this.i18n.t(fieldKey) : entry.field;
    switch (entry.action) {
      case 'GUARDIAN_LINKED':
        return this.i18n.t('people.audit.guardianLinked', { name, child, rights: this.rights(entry.after) });
      case 'GUARDIAN_FLAGS_CHANGED':
        return this.i18n.t('people.audit.flagsChanged', { name, child, rights: this.rights(entry.after) });
      case 'GUARDIAN_UNLINKED':
        return this.i18n.t('people.audit.unlinked', { name, child });
      case 'FIELD_CORRECTED':
        return this.i18n.t('people.audit.fieldCorrected', {
          name,
          field,
          before: this.shown(entry.field, entry.before),
          after: this.shown(entry.field, entry.after),
        });
      case 'CORRECTION_REMOVED':
        return this.i18n.t('people.audit.correctionRemoved', { name, field });
      case 'PERSON_UPDATED':
        return this.i18n.t('people.audit.personUpdated', { name, field });
      case 'ACCOUNT_LOCKED':
        return this.i18n.t('people.audit.locked', { name });
      case 'ACCOUNT_UNLOCKED':
        return this.i18n.t('people.audit.unlocked', { name });
      case 'ROLES_CHANGED':
        return this.i18n.t('people.audit.rolesChanged', {
          name,
          before: this.roleNames(entry.before),
          after: this.roleNames(entry.after),
        });
    }
    if (entry.action === 'SETTINGS_CHANGED') {
      // field is the section saved (slice 1B.1): school, calendar or sign_in.
      const section = SETTINGS_SECTIONS[entry.field];
      return this.i18n.t('people.audit.settings', { section: section ? this.i18n.t(section) : entry.field });
    }
    if (entry.action === 'PERSON_CREATED') {
      const key =
        entry.subjectKind === PersonKind.PERSON_KIND_STAFF
          ? 'people.audit.staffCreated'
          : entry.subjectKind === PersonKind.PERSON_KIND_GUARDIAN
            ? 'people.audit.guardianCreated'
            : 'people.audit.studentCreated';
      return this.i18n.t(key, { name: this.named(entry.subjectName) });
    }
    return entry.action;
  }

  protected when(entry: AuditEntry): string {
    return zurichDateTime(entry.at);
  }

  private named(name: string): string {
    return name || this.i18n.t('people.audit.gone');
  }
}
