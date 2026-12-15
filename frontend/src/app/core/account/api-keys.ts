import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  AccountServiceDefinition,
  CreateApiKeyResponse,
  ListApiKeysResponse,
} from '../../../gen/schulkern/account/v1/account';
import { ApiKey, ApiKeyMode } from '../../../gen/schulkern/core/v1/api_keys';
import { GovernanceServiceDefinition } from '../../../gen/schulkern/core/v1/governance';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { StepUp } from '../auth/step-up';
import { zurichDay } from '../format/zurich-time';
import type { I18nKey } from '../i18n/i18n';
import { ROLE_KEYS } from '../shell/shell';

/** The longest name of a key and the longest life in days (REQ-TECH-SEC-014). */
export const API_KEY_NAME_MAX = 60;
export const API_KEY_DAYS_MAX = 90;
export const API_KEY_DAYS_DEFAULT = 30;

/** A new key as the form holds it. */
export interface ApiKeyDraft {
  name: string;
  days: string;
  mode: ApiKeyMode;
  /** The roles the key holds; all of the person's roles when it holds every one. */
  roles: readonly Role[];
}

/** The fields of the form a value is wrong in: the name is missing or too long, the days above 90 or below 1, no role. */
export type ApiKeyProblem = 'name' | 'nameLong' | 'days' | 'daysMin' | 'roles';

/** What the form refuses before it asks the server; null when nothing. */
export function apiKeyProblem(d: ApiKeyDraft): ApiKeyProblem | null {
  const name = d.name.trim();
  if (name === '') return 'name';
  if ([...name].length > API_KEY_NAME_MAX) return 'nameLong';
  const days = Number(d.days);
  if (!/^\d+$/.test(d.days.trim()) || days < 1) return 'daysMin';
  if (days > API_KEY_DAYS_MAX) return 'days';
  if (d.roles.length === 0) return 'roles';
  return null;
}

/** The parts of a key's line: mode, roles, created, expiry and last use, each a key of the dictionaries with its values. */
export interface ApiKeyLine {
  mode: I18nKey;
  /** The roles' keys; empty means all roles. */
  roles: readonly I18nKey[];
  created: string;
  expires: string;
  /** The last use as dd.MM.yyyy, HH:MM; '' when the key was never used. */
  used: string;
  /** The transport of the last use, 'API' or 'MCP'; '' when the key was never used. */
  channel: string;
}

/** The parts of a key's line, the dates in Zurich (dd.MM.yyyy in every language). */
export function apiKeyLine(k: ApiKey): ApiKeyLine {
  const day = (d: Date | undefined) => (d ? zurichDay(d.toISOString()) : '');
  const used = k.lastUsedAt
    ? `${zurichDay(k.lastUsedAt.toISOString())}, ${new Intl.DateTimeFormat('de-CH', {
        hour: '2-digit',
        minute: '2-digit',
        hourCycle: 'h23',
        timeZone: 'Europe/Zurich',
      }).format(k.lastUsedAt)}`
    : '';
  return {
    mode: k.mode === ApiKeyMode.API_KEY_MODE_WRITE ? 'account.api.mode.write' : 'account.api.mode.read',
    roles: k.allRoles ? [] : k.roles.map((r) => ROLE_KEYS[r]).filter((x): x is I18nKey => !!x),
    created: day(k.createdAt),
    expires: day(k.expiresAt),
    used,
    channel: k.lastUsedAt ? (CHANNELS[k.lastUsedChannel] ?? '') : '',
  };
}

/** The names of the transports of a key's last use: the same in every language. */
const CHANNELS: Readonly<Record<string, string>> = { api: 'API', mcp: 'MCP' };

/** The key of the last use: with its channel, without one, or never. */
export function usedKey(line: ApiKeyLine): I18nKey {
  if (!line.used) return 'account.api.used.never';
  return line.channel ? 'account.api.used.channel' : 'account.api.used';
}

/**
 * The personal API keys (slice 1D.20; REQ-TECH-SEC-014, REQ-CUST-GOV-031): the own keys (AccountService) and,
 * for the school admin, every key of the school (GovernanceService). Creating one is a sensitive action: the
 * step-up prompt opens first and the same request is sent again (UJ-11.S22).
 */
@Injectable()
export class ApiKeysApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly stepUp = inject(StepUp);

  list(): Promise<ListApiKeysResponse> {
    const s = AccountServiceDefinition;
    return firstValueFrom(this.transport.request(s, s.methods.listApiKeys, {}));
  }

  async create(d: ApiKeyDraft, all: boolean): Promise<CreateApiKeyResponse> {
    const s = AccountServiceDefinition;
    const request = {
      idempotencyKey: crypto.randomUUID(),
      name: d.name.trim(),
      expiresInDays: Number(d.days),
      mode: d.mode,
      roles: all ? [] : [...d.roles],
    };
    return this.stepUp.run(
      () => firstValueFrom(this.transport.request(s, s.methods.createApiKey, request)),
      'shell.stepUp.action.apiKey',
    );
  }

  async revoke(keyId: string): Promise<void> {
    const s = AccountServiceDefinition;
    await firstValueFrom(
      this.transport.request(s, s.methods.revokeApiKey, { idempotencyKey: crypto.randomUUID(), keyId }),
    );
  }

  /** Every key of the school (the school admin). */
  async school(): Promise<readonly ApiKey[]> {
    const s = GovernanceServiceDefinition;
    return (await firstValueFrom(this.transport.request(s, s.methods.listSchoolApiKeys, {}))).keys;
  }

  async revokeSchool(keyId: string): Promise<void> {
    const s = GovernanceServiceDefinition;
    await firstValueFrom(
      this.transport.request(s, s.methods.revokeSchoolApiKey, { idempotencyKey: crypto.randomUUID(), keyId }),
    );
  }
}
