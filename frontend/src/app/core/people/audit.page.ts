import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { AuditActor } from '../../../gen/schulkern/core/v1/governance';
import { AuditEntry } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { BackLink } from '../back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { AuditApi, AuditFilter } from './audit.api';
import { ACTION_GROUPS, AuditText, auditCsv } from './audit-text';
import { parseDate, value } from './labels';

/** A date field: its text, and the day it names (undefined while empty or wrong). */
interface DateInput {
  text: string;
  day: LocalDate | undefined;
  wrong: boolean;
}

const EMPTY: DateInput = { text: '', day: undefined, wrong: false };

function dateInput(text: string): DateInput {
  const trimmed = text.trim();
  const day = parseDate(trimmed);
  return { text, day, wrong: trimmed !== '' && day === undefined };
}

/**
 * The audit trail (board AuditTrail, UJ-17.S25, E12): the school admin and the DPO read who changed
 * what and when, with the reason, filtered by period, person and action, 50 entries and 50 more per
 * click, and export exactly the filtered entries as CSV. Entries cannot be changed or deleted: the
 * page has no such action, and the server has no such RPC.
 */
@Component({
  selector: 'sk-audit-page',
  imports: [DateDots, RouterLink, Button, Chip, Field, Input, Icon, BackLink],
  templateUrl: './audit.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AuditPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(AuditApi);
  private readonly session = inject(SessionStore);
  private readonly document = inject(DOCUMENT);
  protected readonly text = new AuditText(this.i18n);
  protected readonly groups = ACTION_GROUPS;
  protected readonly value = value;

  /** The school admin reaches the trail from the settings; the DPO from the menu. */
  protected readonly fromSettings = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);

  protected readonly from = signal<DateInput>(EMPTY);
  protected readonly to = signal<DateInput>(EMPTY);
  protected readonly actor = signal('');
  protected readonly group = signal('');

  protected readonly entries = signal<AuditEntry[]>([]);
  protected readonly total = signal<number | null>(null);
  protected readonly next = signal('');
  protected readonly actors = signal<AuditActor[]>([]);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  /** What the export did (a live region). */
  protected readonly note = signal('');

  protected readonly countText = computed(() => {
    const n = this.total() ?? 0;
    return this.i18n.t(n === 1 ? 'people.trail.count.one' : 'people.trail.count.other', { n });
  });

  /** The filters as the server takes them; null while a date is wrong. */
  private readonly filter = computed<AuditFilter | null>(() => {
    const from = this.from();
    const to = this.to();
    if (from.wrong || to.wrong) return null;
    const group = this.groups.find((g) => g.id === this.group());
    return {
      from: from.day,
      to: to.day,
      actorUserId: this.actor(),
      actions: group ? [...group.actions] : [],
      overridesOnly: group?.overrides ?? false,
    };
  });

  private latest = 0;

  constructor() {
    effect(() => {
      const filter = this.filter();
      if (filter) untracked(() => void this.load(filter));
    });
  }

  private async load(filter: AuditFilter): Promise<void> {
    const call = ++this.latest;
    try {
      const page = await this.api.page(filter);
      if (call !== this.latest) return;
      this.entries.set(page.entries);
      this.total.set(page.total);
      this.next.set(page.nextPageToken);
      // The person filter keeps the people who have acted, also when the page shows none of them.
      if (page.actors.length > 0 || this.actors().length === 0) this.actors.set(page.actors);
      this.failed.set(false);
    } catch (error) {
      console.warn('the audit trail did not load', error);
      if (call === this.latest) this.failed.set(true);
    }
  }

  protected async more(): Promise<void> {
    const filter = this.filter();
    const token = this.next();
    if (!filter || !token || this.busy()) return;
    const call = this.latest;
    this.busy.set(true);
    try {
      const page = await this.api.page(filter, token);
      if (call !== this.latest) return;
      this.entries.update((held) => [...held, ...page.entries]);
      this.total.set(page.total);
      this.next.set(page.nextPageToken);
    } catch (error) {
      console.warn('the next entries did not load', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }

  protected setFrom(text: string): void {
    this.note.set('');
    this.from.set(dateInput(text));
  }

  protected setTo(text: string): void {
    this.note.set('');
    this.to.set(dateInput(text));
  }

  protected setActor(id: string): void {
    this.note.set('');
    this.actor.set(id);
  }

  protected setGroup(id: string): void {
    this.note.set('');
    this.group.set(id);
  }

  protected reset(): void {
    this.note.set('');
    this.from.set(EMPTY);
    this.to.set(EMPTY);
    this.actor.set('');
    this.group.set('');
  }

  /** Downloads the filtered entries, every page of them, as protokoll.csv. */
  protected async exportCsv(): Promise<void> {
    const filter = this.filter();
    if (!filter || this.busy()) return;
    if (this.total() === 0) {
      this.note.set(this.i18n.t('people.trail.exportNone'));
      return;
    }
    this.busy.set(true);
    try {
      const entries = await this.api.all(filter);
      const name = this.i18n.t('people.trail.fileName');
      const url = URL.createObjectURL(
        new Blob([auditCsv(this.text, this.i18n, entries)], { type: 'text/csv;charset=utf-8' }),
      );
      const link = this.document.createElement('a');
      link.href = url;
      link.download = name;
      link.click();
      URL.revokeObjectURL(url);
      const n = entries.length;
      this.note.set(this.i18n.t(n === 1 ? 'people.trail.exported.one' : 'people.trail.exported.other', { name, n }));
    } catch (error) {
      console.warn('the export did not load', error);
      this.note.set(this.i18n.t('people.trail.exportFailed'));
    } finally {
      this.busy.set(false);
    }
  }
}
