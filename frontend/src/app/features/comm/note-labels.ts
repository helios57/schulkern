import { ConferenceNote, ShortTalkKind } from '../../../gen/schulkern/comm/v1/conference_notes';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import type { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';

/** How a short talk was held, in the order of the form. */
export const TALK_KINDS: readonly { kind: ShortTalkKind; key: I18nKey }[] = [
  { kind: ShortTalkKind.SHORT_TALK_KIND_PHONE, key: 'rounds.talk.kind.phone' },
  { kind: ShortTalkKind.SHORT_TALK_KIND_IN_PERSON, key: 'rounds.talk.kind.person' },
  { kind: ShortTalkKind.SHORT_TALK_KIND_EMAIL, key: 'rounds.talk.kind.email' },
  { kind: ShortTalkKind.SHORT_TALK_KIND_OTHER, key: 'rounds.talk.kind.other' },
];

/** "04.11.2026, 08:00 · 1. Elterngespräch", or with how a talk was held. */
export function entryTitle(
  i18n: Pick<I18n, 't'>,
  e: { day?: LocalDate; startsAt: string; roundName: string; kind: ShortTalkKind },
): string {
  const kind = TALK_KINDS.find((k) => k.kind === e.kind);
  return [`${numericDate(e.day)}, ${e.startsAt}`, kind ? i18n.t(kind.key) : e.roundName].filter((t) => t).join(' · ');
}

/** "Lukas Meier, 04.11.2026, 09:10"; without the name when the account is gone. */
export function writtenBy(n: ConferenceNote): string {
  return [n.byName, numericDate(n.day), n.at].filter((t) => t).join(', ');
}
