import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  AccessLogCheck,
  HealthAccess,
  HealthAccessAction,
  ListHealthAccessRequest,
} from '../../../gen/schulkern/health/v1/health';
import { I18n, type I18nKey } from '../../core/i18n/i18n';
import { parseDate, value, zurichDateTime } from '../../core/people/labels';
import { ROLE_KEYS } from '../../core/shell/shell';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { HealthApi } from './health.api';

interface DateInput {
  text: string;
  day: LocalDate | undefined;
  wrong: boolean;
}

const EMPTY: DateInput = { text: '', day: undefined, wrong: false };

function dateInput(text: string): DateInput {
  const day = parseDate(text);
  return { text, day, wrong: text.trim() !== '' && !day };
}

/** The actions of the filter, in the order of the board. */
const ACTIONS: readonly HealthAccessAction[] = [
  HealthAccessAction.HEALTH_ACCESS_ACTION_CREATE,
  HealthAccessAction.HEALTH_ACCESS_ACTION_UPDATE,
  HealthAccessAction.HEALTH_ACCESS_ACTION_READ,
  HealthAccessAction.HEALTH_ACCESS_ACTION_DELETE,
  HealthAccessAction.HEALTH_ACCESS_ACTION_DENIED,
  HealthAccessAction.HEALTH_ACCESS_ACTION_FAILED,
  HealthAccessAction.HEALTH_ACCESS_ACTION_EXPORT,
];

const ACTION_KEYS: Readonly<Record<number, I18nKey>> = {
  1: 'health.log.do.1',
  2: 'health.log.do.2',
  3: 'health.log.do.3',
  4: 'health.log.do.4',
  5: 'health.log.do.5',
  6: 'health.log.do.6',
  7: 'health.log.do.7',
};

/** The codes the server answers with: what was touched, and what for. */
const FIELD_KEYS: Readonly<Record<string, I18nKey>> = {
  allergies: 'health.log.field.allergies',
  consent: 'health.log.field.consent',
  emergency_hint: 'health.log.field.emergency_hint',
  parents_note: 'health.log.field.parents_note',
  safety_flag: 'health.log.field.safety_flag',
  emergency_card: 'health.log.field.emergency_card',
  health_profile: 'health.log.field.health_profile',
  access_log: 'health.log.field.access_log',
  important_info: 'health.log.field.important_info',
  important_info_report: 'health.log.field.important_info_report',
  emergency_list_consent: 'health.log.field.emergency_list_consent',
  diagnosis: 'health.log.field.diagnosis',
  diagnosis_documents: 'health.log.field.diagnosis_documents',
  diagnosis_documents_handed_in: 'health.log.field.diagnosis_documents_handed_in',
  diagnosis_consent: 'health.log.field.diagnosis_consent',
  student_document: 'health.log.field.student_document',
  school_documents: 'health.log.field.school_documents',
};
const PURPOSE_KEYS: Readonly<Record<string, I18nKey>> = {
  PROFILE: 'health.log.why.PROFILE',
  CONSENT: 'health.log.why.CONSENT',
  CONSENT_REVOKED: 'health.log.why.CONSENT_REVOKED',
  VITAL_INTEREST: 'health.log.why.VITAL_INTEREST',
  TALK_WITH_PARENTS: 'health.log.why.TALK_WITH_PARENTS',
  NEW_CONSENT: 'health.log.why.NEW_CONSENT',
  EMERGENCY_CARD: 'health.log.why.EMERGENCY_CARD',
  PARENTS_NOTE: 'health.log.why.PARENTS_NOTE',
  SINGLE_CASE: 'health.log.why.SINGLE_CASE',
  EMERGENCY: 'health.log.why.EMERGENCY',
  NO_RIGHT: 'health.log.why.NO_RIGHT',
  NO_RIGHT_AGAIN: 'health.log.why.NO_RIGHT_AGAIN',
  RETENTION: 'health.log.why.RETENTION',
  ACCESS_LOG: 'health.log.why.ACCESS_LOG',
  KEY_ROTATION: 'health.log.why.KEY_ROTATION',
  CONSENT_REVOKED_FOR: 'health.log.why.CONSENT_REVOKED_FOR',
  CHAIN_SETTLED: 'health.log.why.CHAIN_SETTLED',
  IMPORTANT_INFO: 'health.log.why.IMPORTANT_INFO',
  IMPORTANT_INFO_REPORT: 'health.log.why.IMPORTANT_INFO_REPORT',
  EMERGENCY_LIST: 'health.log.why.EMERGENCY_LIST',
  CHILD_LIST: 'health.log.why.CHILD_LIST',
  CHILD_LIST_PRINT: 'health.log.why.CHILD_LIST_PRINT',
  CHECK_IN: 'health.log.why.CHECK_IN',
  DIAGNOSIS: 'health.log.why.DIAGNOSIS',
  FAMILY_FORM: 'health.log.why.FAMILY_FORM',
  DIAGNOSIS_LIST: 'health.log.why.DIAGNOSIS_LIST',
  DOCUMENT_SENT: 'health.log.why.DOCUMENT_SENT',
  DOCUMENT_OPENED: 'health.log.why.DOCUMENT_OPENED',
  DOCUMENT_CHECKED: 'health.log.why.DOCUMENT_CHECKED',
  DOCUMENT_REMOVED: 'health.log.why.DOCUMENT_REMOVED',
  SCHOOL_DOCUMENTS: 'health.log.why.SCHOOL_DOCUMENTS',
  DOCUMENT_RETURNED: 'health.log.why.DOCUMENT_RETURNED',
  DOCUMENT_RESTORED: 'health.log.why.DOCUMENT_RESTORED',
  DOCUMENT_CORRECTED: 'health.log.why.DOCUMENT_CORRECTED',
  DOCUMENT_NOTED: 'health.log.why.DOCUMENT_NOTED',
  RESTORED: 'health.log.why.RESTORED',
};

/** Who acted without an account. */
const NOBODY: Readonly<Record<string, I18nKey>> = {
  SYSTEM: 'health.log.system',
  OPERATOR: 'health.log.operator',
};

/** How many broken entries the page names before it only counts them. */
const NAMED = 10;

const NUMBER = new Intl.NumberFormat('de-CH');

/**
 * *Zugriffe auf Gesundheitsdaten* (boards HealthAccessLog, HealthAccessLogPhone; slice 6A.1; UJ-06.S1, E2, E20): the data protection officer
 * reads who read, changed or deleted which field of which child and why, never a content, filters, and checks the hash chain. Each look is an
 * entry too, so the page loads only when she asks for something.
 */
@Component({
  selector: 'sk-health-access-page',
  imports: [Button, Chip, DateDots, Field, Icon, Input],
  templateUrl: './access.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class HealthAccessPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(HealthApi);
  protected readonly value = value;
  protected readonly dateTime = zurichDateTime;
  protected readonly actions = ACTIONS;

  protected readonly name = signal('');
  protected readonly action = signal<HealthAccessAction>(HealthAccessAction.HEALTH_ACCESS_ACTION_UNSPECIFIED);
  protected readonly from = signal<DateInput>(EMPTY);
  protected readonly to = signal<DateInput>(EMPTY);

  protected readonly entries = signal<readonly HealthAccess[] | null>(null);
  protected readonly more = signal(false);
  protected readonly check = signal<AccessLogCheck | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);

  protected readonly filtered = computed(
    () => !!(this.name().trim() || this.action() || this.from().text || this.to().text),
  );
  protected readonly broken = computed(() => this.check()?.brokenAt ?? 0n);
  /** Something does not fit: an entry, or the number of incidents. */
  protected readonly wrong = computed(() => !!this.broken() || !!this.check()?.lostIncidents);
  protected readonly wrongTitle = computed(() =>
    this.broken()
      ? this.i18n.t('health.log.broken', { no: NUMBER.format(this.broken()) })
      : this.i18n.t('health.log.lost'),
  );
  protected readonly checkedText = computed(() => {
    const c = this.check();
    if (!c) return '';
    return this.i18n.t(c.entries === 1n ? 'health.log.checked.one' : 'health.log.checked.other', {
      n: NUMBER.format(c.entries),
      at: zurichDateTime(c.at),
    });
  });
  protected readonly rows = computed(() =>
    (this.entries() ?? []).map((e) => ({
      no: e.no,
      number: this.i18n.t('health.log.no', { no: NUMBER.format(e.no) }),
      who: e.actorName || this.i18n.t(NOBODY[e.actorRoles.join()] ?? 'health.log.gonePerson'),
      role: NOBODY[e.actorRoles.join()] ? '' : e.actorRoles.map((r) => this.role(r)).join(', '),
      act: this.actionLabel(e.action),
      refused:
        e.action === HealthAccessAction.HEALTH_ACCESS_ACTION_DENIED ||
        e.action === HealthAccessAction.HEALTH_ACCESS_ACTION_FAILED,
      child: e.studentName || this.i18n.t(e.aboutStudent ? 'health.log.goneChild' : 'health.log.itself'),
      what: e.fields.map((f) => this.known(FIELD_KEYS[f], f)).join(', '),
      why: this.known(PURPOSE_KEYS[e.purpose], e.purpose, { reason: e.reason }),
      at: zurichDateTime(e.at),
      bad: this.check()?.brokenNos.includes(e.no) ?? false,
    })),
  );

  constructor() {
    effect(() => {
      const request = this.request();
      if (request) untracked(() => void this.load(request));
    });
  }

  /** The filters as the server takes them; null while a date is wrong. */
  private readonly request = computed<ListHealthAccessRequest | null>(() => {
    const [from, to] = [this.from(), this.to()];
    if (from.wrong || to.wrong) return null;
    return { studentName: this.name(), action: this.action(), from: from.day, to: to.day, beforeNo: 0n };
  });

  private latest = 0;

  private async load(request: ListHealthAccessRequest): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await this.api.accesses(request);
      if (call !== this.latest) return;
      this.entries.set(answer.entries);
      this.more.set(answer.more);
      this.check.set(answer.check);
      this.failed.set(false);
    } catch (error) {
      console.warn('the access log did not load', error);
      if (call === this.latest) this.failed.set(true);
    }
  }

  protected async older(): Promise<void> {
    const [request, last, call] = [this.request(), this.entries()?.at(-1), this.latest];
    if (!request || !last || this.busy()) return;
    this.busy.set(true);
    try {
      const answer = await this.api.accesses({ ...request, beforeNo: last.no });
      if (call !== this.latest) return;
      this.entries.update((held) => [...(held ?? []), ...answer.entries]);
      this.more.set(answer.more);
    } catch (error) {
      console.warn('the older accesses did not load', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }

  protected async verify(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    try {
      this.check.set(await this.api.check());
      this.failed.set(false);
    } catch (error) {
      console.warn('the access log was not checked', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }

  protected setAction(text: string): void {
    this.action.set(Number(text) as HealthAccessAction);
  }

  protected setFrom(text: string): void {
    this.from.set(dateInput(text));
  }

  protected setTo(text: string): void {
    this.to.set(dateInput(text));
  }

  protected actionLabel(a: HealthAccessAction): string {
    return this.known(ACTION_KEYS[a], String(a));
  }

  /** A code of a newer server shows as it is, never as nothing. */
  private known(key: I18nKey | undefined, code: string, params: Record<string, string> = {}): string {
    return key ? this.i18n.t(key, params) : code;
  }

  /** The incidents the operator closed: they stay on the page for good. */
  protected readonly closed = computed(() => {
    const n = this.check()?.incidents ?? 0;
    return n ? this.i18n.t(n === 1 ? 'health.log.closed.one' : 'health.log.closed.other', { n: NUMBER.format(n) }) : '';
  });

  /** All breaks, when there is more than the one the title names. */
  protected others(c: AccessLogCheck): string {
    if (c.brokenNos.length < 2) return '';
    const list = c.brokenNos.slice(0, NAMED).map((n) => NUMBER.format(n));
    if (c.brokenNos.length > NAMED) list.push('…');
    return this.i18n.t('health.log.brokenAll', { n: NUMBER.format(c.brokenNos.length), list: list.join(', ') });
  }

  protected original(c: AccessLogCheck): string {
    return c.backupName
      ? this.i18n.t('health.log.export', { name: c.backupName, at: zurichDateTime(c.goodExportAt) })
      : this.i18n.t('health.log.noExport');
  }

  protected brokenText(c: AccessLogCheck): string {
    const lost = c.lostIncidents
      ? this.i18n.t(c.lostIncidents === 1 ? 'health.log.lostText.one' : 'health.log.lostText.other', {
          n: NUMBER.format(c.lostIncidents),
        })
      : '';
    return [c.brokenAt ? this.entryText(c) : '', lost].filter(Boolean).join(' ');
  }

  private entryText(c: AccessLogCheck): string {
    return this.i18n.t(c.missing ? 'health.log.brokenMissing' : 'health.log.brokenChanged', {
      no: NUMBER.format(this.broken()),
    });
  }

  private role(name: string): string {
    const key = ROLE_KEYS[Role[`ROLE_${name}` as keyof typeof Role] as Role];
    return key ? this.i18n.t(key) : name;
  }
}
