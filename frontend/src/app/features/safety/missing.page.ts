import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError } from 'nggorpc';
import { map } from 'rxjs';
import { MissingCase, MissingOutcome } from '../../../gen/schulkern/safety/v1/missing';
import { BackLink } from '../../core/back-link';
import { I18n } from '../../core/i18n/i18n';
import { formatPhone } from '../../core/people/contact';
import { newestOf } from '../../core/rpc/live-api';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { dayText } from './attendance-text';
import { CaseCard } from './case-card';
import { MissingApi } from './missing.api';
import { afterText, seenText, toldText } from './missing-text';

/**
 * A child who is missing after an alarm (board MissingCase; UJ-09.S89, S91): who knows and who does not, what was seen and answered, the police and the end; for
 * a parent who was told the same question as on her start page.
 */
@Component({
  selector: 'sk-missing-page',
  imports: [BackLink, Button, CaseCard, Icon, RouterLink],
  templateUrl: './missing.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MissingPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MissingApi);
  protected readonly formatPhone = formatPhone;
  protected readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    requireSync: true,
  });
  protected readonly case = signal<MissingCase | undefined>(undefined);
  protected readonly failed = signal<'' | 'load' | 'none'>('');
  protected readonly busy = signal(false);
  protected readonly wrong = signal(false);
  /** The question before the case is closed stands open. */
  protected readonly closing = signal(false);
  private readonly loads = newestOf();

  protected readonly over = computed(() => {
    const c = this.case();
    if (!c?.day) return '';
    return [
      `${this.i18n.t('missing.title')} · ${dayText(c.day, this.i18n.locale())}`,
      c.since,
      afterText(this.i18n, c),
    ].join(', ');
  });
  protected readonly told = computed(() => (this.case() ? toldText(this.i18n, this.case()!) : ''));
  protected readonly seen = computed(() => (this.case() ? seenText(this.i18n, this.case()!) : ''));
  protected readonly end = computed(() => {
    const c = this.case();
    if (!c?.closed) return '';
    const withParent = c.outcome === MissingOutcome.MISSING_OUTCOME_WITH_PARENT;
    return this.i18n.t(
      withParent ? 'missing.closed.with' : c.asParent ? 'missing.closed.parent' : 'missing.closed.found',
      {
        name: c.firstName,
        by: c.closedBy,
        time: c.closed,
      },
    );
  });

  constructor() {
    // Another case: nothing of the one before, neither what it says nor a question or a button that would now mean somebody else.
    effect(() => {
      this.id();
      untracked(() => {
        this.case.set(undefined);
        this.failed.set('');
        this.closing.set(false);
        this.wrong.set(false);
      });
    });
    effect(() => {
      this.api.changes();
      const id = this.id();
      if (id) untracked(() => void this.load(id));
    });
  }

  private async load(id: string): Promise<void> {
    const newest = this.loads();
    try {
      const c = await this.api.get(id);
      if (!newest()) return;
      this.case.set(c);
      this.failed.set('');
    } catch (error) {
      console.warn('the case did not load', error);
      if (newest()) this.failed.set(error instanceof GrpcError && error.message === 'case' ? 'none' : 'load');
    }
  }

  private async run(what: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.wrong.set(false);
    try {
      await what();
      this.closing.set(false);
    } catch (error) {
      console.warn('the case did not change', error);
      this.wrong.set(true);
    } finally {
      this.busy.set(false);
    }
    await this.load(this.id());
  }

  protected tell(): Promise<void> {
    return this.run(() => this.api.tellParents(this.id()));
  }
  protected police(informed: boolean): Promise<void> {
    return this.run(() => this.api.police(this.id(), informed));
  }
  protected close(): Promise<void> {
    return this.run(() => this.api.close(this.id()));
  }
}
