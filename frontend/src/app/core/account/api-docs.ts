import { Injectable, inject } from '@angular/core';
import { Role, roleFromJSON } from '../../../gen/schulkern/core/v1/session';
import { PageOwner } from '../page-owner';

/**
 * The data of the API documentation page (slice 1D.21; REQ-TECH-RPC-015, API-AND-MCP §6): the methods of
 * GET /api/v1/methods.json, which the server generates from the proto comments and from authz.
 */

/** One field of a request or a response. */
export interface DocField {
  name: string;
  json: string;
  type: string;
  description: string;
  values?: string[];
  /** The oneof group of the field: at most one field of the group is set. */
  oneof?: string;
}

/** One message at the top of a method: what it asks or answers. */
export interface DocMessage {
  name: string;
  fullName: string;
  description: string;
  fields: DocField[];
}

/** The rights of a method, from authz: never from a comment. */
export interface DocRights {
  action: string;
  row: string;
  /** The names of the roles that pass the rule ("SECRETARY", "SCHOOL_ADMIN"). */
  roles: string[];
  readOnly: boolean;
  browserOnly: boolean;
  stepUp: boolean;
  /** "roles": the step-up is asked for only when roles are given. */
  stepUpWhen?: string;
}

/** One RPC of the API. */
export interface DocMethod {
  service: string;
  package: string;
  name: string;
  path: string;
  feature?: string;
  summary: string;
  description: string;
  command: boolean;
  /** The example is a template: copied as it stands it is refused. */
  template: boolean;
  /** What to read first (a list saved whole, the flags of a guardian). */
  notes: string[];
  overridable: boolean;
  warnings: boolean;
  rights: DocRights;
  codes: string[];
  reasons: string[];
  /** The warnings the comment names (CLASH, RULE_GRADE). */
  warningCodes: string[];
  request: DocMessage;
  response: DocMessage;
  example: unknown;
  curl: string;
}

/** Every role there is: a method that every role passes reads "Alle Rollen". */
export const ALL_ROLES = Object.values(Role).filter((v) => typeof v === 'number' && v > 0).length;

/** The id of a method in the page (and in its address): the service and the name. */
export function methodId(m: DocMethod): string {
  return `${m.service}/${m.name}`;
}

/** The role names of the person ("TEACHER"), from the roles WhoAmI answers. */
export function roleNames(roles: readonly Role[]): string[] {
  return roles.map((r) => `${Role[r] ?? ''}`.replace(/^ROLE_/, '')).filter((n) => n !== '');
}

/** The role as the proto knows it, for a name of the documentation ("SCHOOL_ADMIN"). */
export function roleOf(name: string): Role {
  return roleFromJSON(`ROLE_${name}`);
}

/** Whether a person with these roles may call the method: one of her roles passes its rule. */
export function mayCall(m: DocMethod, roles: readonly string[]): boolean {
  return m.rights.roles.some((r) => roles.includes(r));
}

/** What the list shows: the methods the person may call, or all; narrowed by the search words (every word must occur). */
export function filterMethods(
  methods: readonly DocMethod[],
  query: string,
  all: boolean,
  roles: readonly string[],
): DocMethod[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  return methods.filter((m) => {
    if (!all && !mayCall(m, roles)) return false;
    const text = `${m.service} ${m.name} ${m.summary} ${m.description}`.toLowerCase();
    return words.every((w) => text.includes(w));
  });
}

/** The methods by service, in the order of the list. */
export function groupByService(methods: readonly DocMethod[]): { service: string; methods: DocMethod[] }[] {
  const out: { service: string; methods: DocMethod[] }[] = [];
  for (const m of methods) {
    let g = out.find((x) => x.service === m.service);
    if (!g) {
      g = { service: m.service, methods: [] };
      out.push(g);
    }
    g.methods.push(m);
  }
  return out;
}

/** The documentation as the server serves it; the session cookie of the page is the credential. */
@Injectable({ providedIn: 'root' })
export class ApiDocsSource {
  private readonly owner = inject(PageOwner);

  async load(): Promise<DocMethod[]> {
    const response = await this.owner.fetch('/api/v1/methods.json', { cache: 'no-cache' });
    if (!response.ok) throw new Error(`methods.json: ${response.status}`);
    const body = (await response.json()) as { version: number; methods: DocMethod[] };
    if (body.version !== 1 || !Array.isArray(body.methods)) throw new Error('methods.json: unknown version');
    return body.methods;
  }
}
