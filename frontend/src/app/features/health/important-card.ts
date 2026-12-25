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
import type {
  GetImportantInfoResponse,
  SaveImportantInfoResponse,
} from '../../../gen/schulkern/health/v1/emergency_list';
import { StepUp, StepUpCancelled, needsStepUp } from '../../core/auth/step-up';
import { focusAfterRender } from '../../core/focus';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { cardTexts } from '../../core/lazy-card';
import { zurichDay } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { EmergencyListApi } from './emergency-list.api';
import { refusedWith } from './health';
import { ImportantDraft, ImportantField, ImportantShown, closedKey, locked } from './important-text';

/** What became of a save, and who really was told. */
function savedKey(a: SaveImportantInfoResponse): I18nKey {
  if (!a.changed) return 'health.important.same';
  if (a.guardiansTold) return a.coachTold ? 'health.important.saved' : 'health.important.saved.parents';
  return a.coachTold ? 'health.important.saved.coach' : 'health.important.saved.nobody';
}

/**
 * *Wichtige Infos* on a child's page for the coach and the office (board PersonDetail; slice 9B.16; UJ-06.S80, S81, E81): the text opens with the second
 * factor, is changed in place, and what a guardian reported is confirmed or not. Live; somebody else's save never touches what is typed.
 */
@Component({
  selector: 'sk-important-card',
  imports: [Button, Chip, Icon, ImportantField, ImportantShown, SaveNote],
  providers: [EmergencyListApi],
  template: `
    <section class="sk-card sk-vstack" aria-labelledby="im-title" data-e2e="important">
      <div class="sk-cluster">
        <h2 class="sk-h3 sk-hp-title sk-m0" id="im-title">{{ i18n.t('health.important.title') }}</h2>
        @if (waiting()) {
          <span skChip tone="accent" data-e2e="important.reported"
            ><sk-icon name="bell" />{{ i18n.t('health.important.reported') }}</span
          >
        }
      </div>
      @if (data(); as d) {
        @if (draft(); as f) {
          <form class="sk-form" novalidate (submit)="$event.preventDefault(); save()">
            <sk-important-field [text]="f.text" (textChange)="type($event)" [held]="busy()" />
            <div class="sk-actions sk-hp-end">
              <button skButton [disabled]="busy()" (click)="close()" data-e2e="important.cancel">
                {{ i18n.t('health.cancel') }}
              </button>
              <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="important.save">
                {{ i18n.t('health.save') }}
              </button>
            </div>
          </form>
        } @else {
          <sk-important-shown [text]="d.text" />
          @if (meta()) {
            <p class="sk-xs sk-muted sk-num sk-m0" data-e2e="important.meta">{{ meta() }}</p>
          }
          <p class="sk-xs sk-muted sk-m0" data-e2e="important.onList">
            {{ i18n.t(d.onList ? 'health.important.onList' : 'health.important.notOnList') }}
          </p>
          @if (d.canChange && !locked(d.text)) {
            <button skButton class="sk-self-start" (click)="edit()" data-e2e="important.edit">
              <sk-icon name="edit" />{{ i18n.t('health.edit') }}
            </button>
          }
        }
        @if (d.report; as r) {
          <div class="sk-sheet sk-vstack" role="group" aria-labelledby="im-report" data-e2e="important.report">
            <h3 class="sk-h3 sk-m0" id="im-report">{{ i18n.t('health.important.report') }}</h3>
            <p class="sk-xs sk-muted sk-num sk-m0" data-e2e="important.report.by">
              {{ i18n.t('health.important.reportBy', { name: r.reportedByName, date: day(r.reportedAt) }) }}
            </p>
            @if (r.text?.unreadable) {
              <p class="sk-error sk-m0" data-e2e="important.report.unreadable">{{ i18n.t(closedKey(r.text)) }}</p>
            } @else {
              <p class="sk-hp-text sk-wrap-anywhere sk-m0" data-e2e="important.report.text">
                {{ r.text?.text || i18n.t('health.important.removed') }}
              </p>
            }
            @if (d.canDecide && !locked(r.text)) {
              <div class="sk-actions">
                <button skButton [disabled]="busy()" (click)="decide(false)" data-e2e="important.decline">
                  {{ i18n.t('health.important.decline') }}
                </button>
                @if (!r.text?.unreadable && !locked(d.text)) {
                  <button
                    skButton
                    variant="primary"
                    [disabled]="busy()"
                    (click)="decide(true)"
                    data-e2e="important.confirm"
                  >
                    {{ i18n.t('health.important.confirm') }}
                  </button>
                }
              </div>
            }
          </div>
        }
      } @else {
        <p class="sk-sm sk-muted sk-m0">{{ i18n.t('health.important.what') }}</p>
        <button skButton class="sk-self-start" [disabled]="busy()" (click)="show()" data-e2e="important.show">
          <sk-icon name="lock" />{{ i18n.t('health.important.show') }}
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
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ImportantCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EmergencyListApi);
  private readonly stepUp = inject(StepUp);
  private readonly injector = inject(Injector);
  private readonly host: HTMLElement = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly day = zurichDay;
  protected readonly locked = locked;
  protected readonly closedKey = closedKey;
  readonly studentId = input.required<string>();
  /** A report waits for the office; the text itself is not open for that. */
  readonly reported = input(false);

  protected readonly data = signal<GetImportantInfoResponse | null>(null);
  /** The open card knows it from what it shows, the closed one from the summary of the page. */
  protected readonly waiting = computed(() => {
    const d = this.data();
    return d ? !!d.report : this.reported();
  });
  protected readonly draft = signal<ImportantDraft | null>(null);
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  protected readonly problem = signal('');
  protected readonly stale = signal(false);
  protected readonly meta = computed(() => {
    const d = this.data();
    if (!d?.changedAt) return '';
    const date = zurichDay(d.changedAt);
    return d.changedByName
      ? this.i18n.t('health.important.changedBy', { date, name: d.changedByName })
      : this.i18n.t('health.important.changed', { date });
  });
  /** Counts what was asked for: only the answer to the newest question is shown. */
  private latest = 0;

  constructor() {
    // The texts of a refused save.
    cardTexts(['settings', settingsDictionary]);
    effect(() => {
      this.studentId();
      untracked(() => {
        this.latest++;
        this.data.set(null);
        this.draft.set(null);
        this.busy.set(false);
        this.clear();
      });
    });
    effect(() => {
      const change = this.api.info();
      if (!change || (change.studentId && change.studentId !== untracked(this.studentId))) return;
      untracked(() => {
        if (this.data()) void this.follow();
      });
    });
  }

  private clear(): void {
    this.saved.set('');
    this.problem.set('');
    this.stale.set(false);
  }

  /** The newest load, also one that a live change started meanwhile. */
  private loading: Promise<boolean> = Promise.resolve(false);

  private follow(asked = false): Promise<boolean> {
    return (this.loading = this.read(asked));
  }

  /** Waits for the newest load, an own one may have been overtaken by one of a live change, and says whether the page shows what applies now. */
  private async settled(): Promise<boolean> {
    let last: Promise<boolean>;
    let there: boolean;
    do {
      last = this.loading;
      there = await last;
    } while (last !== this.loading);
    return there;
  }

  /**
   * Reads the text again after a change. When the second factor is too old by now, it asks for it only at her click; otherwise the card closes instead of
   * asking out of the blue. What is typed stays either way.
   */
  private async read(asked: boolean): Promise<boolean> {
    const [id, call] = [this.studentId(), ++this.latest];
    const load = () => this.api.important(id);
    try {
      const data = await (asked ? this.stepUp.run(load, 'health.important.stepup') : load());
      if (call === this.latest) this.data.set(data);
      return call === this.latest;
    } catch (error) {
      if (call !== this.latest || error instanceof StepUpCancelled) return false;
      if (needsStepUp(error) || refusedWith(error, GrpcStatus.PERMISSION_DENIED)) {
        if (!this.draft()) this.data.set(null);
        return false;
      }
      console.warn('the important information did not load', error);
      this.problem.set(this.i18n.t('health.failed'));
      return false;
    }
  }

  protected async show(): Promise<void> {
    if (this.busy()) return;
    const [id, call] = [this.studentId(), ++this.latest];
    this.clear();
    this.busy.set(true);
    try {
      const data = await this.stepUp.run(() => this.api.important(id), 'health.important.stepup');
      if (id === this.studentId() && call === this.latest) this.data.set(data);
      focusAfterRender(this.injector, this.host, '[data-e2e="important.edit"]');
    } catch (error) {
      if (id !== this.studentId() || error instanceof StepUpCancelled) return;
      console.warn('the important information did not open', error);
      this.problem.set(this.i18n.t('health.failed'));
    } finally {
      if (id === this.studentId()) this.busy.set(false);
    }
  }

  protected edit(): void {
    const d = this.data();
    if (!d || locked(d.text)) return;
    this.clear();
    this.draft.set({
      studentId: this.studentId(),
      rowVersion: d.rowVersion,
      key: crypto.randomUUID(),
      text: d.text?.text ?? '',
    });
    focusAfterRender(this.injector, this.host, 'textarea');
  }

  protected close(): void {
    this.draft.set(null);
    this.clear();
    focusAfterRender(this.injector, this.host, '[data-e2e="important.edit"]');
  }

  protected type(text: string): void {
    // Other content is another command.
    this.draft.update((f) => (f ? { ...f, text, key: crypto.randomUUID() } : f));
  }

  protected save(): Promise<void> {
    const f = this.draft();
    if (!f) return Promise.resolve();
    return this.run(
      () => this.api.save(f.key, f.studentId, f.rowVersion, f.text),
      (answer) => {
        this.draft.set(null);
        this.saved.set(this.i18n.t(savedKey(answer)));
      },
    );
  }

  protected decide(confirm: boolean): Promise<void> {
    const d = this.data();
    if (!d?.report) return Promise.resolve();
    const request = {
      idempotencyKey: crypto.randomUUID(),
      studentId: this.studentId(),
      rowVersion: d.rowVersion,
      reportVersion: d.report.rowVersion,
      confirm,
    };
    return this.run(
      () => this.api.decide(request),
      () => {
        this.saved.set(this.i18n.t(confirm ? 'health.important.confirmed' : 'health.important.declined'));
      },
    );
  }

  private async run<T>(command: () => Promise<T>, then: (answer: T) => void): Promise<void> {
    if (this.busy()) return;
    const id = this.studentId();
    this.clear();
    this.busy.set(true);
    try {
      const answer = await this.stepUp.run(command, 'health.important.stepup');
      if (id !== this.studentId()) return;
      then(answer);
      await this.follow();
    } catch (error) {
      if (id !== this.studentId() || error instanceof StepUpCancelled) return;
      console.warn('the important information was not saved', error);
      const stale = refusedWith(error, GrpcStatus.ABORTED);
      this.problem.set(this.i18n.t(stale ? 'health.stale' : 'health.saveFailed'));
      this.stale.set(stale);
    } finally {
      if (id === this.studentId()) this.busy.set(false);
    }
  }

  /** Somebody else saved meanwhile: an open form opens again on what applies now, at her click only. */
  protected async reload(): Promise<void> {
    const [id, open] = [this.studentId(), !!this.draft()];
    void this.follow(true);
    if (!(await this.settled()) || id !== this.studentId()) return;
    this.clear();
    if (!open) return;
    if (locked(this.data()?.text)) this.problem.set(this.i18n.t('health.important.unreadable'));
    else this.edit();
  }
}
