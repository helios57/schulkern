import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  linkedSignal,
  signal,
  untracked,
} from '@angular/core';
import type { LoginStudent } from '../../../gen/schulkern/logins/v1/logins';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { ChildLogins } from './child-logins';
import { DemoWarning } from './demo-warning';
import { LoginsApi } from './logins.api';
import { PrintHint } from './print-hint';

/**
 * *Zugangsdaten* as a student sees her own and a guardian those of her children (boards Logins, LoginsPhone, view *Familie*; UJ-17.S133, E131, E134): to look at,
 * and for a guardian to print. A guardian without custody, one who is only informed and one to whom the child is not handed over find the same empty page.
 */
@Component({
  selector: 'sk-family-logins-page',
  imports: [ChildLogins, DemoWarning, PrintHint],
  template: `
    <header class="sk-pagehead">
      <div>
        <h1 class="sk-h1">{{ i18n.t('logins.family.title') }}</h1>
        <p class="sk-sm sk-muted sk-m0 sk-lg-lead">{{ i18n.t('logins.family.lead') }}</p>
      </div>
    </header>
    <sk-logins-demo />
    <sk-logins-print-hint [family]="!guardian()" />
    @if (lost()) {
      <p class="sk-row sk-row--info sk-m0" role="alert" data-e2e="login.lost">{{ i18n.t('logins.lost.family') }}</p>
    }
    @if (failed()) {
      <p class="sk-error" role="alert" data-e2e="logins.failed">{{ i18n.t('logins.failed') }}</p>
    }
    @if (children(); as list) {
      @for (c of list; track c.id) {
        <section class="sk-card sk-vstack sk-lg-narrow" [attr.aria-labelledby]="'lg-c-' + c.id" data-e2e="logins.child">
          <h2 class="sk-h2 sk-m0" [id]="'lg-c-' + c.id" data-e2e="logins.child.name">
            {{ c.firstName }} {{ c.lastName }}
          </h2>
          <sk-child-logins
            [studentId]="c.id"
            [shown]="together()"
            (answered)="arrived(c.id)"
            (gone)="lost.set(true); load()"
          />
        </section>
      } @empty {
        <p class="sk-card sk-empty sk-lg-narrow" data-e2e="logins.empty">{{ i18n.t('logins.family.empty') }}</p>
      }
    }
  `,
  host: { class: 'sk-page sk-lg-private' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FamilyLoginsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LoginsApi);
  private readonly session = inject(SessionStore);
  /** She prints the slips of her children; a student gets hers at the school. */
  protected readonly guardian = computed(() => this.session.view() === Role.ROLE_GUARDIAN);
  protected readonly children = signal<readonly LoginStudent[] | null>(null);
  protected readonly failed = signal(false);
  protected readonly lost = signal(false);
  private readonly answers = signal<ReadonlySet<string>>(new Set());
  /**
   * The logins of all children appear at once: were each drawn as it arrives, those of the first child would push the others down, and a tap meant for
   * one child would uncover, and log, the password of another. What is shown once stays.
   */
  protected readonly together = linkedSignal<boolean, boolean>({
    source: () => (this.children() ?? []).every((c) => this.answers().has(c.id)),
    computation: (all, before) => all || (before?.value ?? false),
  });

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  protected arrived(id: string): void {
    this.answers.update((all) => new Set(all).add(id));
  }

  private latest = 0;
  protected async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await this.api.list();
      if (call !== this.latest) return;
      this.children.set(answer.students);
      this.failed.set(false);
    } catch {
      if (call === this.latest) this.failed.set(true);
    }
  }
}
