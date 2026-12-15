import { expect, test } from '../../fixtures';
import { ApiAccess, ApiKeyMode, MCP_VERSION, callMcp, createApiKey, setApiAccess } from '../../fixtures/api';
import { useSession } from '../../fixtures/login';

// UJ-13: Claude connects through MCP (slice 1D.22; REQ-TECH-RPC-016). The test is the client: raw HTTP from Node with
// Karin's key, as Claude Code sends it (server/discover, tools/list, the four tools), then Karin's page shows the key's
// last use with the channel MCP.

const LIST_CLASSES = 'schulkern.core.v1.MasterDataService/ListClasses';

test.describe('UJ-13 the MCP server', () => {
  test('discover, the tools and a call through /mcp; the last use reads MCP @UJ-13.S15', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    await setApiAccess(page.request, server.url, ApiAccess.API_ACCESS_ALL);
    const key = await createApiKey(page.request, server.url, 'Claude Datenübernahme', ApiKeyMode.API_KEY_MODE_WRITE);

    // server/discover: the version, the capabilities and the server.
    const discover = await callMcp(server.url, key, 'server/discover');
    expect(discover.status).toBe(200);
    expect(discover.body.result.supportedVersions).toEqual([MCP_VERSION]);
    expect(Object.keys(discover.body.result.capabilities).sort()).toEqual(['resources', 'tools']);
    expect(discover.body.result.resultType).toBe('complete');
    expect(discover.body.result.cacheScope).toBe('private');
    const info = discover.body.result._meta['io.modelcontextprotocol/serverInfo'];
    expect(info.name).toBe('Schulkern');
    expect(info.version).not.toBe('');

    // tools/list: five tools in a fixed order.
    const tools = await callMcp(server.url, key, 'tools/list', {}, 2);
    expect(tools.body.result.tools.map((t: { name: string }) => t.name)).toEqual([
      'whoami',
      'find_methods',
      'describe_method',
      'call',
      'import_file',
    ]);

    // whoami: Karin, her roles, the key, the school year and the school's date.
    const me = await callMcp(server.url, key, 'tools/call', { name: 'whoami', arguments: {} }, 3);
    const who = me.body.result.structuredContent;
    expect(me.body.result.isError).toBe(false);
    expect(who.person.name).toBe('Karin Tobler');
    expect(who.roles).toContain('ROLE_SCHOOL_ADMIN');
    expect(who.key).toEqual({ name: 'Claude Datenübernahme', mode: 'WRITE', modeLabel: 'Lesen und ändern' });
    expect(who.today).toBe('2027-01-11');
    expect(who.schoolYear.name).not.toBe('');

    // find_methods, describe_method and call of ListClasses.
    const found = await callMcp(
      server.url,
      key,
      'tools/call',
      { name: 'find_methods', arguments: { query: 'class' } },
      4,
    );
    const names = found.body.result.structuredContent.methods.map((m: { method: string }) => m.method);
    expect(names).toContain(LIST_CLASSES);
    expect(names).toContain('schulkern.core.v1.MasterDataService/SaveClass');
    const described = await callMcp(
      server.url,
      key,
      'tools/call',
      { name: 'describe_method', arguments: { name: 'MasterDataService/ListClasses' } },
      5,
    );
    const doc = described.body.result.structuredContent;
    expect(doc.mayCall).toBe(true);
    expect(doc.requestSchema.$schema).toBe('https://json-schema.org/draft/2020-12/schema');
    expect(doc.responseSchema.$ref).toBe('#/$defs/schulkern.core.v1.ListClassesResponse');
    expect(Object.keys(doc.responseSchema.$defs)).toContain('schulkern.core.v1.SchoolClass');
    const called = await callMcp(
      server.url,
      key,
      'tools/call',
      { name: 'call', arguments: { method: LIST_CLASSES, input: {} } },
      6,
    );
    expect(called.body.result.isError).toBe(false);
    const classes = called.body.result.structuredContent.classes.map((c: { name: string }) => c.name);
    expect(classes).toContain('3./4. Klasse');

    // Karin's page: the key's last use names the channel.
    await page.goto('/account/api');
    await expect(page.getByTestId('api.key.line')).toContainText('zuletzt 11.01.2027, 08:00 · MCP');
    await shot('UJ-13.S15', 'ApiAccess');
  });
});
