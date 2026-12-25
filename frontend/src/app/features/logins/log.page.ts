import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { ListLoginLogResponse, LoginAction, LoginLogEntry, LoginReason } from '../../../gen/schulkern/logins/v1/logins';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { AuditText } from '../../core/people/audit-text';
import { numericDate, value, zurichDateTime } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { LoginsApi } from './logins.api';

const ACTIONS: Readonly<Record<number, I18nKey>> = {
  [LoginAction.LOGIN_ACTION_VIEWED]: 'logins.action.viewed',
  [LoginAction.LOGIN_ACTION_UNREADABLE]: 'logins.action.unreadable',
  [LoginAction.LOGIN_ACTION_CHANGED]: 'logins.action.changed',
  [LoginAction.LOGIN_ACTION_PRINTED]: 'logins.action.printed',
  [LoginAction.LOGIN_ACTION_DELETED]: 'logins.action.deleted',
};

const REASONS: Readonly<Record<number, I18nKey>> = {
  [LoginReason.LOGIN_REASON_OFFICE]: 'logins.reason.office',
  [LoginReason.LOGIN_REASON_COACH]: 'logins.reason.coach',
  [LoginReason.LOGIN_REASON_DEPUTY]: 'logins.reason.deputy',
  [LoginReason.LOGIN_REASON_OWN]: 'logins.reason.own',
  [LoginReason.LOGIN_REASON_CUSTODY]: 'logins.reason.custody',
};

/** From how many children a day on the number stands out in the log: about a class. */
export const MANY = 10;

/**
 * *Protokoll der Zugangsdaten* (boards LoginLog, LoginLogPhone; UJ-17.S135) for the school admin and the data protection officer: who changed or
 * deleted which login of which child and when and, where the school logs it (S180), who saw or printed it, never a value, and what gave the person the right. Beside an uncovering stands of how many children the
 * person looked at logins that day; a teacher who entered the child into her module herself is marked.
 */
@Component({
  selector: 'sk-login-log-page',
  imports: [Button, Chip, Field, Icon, Input, RouterLink],
  template: `
    <header class="sk-pagehead">
      <div class="sk-vstack sk-vstack--tight">
        @if (admin()) {
          <a skButton variant="ghost" class="sk-btn--flush sk-self-start" routerLink="/logins" data-e2e="log.back"
            ><sk-icon name="back" />{{ i18n.t('logins.title') }}</a
          >
        }
        <h1 class="sk-h1 sk-m0">{{ i18n.t('logins.log.title') }}</h1>
        <p class="sk-sm sk-muted sk-m0 sk-lg-lead">
          {{ i18n.t(names()?.logReads === false ? 'logins.log.lead.changes' : 'logins.log.lead') }}
        </p>
      </div>
    </header>
    @if (failed()) {
      <p class="sk-error" role="alert" data-e2e="log.failed">{{ i18n.t('logins.failed') }}</p>
    }
    @if (names(); as n) {
      <section class="sk-card sk-lg-filters" role="search" [attr.aria-label]="i18n.t('logins.filter')">
        <sk-field [label]="i18n.t('logins.log.person')">
          <select skInput (change)="narrow({ actorUserId: value($event) })" data-e2e="log.person">
            <option value="">{{ i18n.t('logins.log.person.all') }}</option>
            @for (p of n.actors; track p.id) {
              <option [value]="p.id" [selected]="filter().actorUserId === p.id">{{ p.name }}</option>
            }
          </select>
        </sk-field>
        <sk-field [label]="i18n.t('logins.log.child')">
          <select skInput (change)="narrow({ studentId: value($event) })" data-e2e="log.child">
            <option value="">{{ i18n.t('logins.log.child.all') }}</option>
            @for (c of n.students; track c.id) {
              <option [value]="c.id" [selected]="filter().studentId === c.id">{{ c.name }}</option>
            }
          </select>
        </sk-field>
      </section>
      @if (rows().length > 0) {
        <table class="sk-table sk-table--cards" data-e2e="log.table">
          <thead>
            <tr>
              <th scope="col">{{ i18n.t('logins.log.child') }}</th>
              <th scope="col">{{ i18n.t('logins.log.what') }}</th>
              <th scope="col">{{ i18n.t('logins.services') }}</th>
              <th scope="col">{{ i18n.t('logins.log.person') }}</th>
              <th scope="col">{{ i18n.t('logins.log.at') }}</th>
            </tr>
          </thead>
          <tbody>
            @for (r of rows(); track r.id) {
              <tr data-e2e="log.row">
                <td data-e2e="log.row.child">{{ r.child }}</td>
                <td [attr.data-label]="i18n.t('logins.log.what')">
                  <span skChip [tone]="r.bad ? 'danger' : 'neutral'" data-e2e="log.row.action">{{ r.action }}</span>
                </td>
                <td [attr.data-label]="i18n.t('logins.services')" data-e2e="log.row.services">{{ r.services }}</td>
                <td [attr.data-label]="i18n.t('logins.log.person')">
                  <span>
                    <span data-e2e="log.row.person">{{ r.person }}</span>
                    @if (r.role) {
                      <span class="sk-xs sk-muted sk-block" data-e2e="log.row.role">{{ r.role }}</span>
                    }
                    @if (r.why) {
                      <span class="sk-xs sk-muted sk-block" data-e2e="log.row.why">{{ r.why }}</span>
                    }
                    @if (r.herself) {
                      <span skChip tone="warn" data-e2e="log.row.herself">{{ i18n.t('logins.reason.herself') }}</span>
                    }
                    @if (r.day) {
                      <span
                        class="sk-xs sk-block sk-num"
                        [class.sk-muted]="!r.many"
                        [class.sk-strong]="r.many"
                        data-e2e="log.row.day"
                        >{{ r.day }}</span
                      >
                    }
                  </span>
                </td>
                <td class="sk-num" [attr.data-label]="i18n.t('logins.log.at')" data-e2e="log.row.at">{{ r.at }}</td>
              </tr>
            }
          </tbody>
        </table>
      } @else {
        <p class="sk-card sk-empty sk-m0" role="status" data-e2e="log.empty">
          {{ i18n.t(filter().actorUserId || filter().studentId ? 'logins.log.noHit' : 'logins.log.empty') }}
        </p>
      }
      @if (more()) {
        <button skButton class="sk-self-start" [disabled]="busy()" (click)="load(true)" data-e2e="log.more">
          {{ i18n.t('logins.log.more') }}
        </button>
      }
      <p class="sk-xs sk-muted sk-m0">{{ i18n.t('logins.log.keep') }}</p>
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LoginLogPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LoginsApi);
  private readonly session = inject(SessionStore);
  private readonly words = new AuditText(inject(I18n));
  protected readonly value = value;
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  protected readonly names = signal<Pick<ListLoginLogResponse, 'actors' | 'students' | 'logReads'> | null>(null);
  private readonly entries = signal<readonly LoginLogEntry[]>([]);
  protected readonly more = signal(false);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  protected readonly filter = signal({ studentId: '', actorUserId: '' });
  protected readonly rows = computed(() =>
    this.entries().map((e) => ({
      id: e.id,
      child: e.studentName || this.i18n.t('logins.log.gone'),
      action: this.i18n.t(ACTIONS[e.action] ?? 'logins.action.viewed'),
      bad: e.action === LoginAction.LOGIN_ACTION_UNREADABLE,
      services: e.services.join(', '),
      person: e.actorName || this.i18n.t(e.actorUserId ? 'logins.log.gone' : 'logins.log.nightly'),
      role: e.actorUserId ? this.words.roleNames(e.actorRole.replaceAll('|', ',')) : '',
      why: this.why(e),
      herself: e.enteredHerself,
      day: this.day(e),
      many: e.childrenThatDay >= MANY,
      at: zurichDateTime(e.at),
    })),
  );

  constructor() {
    void this.load(false);
  }

  private why(e: LoginLogEntry): string {
    if (e.reason !== LoginReason.LOGIN_REASON_TEACHES) {
      const key = REASONS[e.reason];
      return key ? this.i18n.t(key) : '';
    }
    const since = e.since ? numericDate(e.since) : '';
    return e.enteredByName
      ? this.i18n.t('logins.reason.teaches.by', { since, name: e.enteredByName })
      : this.i18n.t('logins.reason.teaches', { since });
  }

  private day(e: LoginLogEntry): string {
    if (e.action !== LoginAction.LOGIN_ACTION_VIEWED && e.action !== LoginAction.LOGIN_ACTION_PRINTED) return '';
    return this.i18n.t(e.childrenThatDay === 1 ? 'logins.log.day.one' : 'logins.log.day.many', {
      n: e.childrenThatDay,
    });
  }

  protected narrow(change: Partial<{ studentId: string; actorUserId: string }>): void {
    this.filter.update((f) => ({ ...f, ...change }));
    void this.load(false);
  }

  private latest = 0;
  /** Reads the newest entries, or with `older` those after the last one. */
  protected async load(older: boolean): Promise<void> {
    const call = ++this.latest;
    this.busy.set(true);
    try {
      const after = older ? (this.entries().at(-1)?.id ?? '') : '';
      const answer = await this.api.log({ ...this.filter(), after });
      if (call !== this.latest) return;
      this.names.set({ actors: answer.actors, students: answer.students, logReads: answer.logReads });
      this.entries.update((all) => (older ? [...all, ...answer.entries] : answer.entries));
      this.more.set(answer.more);
      this.failed.set(false);
    } catch {
      if (call === this.latest) this.failed.set(true);
    } finally {
      if (call === this.latest) this.busy.set(false);
    }
  }
}
