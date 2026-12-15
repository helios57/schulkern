import { ApiKey, ApiKeyMode } from '../../../gen/schulkern/core/v1/api_keys';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { ApiKeyDraft, apiKeyLine, apiKeyProblem, usedKey } from './api-keys';

const draft = (extra: Partial<ApiKeyDraft>): ApiKeyDraft => ({
  name: 'Claude Datenübernahme',
  days: '30',
  mode: ApiKeyMode.API_KEY_MODE_WRITE,
  roles: [Role.ROLE_SCHOOL_ADMIN],
  ...extra,
});

const key = (extra: Partial<ApiKey>): ApiKey => ({
  id: 'k1',
  name: 'Claude Datenübernahme',
  mode: ApiKeyMode.API_KEY_MODE_WRITE,
  roles: [Role.ROLE_SCHOOL_ADMIN],
  allRoles: true,
  createdAt: new Date('2027-01-11T07:00:00Z'),
  expiresAt: new Date('2027-02-10T07:00:00Z'),
  lastUsedAt: undefined,
  lastUsedChannel: '',
  revokedAt: undefined,
  valid: true,
  ownerName: '',
  ownerRoles: [],
  ...extra,
});

describe('the form of a new API key (UJ-11.E23)', () => {
  it('refuses a missing or long name, days outside 1–90 and no role', () => {
    expect(apiKeyProblem(draft({}))).toBeNull();
    expect(apiKeyProblem(draft({ name: '  ' }))).toBe('name');
    expect(apiKeyProblem(draft({ name: 'ü'.repeat(61) }))).toBe('nameLong');
    expect(apiKeyProblem(draft({ name: 'ü'.repeat(60) }))).toBeNull();
    expect(apiKeyProblem(draft({ days: '91' }))).toBe('days');
    expect(apiKeyProblem(draft({ days: '90' }))).toBeNull();
    expect(apiKeyProblem(draft({ days: '0' }))).toBe('daysMin');
    expect(apiKeyProblem(draft({ days: 'x' }))).toBe('daysMin');
    expect(apiKeyProblem(draft({ roles: [] }))).toBe('roles');
  });
});

describe('the line of a key (UJ-11.S22)', () => {
  it('names the mode, all roles, the days in Zurich and that it was never used', () => {
    expect(apiKeyLine(key({}))).toEqual({
      mode: 'account.api.mode.write',
      roles: [],
      created: '11.01.2027',
      expires: '10.02.2027',
      used: '',
      channel: '',
    });
  });

  it('names a part of the roles, the read mode and the last use', () => {
    const line = apiKeyLine(
      key({
        mode: ApiKeyMode.API_KEY_MODE_READ,
        allRoles: false,
        roles: [Role.ROLE_TEACHER],
        lastUsedAt: new Date('2027-01-11T08:05:00Z'),
      }),
    );
    expect(line.mode).toBe('account.api.mode.read');
    expect(line.roles).toEqual(['shell.role.TEACHER']);
    expect(line.used).toBe('11.01.2027, 09:05');
    expect(line.channel).toBe('');
    expect(usedKey(line)).toBe('account.api.used');
  });

  it('names the channel of the last use (UJ-13.S15)', () => {
    const line = apiKeyLine(key({ lastUsedAt: new Date('2027-01-11T07:00:00Z'), lastUsedChannel: 'mcp' }));
    expect(line.channel).toBe('MCP');
    expect(usedKey(line)).toBe('account.api.used.channel');
    expect(apiKeyLine(key({ lastUsedAt: new Date('2027-01-11T07:00:00Z'), lastUsedChannel: 'api' })).channel).toBe(
      'API',
    );
    expect(usedKey(apiKeyLine(key({})))).toBe('account.api.used.never');
  });
});
