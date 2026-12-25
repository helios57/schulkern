import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import {
  GetInvitationsResponse,
  InvitationGroup,
  InvitationWave,
  WaitingPerson,
} from '../../../gen/schulkern/core/v1/people';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { Button } from '../../ui/button';
import { Card } from '../../ui/card';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { PeopleTabs } from '../lists/people-tabs';
import { I18n, I18nKey } from '../i18n/i18n';
import { LANGUAGES, languageKey, zurichDateTime } from './labels';
import { PeopleApi } from './people.api';

/** The groups of the page, in its order. */
const GROUPS: readonly { group: InvitationGroup; key: I18nKey; param: string }[] = [
  { group: InvitationGroup.INVITATION_GROUP_STUDENTS, key: 'people.invitations.group.students', param: 'students' },
  { group: InvitationGroup.INVITATION_GROUP_GUARDIANS, key: 'people.invitations.group.guardians', param: 'guardians' },
  { group: InvitationGroup.INVITATION_GROUP_TEACHERS, key: 'people.invitations.group.teachers', param: 'teachers' },
  { group: InvitationGroup.INVITATION_GROUP_STAFF, key: 'people.invitations.group.staff', param: 'staff' },
];

/** The tab of the people list that holds a group's people. */
const LIST_KIND: Readonly<Record<number, string>> = {
  [InvitationGroup.INVITATION_GROUP_STUDENTS]: 'students',
  [InvitationGroup.INVITATION_GROUP_GUARDIANS]: 'guardians',
  [InvitationGroup.INVITATION_GROUP_TEACHERS]: 'staff',
  [InvitationGroup.INVITATION_GROUP_STAFF]: 'staff',
};

/**
 * The invitation waves (board Invitations, slice 1A.7, UJ-17.S14, S15, S16, E11): the office ticks
 * groups of people who wait, reads the recipients and the email in each of their languages and sends
 * the next wave; the sent waves show what became of their invitations, and their open invitations
 * can be sent again. A student whose address another account uses is listed without an address of
 * her own and gets none. The page follows the people live.
 */
@Component({
  selector: 'sk-invitations-page',
  imports: [Button, Card, Chip, Icon, PeopleSearch, PeopleTabs, RouterLink],
  templateUrl: './invitations.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class InvitationsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PeopleApi);
  /** It narrows what is shown of the recipients, never who gets an invitation. */
  protected readonly search = new ListSearch();

  protected readonly data = signal<GetInvitationsResponse | null>(null);
  protected readonly failed = signal(false);
  /** The ticked groups. */
  protected readonly on = signal<ReadonlySet<InvitationGroup>>(new Set());
  /** The language of the preview the office chose; the first one present otherwise. */
  protected readonly lang = signal('');
  protected readonly sending = signal(false);
  /** The wave a command is running for ("" for none). */
  protected readonly resending = signal('');
  protected readonly actionFailed = signal(false);
  /** The toast after a wave left: its number and how many invitations left. */
  protected readonly sent = signal<{ wave: number; count: number } | null>(null);

  protected readonly groups = computed(() => {
    const waiting = this.data()?.waiting ?? [];
    return GROUPS.map((g) => {
      const mine = waiting.filter((w) => w.group === g.group);
      return {
        ...g,
        pending: mine.filter((w) => !w.noOwnAddress).length,
        noOwnAddress: mine.filter((w) => w.noOwnAddress),
      };
    });
  });
  /** Everyone who can be invited now. */
  private readonly invitable = computed(() => (this.data()?.waiting ?? []).filter((w) => !w.noOwnAddress));
  protected readonly recipients = computed(() => this.invitable().filter((w) => this.on().has(w.group)));
  protected readonly shown = computed(() =>
    this.search.find(this.recipients(), (p) => [p.name, p.email, this.groupName(p.group)]),
  );
  /** The languages of the recipients, in the order of the language list. */
  protected readonly languages = computed(() =>
    LANGUAGES.filter((l) => this.recipients().some((r) => r.locale === l.locale)).map((l) => ({
      locale: l.locale,
      name: this.i18n.t(l.key),
      count: this.recipients().filter((r) => r.locale === l.locale).length,
    })),
  );
  protected readonly previewLocale = computed(() => {
    const present = this.languages();
    return present.some((l) => l.locale === this.lang()) ? this.lang() : (present[0]?.locale ?? '');
  });
  protected readonly preview = computed(() => this.data()?.previews.find((p) => p.locale === this.previewLocale()));
  protected readonly allDone = computed(() => this.data() !== null && this.invitable().length === 0);
  protected readonly pickFirst = computed(() => this.invitable().length > 0 && this.recipients().length === 0);

  constructor() {
    let latest = 0;
    effect(() => {
      this.api.changes();
      const call = ++latest;
      untracked(() =>
        this.api.invitations().then(
          (answer) => {
            if (call !== latest) return;
            this.data.set(answer);
            this.failed.set(false);
          },
          (error: unknown) => {
            console.warn('the invitations did not load', error);
            if (call === latest) this.failed.set(true);
          },
        ),
      );
    });
  }

  protected toggle(group: InvitationGroup): void {
    const next = new Set(this.on());
    if (next.has(group)) next.delete(group);
    else next.add(group);
    this.on.set(next);
    this.sent.set(null);
  }

  protected groupName(group: InvitationGroup): string {
    const g = GROUPS.find((x) => x.group === group);
    return g ? this.i18n.t(g.key) : '';
  }

  protected languageName(person: WaitingPerson): string {
    return this.i18n.t(languageKey(person.locale));
  }

  /** Welle n senden: the recipients the preview shows get their invitation, as the next wave. */
  protected async send(): Promise<void> {
    const ids = this.recipients().map((r) => r.id);
    if (this.sending() || ids.length === 0) return;
    this.sending.set(true);
    this.actionFailed.set(false);
    try {
      const answer = await this.api.invite(ids);
      this.on.set(new Set());
      this.sent.set({ wave: answer.wave, count: answer.sent });
    } catch (error) {
      console.warn('the wave was not sent', error);
      this.actionFailed.set(true);
    } finally {
      this.sending.set(false);
    }
  }

  /** Erneut senden: the open invitations of a wave get a new link; the page follows live. */
  protected async resend(wave: InvitationWave): Promise<void> {
    if (this.resending()) return;
    this.resending.set(wave.id);
    this.actionFailed.set(false);
    try {
      await this.api.resend({ waveId: wave.id });
    } catch (error) {
      console.warn('the wave was not sent again', error);
      this.actionFailed.set(true);
    } finally {
      this.resending.set('');
    }
  }

  protected waveGroups(wave: InvitationWave): string {
    return wave.groups.map((g) => this.groupName(g)).join(', ');
  }

  protected when(wave: InvitationWave): string {
    return zurichDateTime(wave.sentAt);
  }

  protected percent(wave: InvitationWave): number {
    return wave.sent > 0 ? Math.round((100 * wave.accepted) / wave.sent) : 0;
  }

  /** Adressen prüfen: the people list filtered by E-Mail unzustellbar, on the tab of the wave's people. */
  protected checkKind(wave: InvitationWave): string {
    const group = wave.groups.includes(InvitationGroup.INVITATION_GROUP_GUARDIANS)
      ? InvitationGroup.INVITATION_GROUP_GUARDIANS
      : wave.groups[0];
    return LIST_KIND[group ?? InvitationGroup.INVITATION_GROUP_GUARDIANS] ?? 'guardians';
  }
}
