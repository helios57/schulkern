import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  AnnouncementKind,
  Attachment,
  AudienceKind,
  FieldChange,
  RegistrationState,
} from '../../../gen/schulkern/comm/v1/announcements';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import type { I18n, I18nKey } from '../../core/i18n/i18n';
import type { ChipTone } from '../../ui/chip';
import type { IconName } from '../../ui/icon';

export function kindName(i18n: I18n, kind: AnnouncementKind): string {
  if (kind === AnnouncementKind.ANNOUNCEMENT_KIND_CONSENT) return i18n.t('comm.kind.consent');
  if (kind === AnnouncementKind.ANNOUNCEMENT_KIND_REQUEST) return i18n.t('comm.kind.request');
  return i18n.t(kind === AnnouncementKind.ANNOUNCEMENT_KIND_EVENT ? 'comm.kind.event' : 'comm.kind.letter');
}

/** Whom an announcement is addressed to: "Ganze Schule", "3./4. Klasse", "Gruppe «Waldgruppe»"; `of` is whose coachees they are, for everyone but their coach. */
export function audienceName(i18n: I18n, kind: AudienceKind, names: readonly string[], of = ''): string {
  switch (kind) {
    case AudienceKind.AUDIENCE_KIND_SCHOOL:
      return i18n.t('comm.audience.school');
    case AudienceKind.AUDIENCE_KIND_COACHEES:
      return of ? i18n.t('comm.audience.coacheesOf', { name: of }) : i18n.t('comm.audience.coachees');
    case AudienceKind.AUDIENCE_KIND_GROUP:
      return i18n.t('comm.audience.named', { name: names.join(', ') });
    default:
      return names.join(', ');
  }
}

/** The choice of the audience in the form. */
export const AUDIENCE_CHOICE: Readonly<Record<number, I18nKey>> = {
  [AudienceKind.AUDIENCE_KIND_SCHOOL]: 'comm.audience.school',
  [AudienceKind.AUDIENCE_KIND_LEVELS]: 'comm.audience.levels',
  [AudienceKind.AUDIENCE_KIND_CLASSES]: 'comm.audience.classes',
  [AudienceKind.AUDIENCE_KIND_COACHEES]: 'comm.audience.coachees',
  [AudienceKind.AUDIENCE_KIND_GROUP]: 'comm.audience.group',
  [AudienceKind.AUDIENCE_KIND_OFFERING]: 'comm.audience.offering',
};

/** How the registration of a child is shown: icon and word, never colour alone. */
export const STATES: Readonly<Record<number, { key: I18nKey; tone: ChipTone; icon: IconName }>> = {
  [RegistrationState.REGISTRATION_STATE_OPEN]: { key: 'comm.state.open', tone: 'neutral', icon: 'minus' },
  [RegistrationState.REGISTRATION_STATE_REGISTERED]: { key: 'comm.state.registered', tone: 'ok', icon: 'check' },
  [RegistrationState.REGISTRATION_STATE_NOT_COMING]: { key: 'comm.state.notComing', tone: 'neutral', icon: 'close' },
  [RegistrationState.REGISTRATION_STATE_REQUESTED]: { key: 'comm.state.requested', tone: 'warn', icon: 'clock' },
};

/** The answer to a consent form. */
export const CONSENT: typeof STATES = {
  [RegistrationState.REGISTRATION_STATE_OPEN]: { key: 'comm.state.open', tone: 'warn', icon: 'clock' },
  [RegistrationState.REGISTRATION_STATE_REGISTERED]: { key: 'comm.consent.yes', tone: 'ok', icon: 'check' },
  [RegistrationState.REGISTRATION_STATE_NOT_COMING]: { key: 'comm.consent.no', tone: 'neutral', icon: 'close' },
};

/** What holds for the photos of a child: without a word there is no consent. */
export const PHOTO_CONSENT: typeof STATES = {
  ...CONSENT,
  [RegistrationState.REGISTRATION_STATE_OPEN]: { key: 'comm.consents.none', tone: 'neutral', icon: 'minus' },
};

/** "PDF · 180 KB". */
export function fileMeta(file: Attachment): string {
  const kinds: Readonly<Record<string, string>> = {
    'application/pdf': 'PDF',
    'image/jpeg': 'JPEG',
    'image/png': 'PNG',
  };
  const kb = Math.max(1, Math.round(Number(file.size) / 1024));
  const size = kb < 1024 ? `${kb} KB` : `${(kb / 1024).toFixed(1)} MB`;
  return `${kinds[file.contentType] ?? file.contentType} · ${size}`;
}

/** The allowed types as the school reads them: "PDF, JPEG, PNG". */
export function typeNames(types: readonly string[]): string {
  return types.map((t) => t.slice(t.indexOf('/') + 1).toUpperCase()).join(', ');
}

/** "Dienstag". */
export function weekday(day: LocalDate | undefined, locale: string, inSentence = false): string {
  if (!day) return '';
  const name = new Intl.DateTimeFormat(locale, { weekday: 'long', timeZone: 'utc' }).format(
    new Date(Date.UTC(day.year, day.month - 1, day.day)),
  );
  // French and Italian write it small, but not at the beginning of a line.
  return inSentence ? name : name.charAt(0).toUpperCase() + name.slice(1);
}

const FIELDS: Readonly<Record<string, I18nKey>> = {
  title: 'comm.field.title',
  text: 'comm.field.text',
  day: 'comm.field.day',
  starts_at: 'comm.field.startsAt',
  ends_at: 'comm.field.endsAt',
  place: 'comm.field.place',
  register_until: 'comm.field.registerUntil',
  attachments: 'comm.field.attachments',
  questions: 'comm.field.questions',
  registration: 'comm.field.registration',
  photos: 'comm.photos',
  answer_until: 'comm.field.answerUntil',
  consent_question: 'comm.consent.what',
};

const shown = (stored: string) => {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(stored);
  return m ? `${m[3]}.${m[2]}.${m[1]}` : stored || '–';
};

/** "Beginn: 08:30 → 09:00"; a field without values, such as the text, is only named. */
export function changeText(i18n: I18n, change: FieldChange): string {
  const key = FIELDS[change.field];
  const name = key ? i18n.t(key) : change.field;
  if (!change.before && !change.after) return name;
  return `${name}: ${shown(change.before)} → ${shown(change.after)}`;
}

/** The fields of the form that the server may name, with their texts. */
const REFUSED: Readonly<Record<string, I18nKey>> = {
  title: 'comm.error.title',
  text: 'comm.error.text',
  audience: 'comm.error.audience',
  group_name: 'comm.error.groupName',
  day: 'comm.error.day',
  times: 'comm.error.times',
  place: 'comm.error.place',
  register_until: 'comm.error.registerUntil',
  questions: 'comm.error.questions',
  attachments: 'comm.error.attachments',
  photos: 'comm.error.photos',
  question: 'comm.error.consent',
  answer_until: 'comm.error.answerUntil',
  late: 'comm.questions.over',
  unreadable: 'comm.questions.unreadable',
  value: 'comm.error.value',
  number: 'comm.error.value',
  option: 'comm.error.value',
  empty: 'comm.error.noFamily',
  answered: 'comm.error.answered',
  cancelled: 'comm.error.cancelled',
  over: 'comm.error.over',
  decided: 'comm.error.decided',
  all_read: 'comm.error.allRead',
  all_answered: 'comm.error.allAnswered',
  photo_children: 'comm.error.photoChildren',
  photo_hidden: 'comm.error.photoHidden',
  pictures: 'comm.error.pictures',
  no_consent: 'comm.error.noConsent',
  done: 'comm.error.settled',
  guardian_user_id: 'comm.error.guardian',
};

export function isStale(error: unknown): boolean {
  return error instanceof GrpcError && error.code === GrpcStatus.ABORTED;
}

/** Why the server refused, in the words of the page. */
export function refusal(i18n: I18n, error: unknown): string {
  const key = error instanceof GrpcError ? REFUSED[error.message] : undefined;
  return i18n.t(key ?? 'comm.error.other');
}
