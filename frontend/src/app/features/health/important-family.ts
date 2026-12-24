import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { GrpcStatus } from 'nggorpc';
import type { GetImportantInfoResponse } from '../../../gen/schulkern/health/v1/emergency_list';
import { focusAfterRender } from '../../core/focus';
import { I18n } from '../../core/i18n/i18n';
import { zurichDay } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { EmergencyListApi } from './emergency-list.api';
import { refusedWith } from './health';
import { ImportantDraft, ImportantField, ImportantShown, closedKey, locked } from './important-text';

/**
 * *Wichtige Infos für den Notfall* for a guardian with custody (board HealthProfile; slice 9B.16; UJ-06.S81, S82, E81): what the school has written down,
 * the change she reports, which holds once the office has confirmed it, and whether the text may stand on the emergency list on the wall. Live.
 */
@Component({
  selector: 'sk-important-family',
  imports: [Button, Icon, ImportantField, ImportantShown, SaveNote],
  providers: [EmergencyListApi],
  template: `
    @if (data(); as d) {
      <section class="sk-card sk-vstack" aria-labelledby="if-title" data-e2e="important">
        <h2 class="sk-h3 sk-m0" id="if-title">{{ i18n.t('health.important.title') }}</h2>
        <p class="sk-sm sk-muted sk-m0">{{ i18n.t('health.important.family', { name: name() }) }}</p>
        <sk-important-shown [text]="d.text" />
        @if (d.report; as r) {
          <div class="sk-row sk-row--info sk-hp-info" data-e2e="important.waiting">
            <sk-icon name="clock" />
            <span class="sk-grow sk-min0">
              <span class="sk-block">{{
                i18n.t(r.reportedByName ? 'health.important.waiting' : 'health.important.waitingOn', {
                  name: r.reportedByName,
                  date: day(r.reportedAt),
                })
              }}</span>
              @if (r.text?.unreadable) {
                <span class="sk-error sk-block" data-e2e="important.waiting.unreadable">{{
                  i18n.t(closedKey(r.text))
                }}</span>
              } @else {
                <span class="sk-strong sk-block sk-hp-text sk-wrap-anywhere" data-e2e="important.waiting.text">{{
                  r.text?.text || i18n.t('health.important.removed')
                }}</span>
              }
            </span>
          </div>
        }
        @if (draft(); as f) {
          <form class="sk-form" novalidate (submit)="$event.preventDefault(); send()">
            <sk-important-field [text]="f.text" (textChange)="type($event)" [held]="busy()" />
            <div class="sk-actions sk-hp-end">
              <button skButton [disabled]="busy()" (click)="close()" data-e2e="important.cancel">
                {{ i18n.t('health.cancel') }}
              </button>
              <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="important.send">
                {{ i18n.t('health.important.send') }}
              </button>
            </div>
          </form>
        } @else if (!held()) {
          <button skButton class="sk-self-start" (click)="edit()" data-e2e="important.edit">
            <sk-icon name="edit" />{{ i18n.t('health.important.change') }}
          </button>
        }
        <sk-save-note
          okId="important.saved"
          badId="important.failed"
          [saved]="saved()"
          [failed]="problem()"
          [stale]="stale()"
          (reload)="reload()"
        />
        <label class="sk-check"
          ><input
            type="checkbox"
            [checked]="agreed()"
            [disabled]="consenting()"
            (change)="agree($event)"
            data-e2e="important.agree"
          /><span>{{ i18n.t('health.important.agree', { name: name() }) }}</span></label
        >
        <p class="sk-xs sk-muted sk-m0" data-e2e="important.agree.meta">{{ consent() }}</p>
        @if (notAgreed()) {
          <p class="sk-error sk-m0" role="alert" data-e2e="important.agree.failed">{{ i18n.t('health.saveFailed') }}</p>
        }
      </section>
    } @else if (failed()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="important.notLoaded">{{ i18n.t('health.important.failed') }}</p>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ImportantFamily {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EmergencyListApi);
  private readonly injector = inject(Injector);
  private readonly host: HTMLElement = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly day = zurichDay;
  protected readonly closedKey = closedKey;
  readonly studentId = input.required<string>();
  readonly name = input('');

  protected readonly data = signal<GetImportantInfoResponse | null>(null);
  /** The text or the open report does not open now: a report would take its place, and it would be lost. */
  protected readonly held = computed(() => locked(this.data()?.text) || locked(this.data()?.report?.text));
  protected readonly failed = signal(false);
  protected readonly draft = signal<ImportantDraft | null>(null);
  private readonly changed = signal(false);
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  protected readonly problem = signal('');
  protected readonly stale = signal(false);
  /** What she just ticked, until the server has answered. */
  private readonly ticked = signal<boolean | null>(null);
  protected readonly consenting = computed(() => this.ticked() !== null);
  protected readonly notAgreed = signal(false);
  protected readonly agreed = computed(() => this.ticked() ?? this.data()?.onList ?? false);
  protected readonly consent = computed(() => {
    const d = this.data();
    if (!d?.consentAt) return this.i18n.t('health.important.agree.never');
    const date = zurichDay(d.consentAt);
    const name = d.consentByName;
    if (d.onList) {
      return this.i18n.t(name ? 'health.important.agree.given' : 'health.important.agree.givenOn', { date, name });
    }
    return this.i18n.t(name ? 'health.important.agree.revoked' : 'health.important.agree.revokedOn', { date, name });
  });
  private latest = 0;

  constructor() {
    effect(() => {
      this.studentId();
      untracked(() => {
        this.data.set(null);
        this.busy.set(false);
        this.ticked.set(null);
        this.notAgreed.set(false);
        this.drop();
        void this.load();
      });
    });
    effect(() => {
      const change = this.api.info();
      if (!change || (change.studentId && change.studentId !== untracked(this.studentId))) return;
      untracked(() => void this.load());
    });
  }

  /** Something is typed that was not sent: the page asks before she goes. */
  typed(): boolean {
    return this.changed();
  }

  private clear(): void {
    this.saved.set('');
    this.problem.set('');
    this.stale.set(false);
  }

  private drop(): void {
    this.draft.set(null);
    this.changed.set(false);
    this.clear();
  }

  close(): void {
    this.drop();
    focusAfterRender(this.injector, this.host, '[data-e2e="important.edit"]');
  }

  /** The newest load, also one that a live change started meanwhile. */
  private loading: Promise<void> = Promise.resolve();

  private load(): Promise<void> {
    return (this.loading = this.read());
  }

  /** Waits until the page shows what the newest load found: an own load may have been overtaken by one of a live change. */
  private async settled(): Promise<void> {
    let last: Promise<void>;
    do {
      last = this.loading;
      await last;
    } while (last !== this.loading);
  }

  private async read(): Promise<void> {
    const [id, call] = [this.studentId(), ++this.latest];
    if (!id) return;
    try {
      const data = await this.api.important(id);
      if (call !== this.latest) return;
      this.data.set(data);
      this.failed.set(false);
    } catch (error) {
      console.warn('the important information did not load', error);
      if (call === this.latest) this.failed.set(true);
    }
  }

  /** Opens the form on her open report, else on what holds. */
  protected edit(): void {
    const d = this.data();
    if (!d || this.held()) return;
    this.clear();
    this.draft.set({
      studentId: this.studentId(),
      rowVersion: d.rowVersion,
      reportVersion: d.report?.rowVersion ?? 0n,
      key: crypto.randomUUID(),
      text: (d.report && !d.report.text?.givenUp ? d.report.text?.text : d.text?.text) ?? '',
    });
    focusAfterRender(this.injector, this.host, 'textarea');
  }

  protected type(text: string): void {
    this.changed.set(true);
    this.draft.update((f) => (f ? { ...f, text, key: crypto.randomUUID() } : f));
  }

  protected async send(): Promise<void> {
    const f = this.draft();
    if (!f || this.busy()) return;
    this.clear();
    this.busy.set(true);
    const now = this.data()?.text;
    const reported = !!now?.unreadable || f.text.trim() !== (now?.text ?? '');
    try {
      const { key: idempotencyKey, studentId, rowVersion, reportVersion = 0n, text } = f;
      await this.api.report({ idempotencyKey, studentId, rowVersion, reportVersion, text });
      if (f.studentId !== this.studentId()) return;
      this.drop();
      this.saved.set(this.i18n.t(reported ? 'health.important.sent' : 'health.important.unchanged'));
      await this.load();
    } catch (error) {
      if (f.studentId !== this.studentId()) return;
      console.warn('the change was not reported', error);
      this.stale.set(refusedWith(error, GrpcStatus.ABORTED));
      this.problem.set(this.i18n.t(this.stale() ? 'health.stale' : 'health.saveFailed'));
      // What the other parent reported, or the school wrote, stands above the words she typed.
      if (this.stale()) await this.load();
    } finally {
      if (f.studentId === this.studentId()) this.busy.set(false);
    }
  }

  protected async reload(): Promise<void> {
    const id = this.studentId();
    void this.load();
    await this.settled();
    if (id === this.studentId() && !this.failed()) this.edit();
  }

  protected async agree(event: Event): Promise<void> {
    const [id, box] = [this.studentId(), event.target as HTMLInputElement];
    const on = box.checked;
    this.ticked.set(on);
    this.notAgreed.set(false);
    try {
      await this.api.agree(crypto.randomUUID(), id, on);
    } catch (error) {
      console.warn('the consent was not kept', error);
      if (id === this.studentId()) this.notAgreed.set(true);
    }
    if (id !== this.studentId()) return;
    void this.load();
    await this.settled();
    if (id !== this.studentId()) return;
    this.ticked.set(null);
    // The browser ticked the box itself: an answer that comes before the page is drawn again would leave it so.
    box.checked = this.agreed();
  }
}
