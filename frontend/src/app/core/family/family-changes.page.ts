import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ContractCheck, FamilyChangeServiceDefinition } from '../../../gen/schulkern/core/v1/family_changes';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { numericDate, zurichDateTime } from '../people/labels';
import { EventStream } from '../rpc/events';

/** The type of the live event of a change to these entries (scopes office and finance). */
export const FAMILY_CHANGES_EVENT = 'schulkern.core.v1.FamilyChangesChanged';

/**
 * *Familienänderungen* (board AddressChange, state *Finanzen: Vertrag prüfen*; slice 9B.2, UJ-10.S3): the contracts finance checks because the
 * rights of a guardian who pays changed. The bill stays as it is; the reason of the change is for the school admin.
 */
@Component({
  selector: 'sk-family-changes-page',
  imports: [Button, Chip, Icon, PeopleSearch],
  templateUrl: './family-changes.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FamilyChangesPage {
  protected readonly i18n = inject(I18n);
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = FamilyChangeServiceDefinition;
  protected readonly day = numericDate;
  protected readonly at = zurichDateTime;
  protected readonly contracts = signal<readonly ContractCheck[] | null>(null);
  protected readonly search = new ListSearch();
  protected readonly shown = computed(() =>
    this.search.find(this.contracts() ?? [], (c) => [c.studentName, c.guardianName]),
  );
  protected readonly failed = signal(false);
  protected readonly busy = signal('');
  protected readonly notSaved = signal('');
  private latest = 0;

  constructor() {
    const events = inject(EventStream);
    const live = events.of(FAMILY_CHANGES_EVENT).subscribe(() => void this.load());
    const snapshots = events.snapshots.subscribe(() => void this.load());
    inject(DestroyRef).onDestroy(() => {
      live.unsubscribe();
      snapshots.unsubscribe();
    });
    void this.load();
  }

  private async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await firstValueFrom(
        this.transport.request(this.service, this.service.methods.listFamilyChanges, {}),
      );
      if (call !== this.latest) return;
      this.contracts.set(answer.contracts);
      this.failed.set(false);
    } catch (error) {
      console.warn('the changes in the families did not load', error);
      if (call === this.latest) this.failed.set(true);
    }
  }

  protected async done(c: ContractCheck): Promise<void> {
    if (this.busy()) return;
    this.busy.set(c.id);
    this.notSaved.set('');
    try {
      const request = { idempotencyKey: crypto.randomUUID(), checkId: c.id };
      await firstValueFrom(this.transport.request(this.service, this.service.methods.completeContractCheck, request));
      await this.load();
    } catch (error) {
      console.warn('the contract was not marked', error);
      this.notSaved.set(c.id);
    } finally {
      this.busy.set('');
    }
  }
}
