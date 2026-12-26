import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError } from 'nggorpc';
import { map } from 'rxjs';
import { MissingCase, MissingOutcome, MissingSource } from '../../../gen/schulkern/safety/v1/missing';
import { EvacuationState } from '../../../gen/schulkern/safety/v1/evacuation';
import { BackLink } from '../../core/back-link';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { formatPhone } from '../../core/people/contact';
import { value } from '../../core/people/labels';
import { newestOf } from '../../core/rpc/live-api';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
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
  imports: [BackLink, Button, CaseCard, Field, Icon, Input, RouterLink],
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
  /** Whom she calls just now, with what is said. */
  protected readonly calling = signal<{ name: string; note: string } | undefined>(undefined);
  /** What was said, when a case of the check-in ends because the child is excused; undefined while she is not asked. */
  protected readonly excuse = signal<string | undefined>(undefined);
  protected readonly value = value;
  protected readonly here = EvacuationState.EVACUATION_STATE_PRESENT;
  /** "Erreicht, krank, vergessen zu melden": what a call has brought. */
  protected result(x: { reached: boolean; note: string }): string {
    const what = this.i18n.t(x.reached ? 'missing.call.reached' : 'missing.call.missed');
    return [what, x.note].filter(Boolean).join(', ');
  }

  /** A case of the check-in: somebody takes it, and every call is stored. */
  protected readonly ofRoll = computed(() => {
    const source = this.case()?.source;
    return source === MissingSource.MISSING_SOURCE_ROLL_CALL || source === MissingSource.MISSING_SOURCE_GONE;
  });
  /** The names on the list to call, each once with her numbers. */
  protected readonly toCall = computed(() => {
    const out: { name: string; role: string; phones: string[] }[] = [];
    for (const n of this.case()?.numbers ?? []) {
      const known = out.find((x) => x.name === n.name);
      if (known) known.phones.push(n.phone);
      else out.push({ name: n.name, role: n.role, phones: [n.phone] });
    }
    return out;
  });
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
    const own: Partial<Record<MissingOutcome, I18nKey>> = {
      [MissingOutcome.MISSING_OUTCOME_WITH_PARENT]: 'missing.closed.with',
      [MissingOutcome.MISSING_OUTCOME_LATE]: 'missing.closed.late',
      [MissingOutcome.MISSING_OUTCOME_EXCUSED]: 'missing.closed.excused',
      [MissingOutcome.MISSING_OUTCOME_REPORTED]: 'missing.closed.reported',
      [MissingOutcome.MISSING_OUTCOME_REPLACED]: 'missing.closed.replaced',
      [MissingOutcome.MISSING_OUTCOME_LEFT]: 'missing.closed.left',
    };
    if (c.wasHere) return this.i18n.t('missing.closed.wasHere', { name: c.firstName, time: c.wasHere });
    return this.i18n.t(own[c.outcome] ?? (c.asParent ? 'missing.closed.parent' : 'missing.closed.found'), {
      name: c.firstName,
      by: c.closedBy,
      time: c.closed,
    });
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
        this.calling.set(undefined);
        this.excuse.set(undefined);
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
  /** Which of two who contradict each other holds: a tick on the list of the check-in. */
  protected decide(here: boolean): Promise<void> {
    return this.run(() => this.api.decide(this.case()!, here));
  }
  protected close(): Promise<void> {
    return this.run(() => this.api.close(this.id()));
  }
  protected take(): Promise<void> {
    return this.run(() => this.api.take(this.id()));
  }
  protected async called(reached: boolean): Promise<void> {
    const said = this.calling()!;
    const id = this.id();
    // The form is gone with the click: left open until the answer, it would take in what is meant for the next call, and close with it. It comes back with its text when the call was not stored.
    await this.run(async () => {
      this.calling.set(undefined);
      try {
        await this.api.call(id, said.name, reached, said.note.trim());
      } catch (error) {
        if (id === this.id()) this.calling.set(said);
        throw error;
      }
    });
  }
  protected async excused(): Promise<void> {
    const note = this.excuse()!.trim();
    await this.run(() => this.api.close(this.id(), MissingOutcome.MISSING_OUTCOME_EXCUSED, note));
    if (!this.wrong()) this.excuse.set(undefined);
  }
}
