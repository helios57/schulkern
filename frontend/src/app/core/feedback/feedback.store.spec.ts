import { FeedbackItem, FeedbackStatus } from '../../../gen/schulkern/core/v1/feedback';
import { mergeItems } from './feedback.store';

const item = (id: string, rowVersion: bigint, status = FeedbackStatus.FEEDBACK_STATUS_OPEN): FeedbackItem => ({
  id,
  number: 27n,
  note: 'Bitte den Schulnamen grösser anzeigen.',
  route: '/',
  build: '3f2a91c',
  locale: 'de-CH',
  viewport: '1280 × 800',
  hasImage: false,
  createdAt: new Date('2027-01-11T07:00:00Z'),
  status,
  closedRef: status === FeedbackStatus.FEEDBACK_STATUS_CLOSED ? '3f2a91c' : '',
  closedAt: undefined,
  rowVersion,
});

describe('mergeItems', () => {
  it('takes a newer version and drops an older or equal one', () => {
    const open = mergeItems(new Map(), [item('a', 1n)]);
    const closed = mergeItems(open, [item('a', 2n, FeedbackStatus.FEEDBACK_STATUS_CLOSED)]);
    expect(closed.get('a')?.status).toBe(FeedbackStatus.FEEDBACK_STATUS_CLOSED);
    // The list loaded before the close arrives after it: the closed item stays.
    const late = mergeItems(closed, [item('a', 1n), item('b', 1n)]);
    expect(late.get('a')?.rowVersion).toBe(2n);
    expect([...late.keys()]).toEqual(['a', 'b']);
    expect(open.get('a')?.rowVersion).toBe(1n);
  });
});
