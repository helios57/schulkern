import {
  AnnouncementKind,
  AudienceKind,
  GetAnnouncementFormResponse,
} from '../../../gen/schulkern/comm/v1/announcements';
import { audienceErrors, checkDraft, draftOf, emptyDraft, parseTime, preset } from './draft';

const form = GetAnnouncementFormResponse.fromPartial({
  kinds: [AudienceKind.AUDIENCE_KIND_CLASSES, AudienceKind.AUDIENCE_KIND_COACHEES, AudienceKind.AUDIENCE_KIND_GROUP],
  classes: [{ id: 'c1', name: '3./4. Klasse' }],
});

const event = {
  ...emptyDraft(form),
  kind: AnnouncementKind.ANNOUNCEMENT_KIND_EVENT,
  title: 'Ausflug',
  day: '06.10.2026',
  from: '8.30',
  to: '1530',
  until: '02.10.2026',
  questions: [' Stiefel? ', ''],
};

describe('the draft of an announcement', () => {
  it('begins with the first audience and its only class', () => {
    expect(emptyDraft(form)).toMatchObject({ audience: AudienceKind.AUDIENCE_KIND_CLASSES, ids: ['c1'] });
    const two = { ...form, classes: [...form.classes, { id: 'c2', name: '5./6. Klasse' }] };
    expect(preset(two, AudienceKind.AUDIENCE_KIND_CLASSES)).toEqual([]);
    expect(preset(form, AudienceKind.AUDIENCE_KIND_COACHEES)).toEqual([]);
  });

  it('reads times the way people type them', () => {
    expect(['8:30', '08.30', '0830', ' 15:05 '].map(parseTime)).toEqual(['08:30', '08:30', '08:30', '15:05']);
    expect(['', '24:00', '8:60', 'acht'].map(parseTime)).toEqual([undefined, undefined, undefined, undefined]);
  });

  it('sends an event with its trimmed questions', () => {
    const { content, errors } = checkDraft(event, false);
    expect(errors).toEqual({});
    expect(content?.event).toMatchObject({
      day: { year: 2026, month: 10, day: 6 },
      startsAt: '08:30',
      endsAt: '15:30',
      registerUntil: { year: 2026, month: 10, day: 2 },
      questions: ['Stiefel?'],
    });
    expect(content?.audience).toEqual({ kind: AudienceKind.AUDIENCE_KIND_CLASSES, ids: ['c1'], groupName: '' });
  });

  it('names what is missing, for a published one not its audience', () => {
    const bad = { ...event, title: ' ', day: '31.09.2026', to: '8:30', until: '', ids: [] };
    expect(Object.keys(checkDraft(bad, false).errors)).toEqual(['audience', 'title', 'day', 'times', 'until']);
    expect(Object.keys(checkDraft(bad, true).errors)).toEqual(['title', 'day', 'times', 'until']);
    expect(checkDraft(bad, false).content).toBeUndefined();
    const group = { ...event, audience: AudienceKind.AUDIENCE_KIND_GROUP, ids: ['s1'], group: '' };
    expect(audienceErrors(group)).toEqual({ group: 'comm.error.groupName' });
    expect(audienceErrors({ ...event, audience: AudienceKind.AUDIENCE_KIND_COACHEES, ids: [] })).toEqual({});
  });

  it('leaves out the deadline and the questions without a registration, and a letter the event', () => {
    const plain = checkDraft({ ...event, registration: false, until: 'x' }, false).content!;
    expect(plain.event).toMatchObject({ registration: false, registerUntil: undefined, questions: [] });
    const letter = checkDraft({ ...event, kind: AnnouncementKind.ANNOUNCEMENT_KIND_LETTER, day: '' }, false).content!;
    expect(letter.event).toBeUndefined();
  });

  it('opens a stored announcement as it was typed', () => {
    const { content } = checkDraft(event, false);
    const again = draftOf({ content, attachments: [] } as never);
    expect(again).toMatchObject({
      title: 'Ausflug',
      day: '06.10.2026',
      from: '08:30',
      until: '02.10.2026',
      questions: ['Stiefel?'],
    });
  });
});
