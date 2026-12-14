import { Event, SubscribeResponse } from '../../../gen/schulkern/events/v1/events';
import { EventCursor } from './events';

const event = (seq: bigint, entityId = `e${seq}`): Event => ({
  publishedSeq: seq,
  type: 'schulkern.core.v1.FeedbackItem',
  entityId,
  rowVersion: 1n,
  payload: new Uint8Array(),
});
const batch = (head: bigint, events: Event[] = [], snapshot = false): SubscribeResponse => ({
  events,
  head,
  snapshotRequired: snapshot ? {} : undefined,
});

describe('EventCursor', () => {
  it('starts at the head of the first batch and passes on new events in order', () => {
    const cursor = new EventCursor();
    expect(cursor.take(batch(7n))).toEqual([]);
    expect(cursor.lastSeen).toBe(7n);
    expect(cursor.take(batch(9n, [event(8n), event(9n)]))?.map((e) => e.entityId)).toEqual(['e8', 'e9']);
    expect(cursor.lastSeen).toBe(9n);
  });

  it('drops what it has applied already, as a replay after a resume can repeat it', () => {
    const cursor = new EventCursor();
    cursor.take(batch(9n, [event(8n), event(9n)]));
    expect(cursor.take(batch(10n, [event(9n), event(10n)]))?.map((e) => e.entityId)).toEqual(['e10']);
  });

  it('follows a heartbeat head and asks for a reload on a snapshot', () => {
    const cursor = new EventCursor();
    cursor.take(batch(3n));
    expect(cursor.take(batch(5n))).toEqual([]);
    expect(cursor.lastSeen).toBe(5n);
    expect(cursor.take(batch(900n, [], true))).toBeNull();
    expect(cursor.lastSeen).toBe(900n);
  });

  it('resumes from -1 (a reload) after an empty log, as 0 would mean a fresh client with nothing to replay', () => {
    const cursor = new EventCursor();
    expect(cursor.resumeFrom()).toBe(0n);
    cursor.take(batch(0n));
    expect(cursor.resumeFrom()).toBe(-1n);
    cursor.take(batch(4n));
    expect(cursor.resumeFrom()).toBe(4n);
  });
});
