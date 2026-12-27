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
import { GrpcStatus } from 'nggorpc';
import { Commune, CommuneRules, ListCommunesResponse } from '../../../gen/schulkern/core/v1/communes';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { focusAfterRender } from '../focus';
import { I18n } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { SaveNote } from '../settings/save-note';
import { CommunesApi, communeProblem } from './communes.api';
import { refused } from './letters.api';

/** A commune while it is changed. */
interface Draft {
  readonly id: string;
  readonly version: bigint;
  readonly name: string;
  readonly email: string;
  readonly street: string;
  readonly number: string;
  readonly postalCode: string;
  readonly town: string;
  readonly country: string;
  readonly key: string;
  readonly touched: boolean;
}

/**
 * *Schulgemeinden* (boards Communes, CommunesPhone; slice 9B.50; REQ-CUST-COMM-035, -036; UJ-19.S54): the communes the children belong to, kept by the whole office, and for the
 * school leadership the day of the yearly preparation with the templates. Live.
 */
@Component({
  selector: 'sk-communes-page',
  imports: [BackLink, Button, Field, Icon, Input, LeaveQuestion, RouterLink, SaveNote],
  providers: [Leave],
  templateUrl: './communes.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CommunesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CommunesApi);
  private readonly leave = inject(Leave);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly number = (event: Event) => Number(value(event));
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  protected readonly days = Array.from({ length: 31 }, (_, i) => i + 1);
  protected readonly months = computed(() => {
    const format = new Intl.DateTimeFormat(this.i18n.locale(), { month: 'long', timeZone: 'UTC' });
    return Array.from({ length: 12 }, (_, i) => ({ n: i + 1, name: format.format(Date.UTC(2027, i, 1)) }));
  });

  protected readonly data = signal<ListCommunesResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly draft = signal<Draft | undefined>(undefined);
  /** The commune that is to go, with the number of its children the office agreed to leave without one. */
  protected readonly removing = signal<{ readonly id: string; readonly children: number } | undefined>(undefined);
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  protected readonly problem = signal('');
  protected readonly stale = signal(false);

  private readonly typedRules = signal<{ readonly rules: CommuneRules; readonly version: bigint } | undefined>(
    undefined,
  );
  protected readonly rules = computed(
    () => this.typedRules()?.rules ?? this.data()?.rules ?? CommuneRules.fromPartial({}),
  );
  protected readonly rulesSaved = signal('');
  protected readonly rulesProblem = signal('');
  protected readonly rulesStale = signal(false);
  /** The templates that say no more than a commune gets, and the chosen one. */
  protected readonly schoolTemplates = computed(() =>
    (this.data()?.templates ?? []).filter((t) => t.fitsSchool || t.id === this.rules().schoolTemplateId),
  );
  protected readonly exitTemplates = computed(() =>
    (this.data()?.templates ?? []).filter((t) => t.fitsExit || t.id === this.rules().exitTemplateId),
  );
  private latest = 0;

  constructor() {
    effect(() => {
      this.api.changed();
      untracked(() => void this.load());
    });
    this.leave.watch({
      dirty: () => !!this.draft()?.touched || !!this.typedRules(),
      discard: () => {
        this.draft.set(undefined);
        this.typedRules.set(undefined);
      },
    });
  }

  mayLeave(): boolean | Promise<boolean> {
    return this.leave.mayLeave();
  }

  protected async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const data = await this.api.communes();
      if (mine !== this.latest) return;
      this.data.set(data);
      this.failed.set(false);
    } catch (error) {
      console.warn('the communes did not load', error);
      if (mine === this.latest) this.failed.set(true);
    }
  }

  private clear(): void {
    this.saved.set('');
    this.problem.set('');
    this.stale.set(false);
    this.removing.set(undefined);
  }

  protected edit(c?: Commune): void {
    this.clear();
    this.draft.set({
      id: c?.id ?? '',
      version: c?.version ?? 0n,
      name: c?.name ?? '',
      email: c?.email ?? '',
      street: c?.address?.street ?? '',
      number: c?.address?.buildingNumber ?? '',
      postalCode: c?.address?.postalCode ?? '',
      town: c?.address?.town ?? '',
      country: c?.address?.countryCode || 'CH',
      key: crypto.randomUUID(),
      touched: false,
    });
    focusAfterRender(this.injector, this.host, '[data-e2e="communes.name"]');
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
    await this.load();
    const now = this.data()?.communes.find((c) => c.id === id);
    if (now) this.edit(now);
    else this.close();
  }

  protected async save(): Promise<void> {
    const d = this.draft();
    if (!d || this.busy()) return;
    const placed = [d.street, d.number, d.postalCode, d.town].some((x) => x.trim());
    const address = placed
      ? {
          street: d.street.trim(),
          buildingNumber: d.number.trim(),
          postalCode: d.postalCode.trim(),
          town: d.town.trim(),
          countryCode: d.country.trim(),
        }
      : undefined;
    const commune = Commune.fromPartial({
      id: d.id,
      version: d.version,
      name: d.name.trim(),
      email: d.email.trim(),
      address,
    });
    await this.run(async () => {
      await this.api.save(d.key, commune);
      this.draft.set(undefined);
      await this.load();
      return this.i18n.t('communes.saved');
    });
  }

  protected async remove(c: Commune): Promise<void> {
    const agreed = this.removing()?.children ?? 0;
    await this.run(async () => {
      const children = await this.api.remove(crypto.randomUUID(), c, agreed);
      // More children than the office saw: it is asked again, with the new number.
      this.removing.set(children > 0 ? { id: c.id, children } : undefined);
      await this.load();
      return children > 0 ? '' : this.i18n.t('communes.removed');
    });
  }

  private async run(what: () => Promise<string>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.saved.set('');
    this.problem.set('');
    this.stale.set(false);
    try {
      this.saved.set(await what());
    } catch (error) {
      console.warn('the commune was not saved', error);
      this.problem.set(communeProblem(this.i18n, error));
      this.stale.set(refused(error, GrpcStatus.ABORTED) && !!this.draft());
      if (!this.draft()) await this.load();
    } finally {
      this.busy.set(false);
    }
  }

  protected rule(change: Partial<CommuneRules>): void {
    const version = this.typedRules()?.version ?? this.data()?.version ?? 0n;
    const rules = { ...this.rules(), ...change };
    // Without a month there is no day; with the first month the day begins at the first.
    this.typedRules.set({ rules: { ...rules, day: rules.month === 0 ? 0 : rules.day || 1 }, version });
    this.rulesProblem.set('');
    this.rulesSaved.set('');
  }

  protected async reloadRules(): Promise<void> {
    this.typedRules.set(undefined);
    this.rulesProblem.set('');
    this.rulesStale.set(false);
    await this.load();
  }

  protected async saveRules(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.rulesSaved.set('');
    this.rulesProblem.set('');
    this.rulesStale.set(false);
    try {
      await this.api.saveRules(
        crypto.randomUUID(),
        this.rules(),
        this.typedRules()?.version ?? this.data()?.version ?? 0n,
      );
      this.typedRules.set(undefined);
      await this.load();
      this.rulesSaved.set(this.i18n.t('communes.saved'));
    } catch (error) {
      console.warn('the rules of the communes were not saved', error);
      this.rulesProblem.set(communeProblem(this.i18n, error));
      this.rulesStale.set(refused(error, GrpcStatus.ABORTED));
    } finally {
      this.busy.set(false);
    }
  }
}
