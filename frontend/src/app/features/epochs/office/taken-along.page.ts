import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { StudentOption } from '../../../../gen/schulkern/epochs/v1/catalog';
import { TakenChild, TakenOffering } from '../../../../gen/schulkern/epochs/v1/epoch_copies';
import { BackLink } from '../../../core/back-link';
import { I18n } from '../../../core/i18n/i18n';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { value } from '../../../core/people/labels';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { ModulesApi } from '../teacher/modules.api';
import { EpochCopiesApi } from './epoch-copies.api';
import { offeringLine, reasonText, split } from './taken-along';

/**
 * *Mitgenommene Kinder* (issue 559; REQ-CUST-ACAD-104; board TakenAlong): the children a copy takes along into an epoch, by offering, and those who do
 * not come along with the reason. Before the release a child is taken out or added; afterwards the page only shows who was enrolled.
 */
@Component({
  selector: 'sk-taken-along-page',
  imports: [BackLink, Button, Chip, Icon, PeopleSearch, RouterLink],
  templateUrl: './taken-along.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TakenAlongPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EpochCopiesApi);
  private readonly modules = inject(ModulesApi);
  private readonly epochId = inject(ActivatedRoute).snapshot.paramMap.get('epochId') ?? '';
  protected readonly value = value;
  protected readonly search = new ListSearch();

  protected readonly number = signal(0);
  protected readonly offerings = signal<readonly TakenOffering[]>([]);
  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  /** The offering whose last change was refused or not saved, and what to say. */
  protected readonly said = signal<{ offeringId: string; text: string } | null>(null);
  /** The offering in which a child is being added, and what the search for her finds. */
  protected readonly adding = signal('');
  protected readonly found = signal<readonly StudentOption[]>([]);
  private asked = 0;

  /** The offerings with their children, narrowed by the search; an offering without a match is left out while one searches. */
  protected readonly rows = computed(() =>
    this.offerings()
      .map((o) => ({ o, ...split(this.search.find(o.children, (c) => [c.name, c.className])) }))
      .filter((r) => !this.search.on() || r.in.length + r.out.length > 0),
  );
  protected readonly of = computed(() => this.offerings().reduce((n, o) => n + o.children.length, 0));
  protected readonly shown = computed(() => this.rows().reduce((n, r) => n + r.in.length + r.out.length, 0));
  protected readonly line = (o: TakenOffering) => offeringLine(this.i18n, o);
  protected readonly named = (s: StudentOption) => [s.name, s.className].filter(Boolean).join(' · ');
  protected readonly reason = (c: TakenChild) => reasonText(this.i18n, c);

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.loads.run());
    });
  }

  private readonly loads = new SingleFlight(() => this.read());

  private async read(): Promise<void> {
    try {
      const answer = await this.api.taken(this.epochId);
      this.number.set(answer.epochNumber);
      this.offerings.set(answer.offerings);
      this.failed.set(false);
    } catch (error) {
      console.warn('the children taken along did not load', error);
      this.failed.set(true);
    } finally {
      this.loaded.set(true);
    }
  }

  protected async change(o: TakenOffering, studentId: string, name: string, taken: boolean): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.said.set(null);
    try {
      const { child } = await this.api.change(o.offeringId, studentId, taken);
      if (taken && child && reasonText(this.i18n, child))
        this.said.set({
          offeringId: o.offeringId,
          text: this.i18n.t('epochs.taken.refused', { name, reason: reasonText(this.i18n, child) }),
        });
      else this.close();
      await this.loads.run();
    } catch (error) {
      console.warn('the child was not taken out or added', error);
      this.said.set({ offeringId: o.offeringId, text: this.i18n.t('epochs.taken.notSaved') });
    } finally {
      this.busy.set(false);
    }
  }

  protected open(o: TakenOffering): void {
    this.said.set(null);
    this.found.set([]);
    this.adding.set(o.offeringId);
  }

  protected close(): void {
    this.adding.set('');
    this.found.set([]);
  }

  protected async find(query: string): Promise<void> {
    const mine = ++this.asked;
    try {
      const found = await this.modules.searchStudents(query);
      if (mine === this.asked) this.found.set(found);
    } catch (error) {
      console.warn('the students were not found', error);
      if (mine === this.asked) this.found.set([]);
    }
  }
}
