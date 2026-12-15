import { request } from 'node:http';
import type { APIRequestContext } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { AccountServiceDefinition } from '../../frontend/src/gen/schulkern/account/v1/account';
import { ApiKeyMode } from '../../frontend/src/gen/schulkern/core/v1/api_keys';
import { Role } from '../../frontend/src/gen/schulkern/core/v1/session';
import { ApiAccess, SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { rawRpc } from './rpc';

/**
 * The JSON API with personal keys (slice 1D.20; REQ-TECH-RPC-014, REQ-TECH-SEC-014): the school's setting and a key
 * set up over the raw RPC client of the person the request context belongs to, and calls of a tool through
 * POST /api/v1/{package.Service}/{Method}, as raw HTTP from the Node test process.
 */

export { ApiAccess, ApiKeyMode, Role };

/** Saves the school's API access as the school admin whose cookies the request context holds. */
export async function setApiAccess(request: APIRequestContext, url: string, access: ApiAccess): Promise<void> {
  const rpc = await rawRpc(request, url);
  try {
    const s = SettingsServiceDefinition;
    const now = await firstValueFrom(rpc.transport.request(s, s.methods.getSchoolSettings, {}));
    await firstValueFrom(
      rpc.transport.request(s, s.methods.saveSchoolSettings, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: now.settings!.version,
        section: { $case: 'apiAccess', apiAccess: access },
      }),
    );
  } finally {
    rpc.close();
  }
}

/** Creates a key for the person of the request context (her second factor is fresh) and returns it. */
export async function createApiKey(
  request: APIRequestContext,
  url: string,
  name: string,
  mode: ApiKeyMode,
  roles: Role[] = [],
): Promise<string> {
  const rpc = await rawRpc(request, url);
  try {
    const a = AccountServiceDefinition;
    const made = await firstValueFrom(
      rpc.transport.request(a, a.methods.createApiKey, {
        idempotencyKey: crypto.randomUUID(),
        name,
        expiresInDays: 30,
        mode,
        roles,
      }),
    );
    return made.secret;
  } finally {
    rpc.close();
  }
}

/** The answer of the API: the status and the JSON. */
export interface ApiAnswer {
  status: number;
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  body: any;
}

/**
 * A tool's call: POST /api/v1/<method> with the key, a JSON body and further headers. Plain node:http without
 * keep-alive, so no idle connection stays behind the call (the server's leak check after the test).
 */
export function callApi(
  url: string,
  key: string,
  method: string,
  body: unknown = {},
  headers: Record<string, string> = {},
): Promise<ApiAnswer> {
  const payload = JSON.stringify(body);
  return new Promise((resolve, reject) => {
    const req = request(
      `${url}/api/v1/${method}`,
      {
        method: 'POST',
        agent: false,
        headers: {
          Authorization: `Bearer ${key}`,
          'Content-Type': 'application/json',
          'Content-Length': Buffer.byteLength(payload),
          ...headers,
        },
      },
      (res) => {
        const chunks: Buffer[] = [];
        res.on('data', (c: Buffer) => chunks.push(c));
        res.on('end', () => {
          try {
            resolve({ status: res.statusCode ?? 0, body: JSON.parse(Buffer.concat(chunks).toString('utf8')) });
          } catch (error) {
            reject(error as Error);
          }
        });
        res.on('error', reject);
      },
    );
    req.on('error', reject);
    req.end(payload);
  });
}

/** The protocol revision the MCP server speaks (REQ-TECH-RPC-016). */
export const MCP_VERSION = '2026-07-28';

/**
 * A request of an MCP client to POST /mcp (slice 1D.22): one JSON-RPC message with the key, the protocol version and
 * the client's capabilities in _meta and the headers MCP-Protocol-Version, Mcp-Method and, for tools/call and
 * resources/read, Mcp-Name, as Claude Code sends them. Raw node:http without keep-alive, like callApi.
 */
export function callMcp(
  url: string,
  key: string,
  method: string,
  params: Record<string, unknown> = {},
  id = 1,
): Promise<ApiAnswer> {
  const name = method === 'tools/call' ? params.name : method === 'resources/read' ? params.uri : undefined;
  const payload = JSON.stringify({
    jsonrpc: '2.0',
    id,
    method,
    params: {
      ...params,
      _meta: {
        'io.modelcontextprotocol/protocolVersion': MCP_VERSION,
        'io.modelcontextprotocol/clientInfo': { name: 'e2e', version: '1' },
        'io.modelcontextprotocol/clientCapabilities': {},
      },
    },
  });
  return new Promise((resolve, reject) => {
    const req = request(
      `${url}/mcp`,
      {
        method: 'POST',
        agent: false,
        headers: {
          Authorization: `Bearer ${key}`,
          'Content-Type': 'application/json',
          Accept: 'application/json, text/event-stream',
          'Content-Length': Buffer.byteLength(payload),
          'MCP-Protocol-Version': MCP_VERSION,
          'Mcp-Method': method,
          ...(typeof name === 'string' ? { 'Mcp-Name': name } : {}),
        },
      },
      (res) => {
        const chunks: Buffer[] = [];
        res.on('data', (c: Buffer) => chunks.push(c));
        res.on('end', () => {
          try {
            resolve({ status: res.statusCode ?? 0, body: JSON.parse(Buffer.concat(chunks).toString('utf8')) });
          } catch (error) {
            reject(error as Error);
          }
        });
        res.on('error', reject);
      },
    );
    req.on('error', reject);
    req.end(payload);
  });
}
