import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { SingleFlight } from '../rpc/single-flight';
import type { DateKind } from '../../../gen/schulkern/core/v1/dates';
import { BackLink } from '../back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { checked, value } from '../people/labels';
import { SaveNote } from '../settings/save-note';
import { StaleSave } from '../settings/stale';
import { DatesApi } from './dates.api';

/** *Terminarten* (board DateKinds; REQ-CUST-COMM-020; UJ-17.S142): the school's own list, each with what it is for. */
@Component({
  selector: 'sk-date-kinds-page',
  imports: [BackLink, Button, Chip, Field, Icon, Input, RouterLink, SaveNote],
  template: `
    <header class="sk-pagehead">
      <div class="sk-vstack sk-vstack--tight">
        <a
          sk-back
          skButton
          variant="ghost"
          [type]="null"
          class="sk-btn--flush sk-self-start"
          routerLink="/dates"
          data-e2e="kinds.back"
          >{{ i18n.t('dates.title') }}</a
        >
        <h1 class="sk-h1 sk-m0">{{ i18n.t('dates.kinds.title') }}</h1>
        <p class="sk-sm sk-muted sk-m0 sk-dt-lead">{{ i18n.t('dates.kinds.lead') }}</p>
      </div>
      @if (kinds() && !draft()) {
        <button skButton variant="primary" (click)="add()" data-e2e="kinds.add">
          <sk-icon name="plus" />{{ i18n.t('dates.kinds.add') }}
        </button>
      }
    </header>
    @if (failed()) {
      <p class="sk-error" role="alert" data-e2e="kinds.failed">{{ i18n.t('dates.failed') }}</p>
    }
    @if (draft(); as d) {
      <form
        class="sk-card sk-form sk-dt-narrow"
        novalidate
        (submit)="$event.preventDefault(); save()"
        data-e2e="kinds.form"
      >
        <h2 class="sk-h2 sk-m0">{{ i18n.t(d.id ? 'dates.kinds.edit' : 'dates.kinds.add') }}</h2>
        <sk-field
          [label]="i18n.t('dates.kinds.name')"
          [error]="tried() && !d.name.trim() ? i18n.t('dates.error.name') : undefined"
        >
          <input
            skInput
            type="text"
            autocomplete="off"
            maxlength="60"
            [value]="d.name"
            (input)="set({ name: value($event) })"
            data-e2e="kinds.name"
          />
        </sk-field>
        <sk-field [label]="i18n.t('dates.kinds.description')">
          <textarea
            skInput
            rows="2"
            maxlength="300"
            [value]="d.description"
            (input)="set({ description: value($event) })"
            data-e2e="kinds.description"
          ></textarea>
        </sk-field>
        @if (!d.id) {
          <label class="sk-check"
            ><input
              type="checkbox"
              [checked]="d.dayOff"
              (change)="set({ dayOff: checked($event) })"
              data-e2e="kinds.dayOff"
            />{{ i18n.t('dates.kinds.dayOff') }}</label
          >
        }
        <div class="sk-actions">
          <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="kinds.save">
            {{ i18n.t('dates.save') }}
          </button>
          <button skButton type="button" (click)="draft.set(null)" data-e2e="kinds.cancel">
            {{ i18n.t('dates.cancel') }}
          </button>
        </div>
      </form>
    }
    <sk-save-note
      class="sk-dt-narrow"
      okId="kinds.saved"
      badId="kinds.notSaved"
      [saved]="saved()"
      [failed]="notSaved()"
      [stale]="stale.is()"
      (reload)="reload()"
    />
    @if (!draft()) {
      <ul class="sk-dt-list sk-dt-narrow">
        @for (k of kinds() ?? []; track k.id) {
          <li class="sk-card sk-dt-kind" data-e2e="kind">
            <div class="sk-grow sk-min0 sk-vstack sk-vstack--tight">
              <h2 class="sk-dt-title" data-e2e="kind.name">{{ k.name }}</h2>
              @if (k.description) {
                <p class="sk-sm sk-muted sk-m0">{{ k.description }}</p>
              }
              @if (k.dayOff) {
                <span skChip class="sk-self-start" data-e2e="kind.dayOff">{{ i18n.t('dates.dayOff') }}</span>
              }
            </div>
            <div class="sk-dt-actions">
              <button skButton variant="ghost" (click)="open(k)" data-e2e="kind.edit">
                <sk-icon name="edit" />{{ i18n.t('dates.edit') }}<span class="sk-vh">: {{ k.name }}</span>
              </button>
              <button skButton variant="ghost" [disabled]="busy()" (click)="remove(k)" data-e2e="kind.remove">
                <sk-icon name="trash" />{{ i18n.t('dates.remove') }}<span class="sk-vh">: {{ k.name }}</span>
              </button>
            </div>
          </li>
        }
      </ul>
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DateKindsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DatesApi);
  protected readonly value = value;
  protected readonly checked = checked;

  private readonly all = signal<readonly DateKind[] | null>(null);
  protected readonly kinds = computed(() => this.all()?.filter((k) => !k.retired));
  protected readonly failed = signal(false);
  protected readonly draft = signal<DateKind | null>(null);
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  private readonly problem = signal('');
  protected readonly stale = new StaleSave();
  protected readonly notSaved = computed(() => {
    const stale = this.stale.text();
    return stale ? this.i18n.t(stale) : this.problem();
  });

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load().catch(() => this.failed.set(true)));
    });
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.read());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async read(): Promise<void> {
    this.all.set((await this.api.list('')).kinds);
    this.failed.set(false);
  }

  protected add(): void {
    this.open({ id: '', rowVersion: 0n, name: '', description: '', dayOff: false, retired: false });
  }

  protected open(k: DateKind): void {
    this.quiet();
    this.tried.set(false);
    this.draft.set(k);
  }

  private quiet(): void {
    this.saved.set('');
    this.problem.set('');
    this.stale.clear();
  }

  protected set(change: Partial<DateKind>): void {
    this.draft.update((d) => d && { ...d, ...change });
  }

  protected save(): Promise<void> {
    const d = this.draft()!;
    this.tried.set(true);
    if (!d.name.trim()) return Promise.resolve();
    return this.act(async () => {
      await this.api.saveKind(d);
      this.draft.set(null);
      this.saved.set(this.i18n.t('dates.savedOne', { title: d.name.trim() }));
    });
  }

  protected remove(k: DateKind): Promise<void> {
    return this.act(async () => {
      const kept = await this.api.removeKind(k.id);
      const key = kept === 0 ? 'dates.kinds.removed' : kept === 1 ? 'dates.kinds.kept.one' : 'dates.kinds.kept.many';
      this.saved.set(this.i18n.t(key, { name: k.name, n: kept }));
    });
  }

  private async act(run: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.quiet();
    try {
      await run();
      await this.load();
    } catch (error) {
      console.warn('the kinds were not changed', error);
      if (this.stale.refused(error)) return;
      const code = error instanceof GrpcError ? error.code : undefined;
      this.problem.set(
        this.i18n.t(
          code === GrpcStatus.ALREADY_EXISTS
            ? 'dates.kinds.taken'
            : code === GrpcStatus.FAILED_PRECONDITION
              ? 'dates.kinds.last'
              : 'dates.failed',
        ),
      );
    } finally {
      this.busy.set(false);
    }
  }

  protected async reload(): Promise<void> {
    await this.stale.reload(() => this.load());
    if (this.stale.is()) return;
    this.draft.set(this.kinds()?.find((k) => k.id === this.draft()?.id) ?? null);
  }
}
