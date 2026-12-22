import { SessionStore } from './rpc/session.store';

/** Where *Nachricht an den Coach* leads: a new message with the child and the coach chosen. */
export interface CoachMessage {
  link: string;
  params: Record<string, string>;
}

/** The address of a new message to the coach of a student ("" for the reader's own); undefined while the school has no messages, or she no coach. */
export function coachMessage(
  session: Pick<SessionStore, 'features'>,
  student: string,
  coach: string,
): CoachMessage | undefined {
  if (!coach || !session.features().includes('comm')) return undefined;
  return { link: '/post/messages/new', params: { ...(student ? { student } : {}), to: coach } };
}
