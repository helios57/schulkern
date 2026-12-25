import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { FamilyServiceDefinition, MyChild, NextHolidays } from '../../../gen/schulkern/core/v1/family';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { ChildStanding } from '../family/child-standing';
import { numericDate } from '../people/labels';
import { I18n } from '../i18n/i18n';
import { EventStream } from '../rpc/events';
import { SessionStore } from '../rpc/session.store';
import { CHILDREN_EVENT } from './children-event';

/**
 * A guardian's children on the core start page (board Home, *Deine Kinder*): name, class, class
 * teacher and coach; an info-only link is marked. It loads again live when the office changes a link,
 * its rights or a child's master data (UJ-17.S8, S49); what the rights mean for a child stands on her card (ChildStanding, slice 9B.2).
 */
@Component({
  selector: 'sk-my-children',
  imports: [Chip, ChildStanding, Icon, RouterLink],
  templateUrl: './my-children.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MyChildren {
  protected readonly i18n = inject(I18n);
  protected readonly numericDate = numericDate;
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly session = inject(SessionStore, { optional: true });
  /** A child's half-days have their own page while the feature schedules is on (milestone 5B; UJ-02.S1). */
  protected readonly halfDays = computed(() => this.session?.features().includes('schedules') ?? false);
  /** The feature health is on: a child in her custody leads to *Gesundheit und Notfall* (UJ-06.E61). */
  protected readonly health = computed(() => this.session?.features().includes('health') ?? false);
  /** Her documents, the finished reports, while the feature learning is on (slice 6B.3; UJ-02.S94). */
  protected readonly documents = computed(() => this.session?.features().includes('learning') ?? false);
  protected readonly children = signal<readonly MyChild[] | null>(null);
  protected readonly holidays = signal<NextHolidays | undefined>(undefined);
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
      if (call !== this.latest) return;
      this.children.set(answer.children);
      this.holidays.set(answer.holidays);
    } catch (error) {
      console.warn('the children did not load', error);
    }
  }

  protected initials(c: MyChild): string {
    return (c.firstName.charAt(0) + c.lastName.charAt(0)).toUpperCase();
  }
}
