import { DestroyRef, Injectable, computed, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  FeedbackItem,
  FeedbackServiceDefinition,
  FeedbackServiceSendRequest,
} from '../../../gen/schulkern/core/v1/feedback';
import { EventStream } from '../rpc/events';

/** The type of the live event of an item (its payload is a FeedbackItem). */
export const FEEDBACK_EVENT = 'schulkern.core.v1.FeedbackItem';

/**
 * The person's own feedback items (board Feedback, Mein Feedback), live: the lazy store of the
 * feedback sheet. It loads the list once, then applies the FeedbackItem events of the event stream,
 * whose payload it decodes itself; an event whose row_version is not newer than the item it holds is
 * dropped. On a snapshot it loads the list again. Provided by the sheet: it exists while the sheet is
 * open.
 */
@Injectable()
export class FeedbackStore {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly byId = signal<ReadonlyMap<string, FeedbackItem>>(new Map());
  /** The list has been loaded once. */
  readonly loaded = signal(false);
  /** Newest first. */
  readonly items = computed(() => [...this.byId().values()].sort((a, b) => (a.number > b.number ? -1 : 1)));

  constructor() {
    const events = inject(EventStream);
    const live = events.of(FEEDBACK_EVENT).subscribe((event) => this.merge([FeedbackItem.decode(event.payload)]));
    const snapshots = events.snapshots.subscribe(() => void this.load());
    inject(DestroyRef).onDestroy(() => {
      live.unsubscribe();
      snapshots.unsubscribe();
    });
    void this.load();
  }

  /** Loads the list and merges it with what arrived meanwhile. */
  async load(): Promise<void> {
    try {
      const answer = await firstValueFrom(
        this.transport.request(FeedbackServiceDefinition, FeedbackServiceDefinition.methods.listMine, {}),
      );
      this.merge(answer.items);
      this.loaded.set(true);
    } catch (error) {
      console.warn('the feedback list did not load', error);
    }
  }

  /** Sends an item; the answer is the stored item (it also arrives as an event). */
  async send(request: FeedbackServiceSendRequest): Promise<FeedbackItem> {
    const answer = await firstValueFrom(
      this.transport.request(FeedbackServiceDefinition, FeedbackServiceDefinition.methods.send, request),
    );
    if (!answer.item) throw new Error('the server answered without the item');
    this.merge([answer.item]);
    return answer.item;
  }

  private merge(items: readonly FeedbackItem[]): void {
    this.byId.update((current) => mergeItems(current, items));
  }
}

/** The items by ID with newer versions taken in: an item whose row_version is not newer than the one held is dropped. */
export function mergeItems(
  current: ReadonlyMap<string, FeedbackItem>,
  items: readonly FeedbackItem[],
): ReadonlyMap<string, FeedbackItem> {
  const next = new Map(current);
  for (const item of items) {
    const held = next.get(item.id);
    if (!held || item.rowVersion > held.rowVersion) next.set(item.id, item);
  }
  return next;
}
