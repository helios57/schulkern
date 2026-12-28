import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { GrpcStatus } from 'nggorpc';
import {
  YearReportBlock,
  YearReportResponsible,
  YearReportTemplate,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { checked } from '../../core/people/labels';
import { LastChoice } from '../../core/rpc/last-choice';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { SavedChoice } from '../../ui/saved-choice';
import type { Held } from './held';
import { liveBlocks, liveSections } from './labels';
import { LearningApi, refusalOf } from './learning.api';
import { PairsCard } from './pairs-card';
import { PeoplePick, Pick } from './people-pick';

interface Team {
  teachers: boolean;
  care: boolean;
  userIds: string[];
}

/**
 * *Personen* of a template (board YearReportTemplate; slice 6B.2; UJ-02.S80): the team that may write in every report, with the proposal of
 * the class teachers and coaches of its children, and the people named for single fields.
 */
@Component({
  selector: 'sk-yr-people',
  imports: [Button, Icon, PairsCard, PeoplePick, SavedChoice],
  template: `
    @let t = template();
    <div class="sk-cols">
      <section class="sk-card sk-vstack sk-yr-half" aria-labelledby="yt-t-team" data-e2e="yr.team">
        <h2 class="sk-h3 sk-m0" id="yt-t-team">{{ i18n.t('learning.team.title') }}</h2>
        @if (error(); as e) {
          <p class="sk-error sk-m0" role="alert" data-e2e="yr.team.error">
            <sk-icon name="alert" />{{ i18n.t(e === 'stale' ? 'learning.failed.stale' : 'learning.failed.save') }}
          </p>
        }
        <fieldset class="sk-yr-set">
          <legend class="sk-label">{{ i18n.t('learning.team.groups') }}</legend>
          <label class="sk-check">
            <input
              type="checkbox"
              [skSaved]="t.teamTeachers"
              #teachers="skSaved"
              (change)="teachers.until(group($event, 'teachers'))"
              data-e2e="yr.team.teachers"
            /><span>{{ i18n.t('learning.team.teachers') }}</span>
          </label>
          <label class="sk-check">
            <input
              type="checkbox"
              [skSaved]="t.teamCare"
              #care="skSaved"
              (change)="care.until(group($event, 'care'))"
              data-e2e="yr.team.care"
            /><span>{{ i18n.t('learning.team.care') }}</span>
          </label>
          <span class="sk-help">{{ i18n.t('learning.team.help') }}</span>
        </fieldset>
        <sk-yr-people-pick
          [templateId]="t.templateId"
          [people]="t.team"
          [name]="i18n.t('learning.team.name')"
          (picked)="save(teamOf($event))"
        />
        <div>
          <button skButton (click)="propose()" data-e2e="yr.team.propose">{{ i18n.t('learning.team.propose') }}</button>
        </div>
        <div class="sk-xs sk-muted" role="status" data-e2e="yr.team.status">{{ status() }}</div>
      </section>
      <section class="sk-card sk-vstack sk-yr-half" aria-labelledby="yt-t-named" data-e2e="yr.named">
        <h2 class="sk-h3 sk-m0" id="yt-t-named">{{ i18n.t('learning.named.title') }}</h2>
        @for (b of named(); track b.blockId) {
          <div class="sk-vstack sk-vstack--tight" data-e2e="yr.named.block">
            <h3 class="sk-sm sk-strong sk-m0">{{ b.name }}</h3>
            <sk-yr-people-pick
              [templateId]="t.templateId"
              [people]="b.people"
              [name]="b.name"
              (picked)="nameFor(b, $event)"
            />
          </div>
        } @empty {
          <p class="sk-sm sk-muted sk-m0">{{ i18n.t('learning.named.none') }}</p>
        }
      </section>
      <sk-yr-pairs class="sk-yr-half" [held]="held()" [template]="t" />
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PeoplePanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);

  /** The template the page holds: each change builds on the last one. */
  readonly held = input.required<Held<YearReportTemplate>>();
  readonly template = input.required<YearReportTemplate>();

  protected readonly error = signal<'' | 'save' | 'stale'>('');
  protected readonly status = signal('');
  protected readonly named = computed(() =>
    liveSections(this.template())
      .flatMap(liveBlocks)
      .filter((b) => b.responsible === YearReportResponsible.YEAR_REPORT_RESPONSIBLE_PEOPLE),
  );

  /** Adds or takes out one person of the team as it is when the change is saved: two quick choices are both kept. */
  protected teamOf(change: Pick) {
    return (t: YearReportTemplate) => ({
      userIds: change(t.team.map((p) => p.userId)),
    });
  }

  protected group(event: Event, which: 'teachers' | 'care'): Promise<unknown> {
    const on = checked(event);
    return this.save(() => ({ [which]: on }), which);
  }

  /** Saves the team with what changes; the rest stays as it is. */
  protected save(change: (t: YearReportTemplate) => Partial<Team>, control?: string): Promise<boolean> {
    return this.act(control, (t) =>
      this.api.saveTeam({
        templateId: t.templateId,
        rowVersion: t.rowVersion,
        teachers: t.teamTeachers,
        care: t.teamCare,
        userIds: t.team.map((p) => p.userId),
        ...change(t),
      }),
    );
  }

  /** Adds the proposed people; nobody is taken out. */
  protected async propose(): Promise<void> {
    let added = 0;
    const done = await this.act(undefined, async (t) => {
      const have = t.team.map((p) => p.userId);
      const more = (await this.api.people(t.templateId)).proposedUserIds.filter((id) => !have.includes(id));
      added = more.length;
      if (added === 0) return;
      await this.api.saveTeam({
        templateId: t.templateId,
        rowVersion: t.rowVersion,
        teachers: t.teamTeachers,
        care: t.teamCare,
        userIds: [...have, ...more],
      });
    });
    if (done && added === 0) this.status.set(this.i18n.t('learning.team.complete'));
  }

  protected nameFor(b: YearReportBlock, change: Pick): void {
    void this.act(undefined, (t) => {
      const now = liveSections(t)
        .flatMap((s) => s.blocks)
        .find((x) => x.blockId === b.blockId)!;
      const userIds = change(now.people.map((p) => p.userId));
      return this.api.saveBlock({ blockId: b.blockId, rowVersion: now.rowVersion, people: { userIds } });
    });
  }

  private readonly choices = new LastChoice();

  private async act(control: string | undefined, what: (t: YearReportTemplate) => Promise<unknown>): Promise<boolean> {
    this.error.set('');
    this.status.set('');
    const saved = await this.choices.save(
      control,
      () => this.held().act(what),
      (error) => this.error.set(refusalOf(error).code === GrpcStatus.ABORTED ? 'stale' : 'save'),
    );
    if (saved) this.status.set(this.i18n.t('learning.saved'));
    return saved;
  }
}
