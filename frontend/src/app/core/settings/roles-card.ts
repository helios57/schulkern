import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { zurichTime } from '../format/zurich-time';
import { I18n, I18nKey } from '../i18n/i18n';
import { value } from '../people/labels';
import { SettingsApi } from './settings.api';

/** The roles of the staff, as the server names them, in the order of the card. */
const ROLES = [
  'SCHOOL_ADMIN',
  'TEACHER',
  'SECRETARY',
  'CARE_STAFF',
  'KITCHEN_STAFF',
  'BUS_DRIVER',
  'FINANCE_ADMIN',
  'DPO_AUDITOR',
] as const;
type RoleId = (typeof ROLES)[number];

/** Which name the server refused, and why: "role_name_taken:CARE_STAFF:TEACHER". */
export function refusedName(message: string): { role: string; key: I18nKey } | null {
  const [what = '', role = ''] = message.split(':');
  const key = (
    {
      role_name: 'settings.roles.error.bad',
      role_name_long: 'settings.roles.error.long',
      role_name_taken: 'settings.roles.error.taken',
    } as Record<string, I18nKey | undefined>
  )[what];
  return key ? { role, key } : null;
}

/**
 * *Rollen* (slice 9B.9; REQ-CUST-GOV-066; UJ-11.S60), a card of the school settings (board SettingsSchool): the school's own name of each role of the
 * staff, the same in every language. A name changes no right.
 */
@Component({
  selector: 'sk-roles-card',
  imports: [Button, Field, Icon, Input],
  templateUrl: './roles-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RolesCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SettingsApi);
  protected readonly roles = ROLES;
  protected readonly value = value;

  /** The own names that hold, by role. */
  private readonly own = computed(() => new Map(this.api.settings()?.roleNames.map((n) => [n.role, n.name])));
  /** The typed names of the open form; null while the card is read. */
  protected readonly draft = signal<Readonly<Record<string, string>> | null>(null);
  protected readonly refused = signal<{ role: string; key: I18nKey } | null>(null);
  protected readonly failed = signal(false);
  /** Somebody else saved names meanwhile: what is typed stays, and it cannot be saved before *Neuen Stand laden*. */
  protected readonly stale = signal(false);
  protected readonly saving = signal(false);
  protected readonly savedAt = signal('');
  private key = '';
  private opened: SchoolSettings | null = null;

  protected builtin(role: RoleId): string {
    return this.i18n.builtin(`shell.role.${role}`);
  }

  protected named(role: RoleId): string {
    return this.own().get(role) ?? '';
  }

  protected open(): void {
    this.key = crypto.randomUUID();
    this.opened = this.api.settings();
    this.draft.set(Object.fromEntries(ROLES.map((r) => [r, this.named(r)])));
    this.refused.set(null);
    this.failed.set(false);
    this.stale.set(false);
    this.savedAt.set('');
  }

  protected close(): void {
    this.draft.set(null);
  }

  protected type(role: RoleId, name: string): void {
    this.draft.update((d) => ({ ...d, [role]: name }));
    this.key = crypto.randomUUID();
    if (this.refused()?.role === role) this.refused.set(null);
  }

  protected errorOf(role: RoleId): string | undefined {
    const r = this.refused();
    return r?.role === role ? this.i18n.t(r.key) : undefined;
  }

  protected async save(): Promise<void> {
    const draft = this.draft();
    if (!draft || this.saving()) return;
    this.saving.set(true);
    this.refused.set(null);
    this.failed.set(false);
    try {
      // While only another card was saved meanwhile, the save is sent once more (sections.ts).
      const answer = await this.api.save(
        {
          idempotencyKey: this.key,
          section: {
            $case: 'roleNames',
            roleNames: { names: ROLES.map((role) => ({ role, name: draft[role]?.trim() ?? '' })) },
          },
        },
        this.opened,
      );
      this.draft.set(null);
      this.savedAt.set(answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '');
    } catch (error) {
      console.warn('saving the names of the roles failed', error);
      const wrong = error instanceof GrpcError ? refusedName(error.message) : null;
      if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED) this.stale.set(true);
      else if (wrong) this.refused.set(wrong);
      else this.failed.set(true);
    } finally {
      this.saving.set(false);
    }
  }
}
