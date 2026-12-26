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
import {
  GetPermissionSettingsResponse,
  PermissionLevel,
  PermissionTopic,
} from '../../../gen/schulkern/core/v1/permissions';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { refused } from '../family-form/form.api';
import { focusAfterRender } from '../focus';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { value } from '../people/labels';
import { SaveNote } from '../settings/save-note';
import { PermissionsApi, choices } from './permissions.api';

/** A topic while it is changed. */
interface Draft {
  readonly topic: PermissionTopic;
  readonly key: string;
  readonly touched: boolean;
  /** Families have answered the text that changes: she says that they are asked again. */
  readonly again: boolean;
  /** She says that the no of the children counts no more where they do not answer any longer. */
  readonly dropNo: boolean;
}

/** What a refused save says, by the message of the server. */
const PROBLEMS: Readonly<Record<string, I18nKey>> = {
  name: 'permissions.settings.problem.name',
  description: 'permissions.settings.problem.description',
  options: 'permissions.settings.problem.options',
  child_no: 'permissions.settings.problem.childNo',
  in_use: 'permissions.settings.problem.inUse',
};

const MAX_OPTIONS = 6;

/**
 * *Einwilligungen* in the school settings (boards PermissionSettings, PermissionSettingsPhone; slice 9B.20; REQ-CUST-GOV-083; UJ-17.S194, E193): what the school asks, on
 * which level, whether the child answers too, and whether a withdrawal holds at once.
 */
@Component({
  selector: 'sk-permission-settings',
  imports: [BackLink, Button, Chip, Field, Icon, Input, LeaveQuestion, RouterLink, SaveNote],
  providers: [Leave],
  templateUrl: './permission-settings.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PermissionSettingsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PermissionsApi);
  private readonly leave = inject(Leave);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly value = value;
  protected readonly max = MAX_OPTIONS;

  protected readonly data = signal<GetPermissionSettingsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly draft = signal<Draft | undefined>(undefined);
  protected readonly removing = signal('');
  protected readonly busy = signal(false);
  protected readonly problem = signal('');
  protected readonly done = signal('');
  protected readonly stale = signal(false);
  protected readonly askAgain = signal(false);
  protected readonly ruleSaved = signal('');
  protected readonly ruleProblem = signal('');
  private latest = 0;

  protected readonly topics = computed(() =>
    (this.data()?.topics ?? []).map((topic) => {
      const asked = topic.levels.filter((l) => l.asked);
      return {
        topic,
        answers: choices(this.i18n, topic).join(' / '),
        levels: !topic.offered
          ? this.i18n.t('permissions.settings.off')
          : asked.length === 0
            ? this.i18n.t('permissions.settings.nowhere')
            : asked
                .map((l) => (l.childAnswers ? this.i18n.t('permissions.settings.with', { level: l.name }) : l.name))
                .join(', '),
      };
    }),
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

  private async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const data = await this.api.settings();
      if (mine !== this.latest) return;
      this.data.set(data);
      this.failed.set(false);
    } catch (error) {
      console.warn('the settings of the permissions did not load', error);
      if (mine === this.latest) this.failed.set(true);
    }
  }

  private say(): void {
    this.problem.set('');
    this.done.set('');
    this.stale.set(false);
    this.askAgain.set(false);
    this.ruleSaved.set('');
    this.ruleProblem.set('');
  }

  protected edit(topic?: PermissionTopic): void {
    this.say();
    this.removing.set('');
    const levels = (this.data()?.topics[0]?.levels ?? []).map((l) => ({
      ...l,
      asked: true,
      childAnswers: false,
      childOpen: 0,
      childNo: 0,
    }));
    this.draft.set({
      topic: topic ?? PermissionTopic.fromPartial({ offered: true, options: ['', ''], levels }),
      key: crypto.randomUUID(),
      touched: false,
      again: false,
      dropNo: false,
    });
    focusAfterRender(this.injector, this.host, '[data-e2e="permissionSettings.form"] input');
  }

  protected type(change: Partial<PermissionTopic>): void {
    this.draft.update((d) => d && { ...d, topic: { ...d.topic, ...change }, touched: true, key: crypto.randomUUID() });
  }

  protected setAgain(again: boolean): void {
    this.draft.update((d) => d && { ...d, again, key: crypto.randomUUID() });
  }

  protected setDropNo(dropNo: boolean): void {
    this.draft.update((d) => d && { ...d, dropNo, key: crypto.randomUUID() });
  }

  /** How many children have said no on a level where only their parents answer from now on. */
  protected falls(level: PermissionLevel): number {
    return level.asked && !level.childAnswers ? level.childNo : 0;
  }

  protected setOption(at: number, text: string): void {
    this.type({ options: this.draft()!.topic.options.map((o, i) => (i === at ? text : o)) });
  }

  protected addOption(): void {
    this.type({ options: [...this.draft()!.topic.options, ''] });
  }

  protected withoutOption(at: number): void {
    this.type({ options: this.draft()!.topic.options.filter((_, i) => i !== at) });
  }

  protected setLevel(level: PermissionLevel, change: Partial<PermissionLevel>): void {
    this.type({
      levels: this.draft()!.topic.levels.map((l) => (l.levelId === level.levelId ? { ...l, ...change } : l)),
    });
  }

  protected close(): void {
    this.draft.set(undefined);
    this.say();
  }

  protected async save(): Promise<void> {
    const d = this.draft();
    if (!d || this.busy()) return;
    this.say();
    await this.send(async () => {
      await this.api.saveTopic(d.key, d.topic, d.again, d.dropNo && d.topic.levels.some((l) => this.falls(l) > 0));
      // What was typed while it was being saved stays.
      if (this.draft()?.key === d.key) this.draft.set(undefined);
      await this.load();
      this.done.set(this.i18n.t('permissions.settings.saved'));
    });
  }

  protected async remove(id: string): Promise<void> {
    if (this.busy()) return;
    this.say();
    await this.send(async () => {
      await this.api.removeTopic(crypto.randomUUID(), id);
      this.removing.set('');
      await this.load();
      this.done.set(this.i18n.t('permissions.settings.removed'));
    });
  }

  /** *Neuen Stand laden*: the form opens again on what somebody else saved. */
  protected async reload(): Promise<void> {
    const id = this.draft()?.topic.id;
    this.draft.set(undefined);
    await this.load();
    const now = this.data()?.topics.find((t) => t.id === id);
    if (now) this.edit(now);
    else this.say();
  }

  private async send(command: () => Promise<void>): Promise<void> {
    this.busy.set(true);
    try {
      await command();
    } catch (error) {
      console.warn('a topic was not saved', error);
      if (refused(error, GrpcStatus.FAILED_PRECONDITION, 'ask_again')) {
        this.askAgain.set(true);
        this.problem.set(this.i18n.t('permissions.settings.problem.again'));
      } else if (refused(error, GrpcStatus.ALREADY_EXISTS))
        this.problem.set(this.i18n.t('permissions.settings.problem.taken'));
      else if (refused(error, GrpcStatus.ABORTED) || refused(error, GrpcStatus.NOT_FOUND)) {
        this.stale.set(true);
        this.problem.set(this.i18n.t('permissions.settings.stale'));
      } else
        this.problem.set(
          this.i18n.t(PROBLEMS[error instanceof Error ? error.message : ''] ?? 'permissions.settings.failed'),
        );
    } finally {
      this.busy.set(false);
    }
  }

  /** Whether a withdrawal holds at once is saved with the click. */
  protected async setAtOnce(event: Event): Promise<void> {
    const box = event.target as HTMLInputElement;
    const data = this.data();
    if (!data || this.busy()) return;
    this.say();
    this.busy.set(true);
    try {
      await this.api.saveRules(crypto.randomUUID(), box.checked, data.rowVersion);
      this.ruleSaved.set(this.i18n.t('permissions.settings.saved'));
    } catch (error) {
      console.warn('the rule was not saved', error);
      this.ruleProblem.set(
        this.i18n.t(refused(error, GrpcStatus.ABORTED) ? 'permissions.settings.stale' : 'permissions.settings.failed'),
      );
    } finally {
      await this.load();
      box.checked = this.data()?.withdrawAtOnce ?? false;
      this.busy.set(false);
    }
  }
}
