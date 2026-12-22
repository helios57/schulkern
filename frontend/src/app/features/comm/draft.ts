import {
  Announcement,
  AnnouncementContent,
  AnnouncementKind,
  Attachment,
  Audience,
  AudienceKind,
  GetAnnouncementFormResponse,
  Photo,
} from '../../../gen/schulkern/comm/v1/announcements';
import type { I18nKey } from '../../core/i18n/i18n';
import { numericDate, parseDate } from '../../core/people/labels';

/** A photo with the children one recognises, or the word that there are none (`nobody`). */
export interface DraftPhoto {
  readonly id: string;
  readonly nobody: boolean;
  /** A published photo that is hidden: whoever is marked on it stays marked, only the photo itself can go. */
  readonly hidden?: boolean;
  readonly children: readonly { readonly id: string; readonly name: string }[];
}

/** What the form holds while it is open: every field as typed. */
export interface Draft {
  kind: AnnouncementKind;
  title: string;
  text: string;
  day: string;
  from: string;
  to: string;
  place: string;
  audience: AudienceKind;
  /** The levels, classes or children chosen. */
  ids: readonly string[];
  group: string;
  registration: boolean;
  until: string;
  questions: readonly string[];
  files: readonly Attachment[];
  photos: readonly DraftPhoto[];
  /** What a consent form asks. */
  consent: string;
}

export type Errors = Partial<
  Record<
    'title' | 'text' | 'day' | 'times' | 'until' | 'questions' | 'audience' | 'group' | 'consent' | 'photos',
    I18nKey
  >
>;

/** A new letter to the first audience the author may choose; with one class it is chosen already. */
export function emptyDraft(form: GetAnnouncementFormResponse): Draft {
  const audience = form.kinds[0] ?? AudienceKind.AUDIENCE_KIND_UNSPECIFIED;
  return {
    kind: AnnouncementKind.ANNOUNCEMENT_KIND_LETTER,
    title: '',
    text: '',
    day: '',
    from: '',
    to: '',
    place: '',
    audience,
    ids: preset(form, audience),
    group: '',
    registration: true,
    until: '',
    questions: [''],
    files: [],
    photos: [],
    consent: '',
  };
}

/** The one class, level or offering there is needs no choice. */
export function preset(form: GetAnnouncementFormResponse, audience: AudienceKind): string[] {
  const options =
    audience === AudienceKind.AUDIENCE_KIND_CLASSES
      ? form.classes
      : audience === AudienceKind.AUDIENCE_KIND_LEVELS
        ? form.levels
        : audience === AudienceKind.AUDIENCE_KIND_OFFERING
          ? form.offerings
          : [];
  return options.length === 1 ? [options[0]!.id] : [];
}

export function draftOf(a: Announcement): Draft {
  const c = a.content!;
  const e = c.event;
  return {
    kind: c.kind,
    title: c.title,
    text: c.text,
    day: numericDate(e?.day),
    from: e?.startsAt ?? '',
    to: e?.endsAt ?? '',
    place: e?.place ?? '',
    audience: c.audience!.kind,
    ids: c.audience!.ids,
    group: c.audience!.groupName,
    registration: e ? e.registration : true,
    until: numericDate(e?.registerUntil ?? c.consent?.answerUntil),
    questions: e?.questions.length ? e.questions : [''],
    files: a.attachments,
    photos: c.photos.map((p) => ({
      id: p.attachmentId,
      nobody: p.nobody,
      hidden: p.hidden,
      children: p.studentIds.map((id, i) => ({ id, name: p.studentNames[i] ?? '' })),
    })),
    consent: c.consent?.question ?? '',
  };
}

export const isConsent = (d: Draft) => d.kind === AnnouncementKind.ANNOUNCEMENT_KIND_CONSENT;
/** Every photo says whom one recognises, or that there is nobody. */
export const photosSaid = (d: Draft) => d.photos.every((p) => p.nobody || p.children.length > 0);
export const isEvent = (d: Draft) => d.kind === AnnouncementKind.ANNOUNCEMENT_KIND_EVENT;

/** "8.30", "8:30" and "0830" are 08:30; undefined for anything that is no time of day. */
export function parseTime(text: string): string | undefined {
  const m = /^\s*(\d{1,2})[.:]?(\d{2})\s*$/.exec(text);
  if (!m || Number(m[1]) > 23 || Number(m[2]) > 59) return undefined;
  return `${m[1]!.padStart(2, '0')}:${m[2]}`;
}

export function audienceOf(d: Draft): Audience {
  const named = [
    AudienceKind.AUDIENCE_KIND_LEVELS,
    AudienceKind.AUDIENCE_KIND_CLASSES,
    AudienceKind.AUDIENCE_KIND_GROUP,
    AudienceKind.AUDIENCE_KIND_OFFERING,
  ].includes(d.audience);
  const group = d.audience === AudienceKind.AUDIENCE_KIND_GROUP;
  return { kind: d.audience, ids: named ? [...d.ids] : [], groupName: group ? d.group.trim() : '' };
}

/** Whether the audience is complete, so its reach can be counted. */
export function audienceErrors(d: Draft): Errors {
  const a = audienceOf(d);
  const named = a.kind !== AudienceKind.AUDIENCE_KIND_SCHOOL && a.kind !== AudienceKind.AUDIENCE_KIND_COACHEES;
  const errors: Errors = {};
  if (named && a.ids.length === 0) errors.audience = 'comm.error.audience.none';
  if (a.kind === AudienceKind.AUDIENCE_KIND_GROUP && !a.groupName) errors.group = 'comm.error.groupName';
  return errors;
}

/** The content the server gets, or the fields that are missing; a published announcement keeps its audience. */
export function checkDraft(d: Draft, published: boolean): { content?: AnnouncementContent; errors: Errors } {
  const errors: Errors = published ? {} : audienceErrors(d);
  if (!d.title.trim()) errors.title = 'comm.error.title';
  const content: AnnouncementContent = {
    kind: d.kind,
    title: d.title,
    text: d.text,
    audience: audienceOf(d),
    event: undefined,
    attachmentIds: d.files.map((f) => f.id),
    photos: d.photos.map((p) =>
      Photo.fromPartial({ attachmentId: p.id, studentIds: p.children.map((c) => c.id), nobody: p.nobody }),
    ),
    consent: undefined,
  };
  if (isConsent(d)) {
    const answerUntil = parseDate(d.until);
    if (!d.consent.trim()) errors.consent = 'comm.error.consent';
    if (!answerUntil) errors.until = 'comm.error.answerUntil';
    content.consent = { question: d.consent, answerUntil, version: 0 };
  }
  if (isEvent(d)) {
    const day = parseDate(d.day);
    const [from, to] = [parseTime(d.from), parseTime(d.to)];
    const until = d.registration ? parseDate(d.until) : undefined;
    if (!day) errors.day = 'comm.error.day';
    if (!from || !to || from >= to) errors.times = 'comm.error.times';
    if (d.registration && !until) errors.until = 'comm.error.registerUntil';
    content.event = {
      day,
      startsAt: from ?? '',
      endsAt: to ?? '',
      place: d.place,
      registration: d.registration,
      registerUntil: until,
      questions: d.registration ? d.questions.map((q) => q.trim()).filter((q) => q) : [],
    };
  }
  return Object.keys(errors).length > 0 ? { errors } : { content, errors };
}
