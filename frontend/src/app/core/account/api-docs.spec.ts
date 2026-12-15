import { Role } from '../../../gen/schulkern/core/v1/session';
import { DocMethod, filterMethods, groupByService, mayCall, methodId, roleNames, roleOf } from './api-docs';

/** A method as the server documents it: only what these tests look at. */
function method(service: string, name: string, roles: string[], text = ''): DocMethod {
  return {
    service,
    package: 'schulkern.core.v1',
    name,
    path: `/api/v1/schulkern.core.v1.${service}/${name}`,
    summary: text,
    description: text,
    command: false,
    template: false,
    notes: [],
    overridable: false,
    warnings: false,
    rights: { action: 'a', row: 'r', roles, readOnly: false, browserOnly: false, stepUp: false },
    codes: [],
    reasons: [],
    warningCodes: [],
    request: { name: 'Req', fullName: 'x.Req', description: '', fields: [] },
    response: { name: 'Res', fullName: 'x.Res', description: '', fields: [] },
    example: {},
    curl: '',
  } as DocMethod;
}

const create = method(
  'MasterDataService',
  'CreateStudent',
  ['SECRETARY', 'SCHOOL_ADMIN'],
  'Adds a student as a new person',
);
const list = method('MasterDataService', 'ListPeople', ['SECRETARY', 'SCHOOL_ADMIN', 'TEACHER'], 'Lists the people');
const week = method('TeacherService', 'GetTeacherWeek', ['TEACHER'], 'The teacher week');
const all = [create, list, week];

describe('the API documentation list', () => {
  it('names the person roles as the documentation does', () => {
    expect(roleNames([Role.ROLE_TEACHER, Role.ROLE_SCHOOL_ADMIN])).toEqual(['TEACHER', 'SCHOOL_ADMIN']);
    expect(roleOf('SCHOOL_ADMIN')).toBe(Role.ROLE_SCHOOL_ADMIN);
  });

  it('shows by default only what the person may call, and everything on request', () => {
    expect(mayCall(create, ['TEACHER'])).toBe(false);
    expect(filterMethods(all, '', false, ['TEACHER']).map(methodId)).toEqual([
      'MasterDataService/ListPeople',
      'TeacherService/GetTeacherWeek',
    ]);
    expect(filterMethods(all, '', true, ['TEACHER'])).toHaveLength(3);
    expect(filterMethods(all, '', false, ['SECRETARY']).map((m) => m.name)).toEqual(['CreateStudent', 'ListPeople']);
  });

  it('searches the names and the texts, every word and in any case', () => {
    expect(filterMethods(all, 'person', true, []).map((m) => m.name)).toEqual(['CreateStudent']);
    expect(filterMethods(all, 'teacher WEEK', true, []).map((m) => m.name)).toEqual(['GetTeacherWeek']);
    expect(filterMethods(all, 'masterdata people', true, []).map((m) => m.name)).toEqual(['ListPeople']);
    expect(filterMethods(all, 'zebra', true, [])).toEqual([]);
  });

  it('groups the methods by service in the order of the list', () => {
    expect(groupByService(all).map((g) => [g.service, g.methods.length])).toEqual([
      ['MasterDataService', 2],
      ['TeacherService', 1],
    ]);
  });
});
