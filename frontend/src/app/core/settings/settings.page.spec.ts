import { GrpcError, GrpcStatus } from 'nggorpc';
import { serverErrorOf } from './settings.page';

// A refusal of the server names its field (INVALID_ARGUMENT); the form shows it at that field
// (REQ-CUST-GOV-024: invalid input is refused with a message next to the field).
describe('the settings form and the refusals of the server', () => {
  it('puts each named field at its own field, with what is wrong', () => {
    const at = (field: string) => serverErrorOf(new GrpcError(GrpcStatus.INVALID_ARGUMENT, field));
    expect(at('name')).toEqual({ key: 'settings.error.nameLong', field: 'name' });
    expect(at('short_name')).toEqual({ key: 'settings.error.shortLong', field: 'shortName' });
    expect(at('privacy_url')).toEqual({ key: 'settings.error.privacy', field: 'privacyUrl' });
    expect(at('first_day')).toEqual({ key: 'settings.error.yearOverlap', field: 'from' });
    expect(at('last_day')).toEqual({ key: 'settings.error.lastPast', field: 'to' });
    expect(at('last_overlap')).toEqual({ key: 'settings.error.lastOverlap', field: 'to' });
    expect(at('next_year_exists')).toEqual({ key: 'settings.error.nextExists' });
    expect(at('login_grade')).toEqual({ key: 'settings.error.grade', field: 'grade' });
    // A holiday or anything unknown has no field of its own: below the form.
    expect(at('holiday')).toEqual({ key: 'settings.error.holiday' });
    expect(at('section')).toEqual({ key: 'settings.error.save' });
  });

  it('names the children who hold the days of a school year', () => {
    const held = new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'year_in_use:Leo Keller|Lara Wenger');
    expect(serverErrorOf(held)).toEqual({
      key: 'settings.error.yearInUse',
      params: { names: 'Leo Keller, Lara Wenger' },
    });
  });

  it('names the demo domain at the privacy field, and says when the server did not answer', () => {
    expect(serverErrorOf(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'link_domain:demo.example.ch'))).toEqual({
      key: 'settings.error.linkDomain',
      params: { domain: 'demo.example.ch' },
      field: 'privacyUrl',
    });
    expect(serverErrorOf(new GrpcError(GrpcStatus.UNAVAILABLE, 'gone'))).toEqual({ key: 'settings.error.save' });
    expect(serverErrorOf(new Error('x'))).toEqual({ key: 'settings.error.save' });
  });
});
