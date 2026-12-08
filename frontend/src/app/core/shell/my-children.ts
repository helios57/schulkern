import { ChangeDetectionStrategy, Component, DestroyRef, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { FamilyServiceDefinition, MyChild } from '../../../gen/schulkern/core/v1/family';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { EventStream } from '../rpc/events';

/** The type of the live event of a change to a guardian's children (scope of the guardian's own account). */
export const CHILDREN_EVENT = 'schulkern.core.v1.ChildrenChanged';

/**
 * A guardian's children on the core start page (board Home, *Deine Kinder*): name, class, class
 * teacher and coach; an info-only link is marked. It loads again live when the office changes a link,
 * its rights or a child's master data (UJ-17.S8, S49).
 */
@Component({
  selector: 'sk-my-children',
  imports: [Chip, Icon],
  templateUrl: './my-children.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MyChildren {
  protected readonly i18n = inject(I18n);
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  protected readonly children = signal<readonly MyChild[] | null>(null);
  private latest = 0;

  constructor() {
    const events = inject(EventStream, { optional: true });
    const live = events?.of(CHILDREN_EVENT).subscribe(() => void this.load());
    const snapshots = events?.snapshots.subscribe(() => void this.load());
    inject(DestroyRef).onDestroy(() => {
      live?.unsubscribe();
      snapshots?.unsubscribe();
    });
    void this.load();
  }

  private async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await firstValueFrom(
        this.transport.request(FamilyServiceDefinition, FamilyServiceDefinition.methods.listMyChildren, {}),
      );
      if (call === this.latest) this.children.set(answer.children);
    } catch (error) {
      console.warn('the children did not load', error);
    }
  }

  protected initials(c: MyChild): string {
    return (c.firstName.charAt(0) + c.lastName.charAt(0)).toUpperCase();
  }
}
