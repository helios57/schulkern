import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { ListTrialChildrenResponse, TrialChild } from '../../../gen/schulkern/core/v1/letters';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { focusAfterRender } from '../focus';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { PeopleTabs } from '../lists/people-tabs';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { numericDate, parseDate, value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { SaveNote } from '../settings/save-note';
import { LettersApi, refused } from './letters.api';

/** A trial child while she is changed; the days as they are typed. */
interface Draft {
  readonly id: string;
  readonly version: bigint;
  readonly firstName: string;
  readonly lastName: string;
  readonly siteId: string;
  readonly firstDay: string;
  readonly lastDay: string;
  readonly parents: string;
  readonly street: string;
  readonly number: string;
  readonly postalCode: string;
  readonly town: string;
  readonly country: string;
  readonly key: string;
  readonly touched: boolean;
}

const PROBLEMS: Readonly<Record<string, I18nKey>> = {
  first_name: 'letters.trial.problem.firstName',
  last_name: 'letters.trial.problem.lastName',
  first_day: 'letters.trial.problem.firstDay',
  last_day: 'letters.trial.problem.lastDay',
  address: 'letters.trial.problem.address',
};

/**
 * *Briefe* of the office (boards TrialChildren, TrialChildrenPhone; slice 9B.49; REQ-CUST-COMM-033; UJ-19.S52): the children who come for a trial, who stand in no other list,
 * with their letters and the way into the school; and the way to the letters of a child of the school.
 */
@Component({
  selector: 'sk-trial-children-page',
  imports: [Button, DateDots, Field, Icon, Input, LeaveQuestion, PeopleSearch, PeopleTabs, RouterLink, SaveNote],
  providers: [Leave],
  templateUrl: './trial-children.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TrialChildrenPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LettersApi);
  private readonly leave = inject(Leave);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly numericDate = numericDate;
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);

  protected readonly data = signal<ListTrialChildrenResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly draft = signal<Draft | undefined>(undefined);
  protected readonly removing = signal('');
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  protected readonly problem = signal('');
  protected readonly stale = signal(false);
  protected readonly search = new ListSearch();
  private latest = 0;

  protected readonly found = computed(() =>
    this.search.find(this.data()?.children ?? [], (c) => [c.firstName, c.lastName, c.parents]),
  );

  constructor() {
    effect(() => {
      this.api.changed();
      untracked(() => void this.load());
    });
    this.leave.watch({ dirty: () => !!this.draft()?.touched, discard: () => this.draft.set(undefined) });
  }

  mayLeave(): boolean | Promise<boolean> {
    return this.leave.mayLeave();
  }

  protected async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const data = await this.api.trialChildren();
      if (mine !== this.latest) return;
      this.data.set(data);
      this.failed.set(false);
    } catch (error) {
      console.warn('the trial children did not load', error);
      if (mine === this.latest) this.failed.set(true);
    }
  }

  protected days(c: TrialChild): string {
    const [first, last] = [numericDate(c.firstDay), numericDate(c.lastDay)];
    return first === last ? first : `${first} – ${last}`;
  }

  protected site(c: TrialChild): string {
    return this.data()?.sites.find((s) => s.id === c.siteId)?.name ?? '';
  }

  private clear(): void {
    this.saved.set('');
    this.problem.set('');
    this.stale.set(false);
    this.removing.set('');
  }

  protected async edit(c?: TrialChild): Promise<void> {
    if (this.draft()?.touched && !(await this.leave.mayLeave())) return;
    this.clear();
    const sites = this.data()?.sites ?? [];
    this.draft.set({
      id: c?.id ?? '',
      version: c?.version ?? 0n,
      firstName: c?.firstName ?? '',
      lastName: c?.lastName ?? '',
      siteId: c?.siteId ?? (sites.length === 1 ? sites[0]!.id : ''),
      firstDay: numericDate(c?.firstDay),
      lastDay: numericDate(c?.lastDay),
      parents: c?.parents ?? '',
      street: c?.address?.street ?? '',
      number: c?.address?.buildingNumber ?? '',
      postalCode: c?.address?.postalCode ?? '',
      town: c?.address?.town ?? '',
      country: c?.address?.countryCode || 'CH',
      key: crypto.randomUUID(),
      touched: false,
    });
    focusAfterRender(this.injector, this.host, '[data-e2e="letters.trial.firstName"]');
  }

  protected type(change: Partial<Draft>): void {
    this.draft.update((d) => (d ? { ...d, ...change, key: crypto.randomUUID(), touched: true } : d));
    this.problem.set('');
  }

  protected close(): void {
    this.clear();
    this.draft.set(undefined);
  }

  protected async reload(): Promise<void> {
    const id = this.draft()?.id;
    this.close();
    await this.load();
    const now = this.data()?.children.find((c) => c.id === id);
    if (now) await this.edit(now);
  }

  protected async save(): Promise<void> {
    const d = this.draft();
    if (!d || this.busy()) return;
    this.clear();
    const firstDay = parseDate(d.firstDay);
    // One day needs no second one.
    const lastDay = d.lastDay.trim() ? parseDate(d.lastDay) : firstDay;
    if (!firstDay || !lastDay) {
      this.problem.set(this.i18n.t(firstDay ? PROBLEMS['last_day']! : PROBLEMS['first_day']!));
      return;
    }
    const somewhere = [d.street, d.number, d.postalCode, d.town].some((x) => x.trim());
    this.busy.set(true);
    try {
      await this.api.saveTrialChild(
        d.key,
        TrialChild.fromPartial({
          id: d.id,
          version: d.version,
          firstName: d.firstName,
          lastName: d.lastName,
          siteId: d.siteId,
          firstDay,
          lastDay,
          parents: d.parents,
          address: somewhere
            ? {
                street: d.street,
                buildingNumber: d.number,
                postalCode: d.postalCode,
                town: d.town,
                countryCode: d.country,
              }
            : {},
        }),
      );
      await this.load();
      if (this.draft() === d) this.draft.set(undefined);
      this.saved.set(this.i18n.t('letters.saved'));
    } catch (error) {
      this.refuse(error);
    } finally {
      this.busy.set(false);
    }
  }

  private refuse(error: unknown): void {
    console.warn('the trial child was not saved', error);
    this.stale.set(refused(error, GrpcStatus.ABORTED));
    const gone = refused(error, GrpcStatus.NOT_FOUND) ? 'letters.trial.gone' : undefined;
    const said = error instanceof GrpcError ? PROBLEMS[error.message] : undefined;
    this.problem.set(this.i18n.t(this.stale() ? 'letters.stale' : (gone ?? said ?? 'letters.failed')));
  }

  protected async remove(c: TrialChild): Promise<void> {
    if (this.busy()) return;
    this.clear();
    this.busy.set(true);
    try {
      await this.api.removeTrialChild(crypto.randomUUID(), c);
      await this.load();
      this.saved.set(this.i18n.t('letters.trial.removed'));
    } catch (error) {
      this.refuse(error);
      if (this.stale()) await this.load();
    } finally {
      this.busy.set(false);
    }
  }
}
