import { ChangeDetectionStrategy, Component, computed, effect, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { AuditEntry, GetDashboardResponse, PersonKind } from '../../../gen/schulkern/core/v1/people';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { longDate } from '../format/local-date';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { Text, flagKeys, zurichDateTime } from './labels';
import { PeopleApi } from './people.api';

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

  /** What an audit entry says, in the reader's language. */
  protected what(entry: AuditEntry): string {
    if (entry.action === 'GUARDIAN_LINKED') {
      // after holds the granted flags by their server names: "custody,academic_view".
      const set = new Set(entry.after.split(','));
      const rights = flagKeys({
        custody: set.has('custody'),
        academicView: set.has('academic_view'),
        billing: set.has('billing'),
        pickup: set.has('pickup'),
        consentAuthority: set.has('consent_authority'),
        infoOnly: set.has('info_only'),
      }).granted.map((key) => this.i18n.t(key));
      return this.i18n.t('people.audit.guardianLinked', {
        name: this.named(entry.subjectName),
        child: this.named(entry.relatedName),
        rights: rights.join(', '),
      });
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
