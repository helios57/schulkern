import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { InvitationGroup, PersonWithoutAccount } from '../../../gen/schulkern/core/v1/people';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { Button } from '../../ui/button';
import { Card } from '../../ui/card';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { PeopleTabs } from '../lists/people-tabs';
import { I18n, I18nKey } from '../i18n/i18n';
import { value, zurichDay } from './labels';
import { PeopleApi } from './people.api';

/** The groups of the page, in its order. */
const GROUPS: readonly { group: InvitationGroup; key: I18nKey }[] = [
  { group: InvitationGroup.INVITATION_GROUP_STUDENTS, key: 'people.invitations.group.students' },
  { group: InvitationGroup.INVITATION_GROUP_GUARDIANS, key: 'people.invitations.group.guardians' },
  { group: InvitationGroup.INVITATION_GROUP_TEACHERS, key: 'people.invitations.group.teachers' },
  { group: InvitationGroup.INVITATION_GROUP_STAFF, key: 'people.invitations.group.staff' },
];

/** The two parts of the page: whoever has no invitation yet, and whoever has one and has not signed in. */
const PARTS: readonly { id: 'new' | 'open'; title: I18nKey; none: I18nKey; all: I18nKey; one: I18nKey }[] = [
  {
    id: 'new',
    title: 'people.invitations.new',
    none: 'people.invitations.new.none',
    all: 'people.invitations.new.all',
    one: 'people.invitations.new.one',
  },
  {
    id: 'open',
    title: 'people.invitations.open',
    none: 'people.invitations.open.none',
    all: 'people.invitations.open.all',
    one: 'people.invitations.open.one',
  },
];

/**
 * Who has no account yet (board Invitations, UJ-17.S14, S15, S16, E11): the office invites one person or everybody it has filtered, and sends an open
 * invitation again. A student whose address another account uses and an address the mail server refused get none; both lead to the person. The page follows the
 * people live.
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
  protected readonly value = value;
  protected readonly search = new ListSearch();

  protected readonly people = signal<readonly PersonWithoutAccount[] | null>(null);
  protected readonly failed = signal(false);
  /** The chosen group ("" for all of them). */
  protected readonly group = signal('');
  protected readonly busy = signal(false);
  protected readonly notSent = signal(false);
  /** The toast after the invitations left. */
  protected readonly sent = signal('');

  /** The groups somebody without an account belongs to. */
  protected readonly groups = computed(() =>
    GROUPS.map((g) => ({ ...g, n: (this.people() ?? []).filter((p) => p.group === g.group).length })).filter(
      (g) => g.n > 0,
    ),
  );
  /** The chosen group as long as somebody is in it: when the last one signs in, the page shows everybody again. */
  protected readonly chosen = computed(() =>
    this.groups().some((g) => `${g.group}` === this.group()) ? this.group() : '',
  );
  private readonly ofGroup = computed(() =>
    (this.people() ?? []).filter((p) => !this.chosen() || `${p.group}` === this.chosen()),
  );
  protected readonly of = computed(() => this.ofGroup().length);
  protected readonly shown = computed(() =>
    this.search.find(this.ofGroup(), (p) => [p.name, p.email, this.groupName(p.group)]),
  );
  protected readonly parts = computed(() =>
    PARTS.map((part) => {
      const people = this.shown().filter((p) => p.invited === (part.id === 'open'));
      return { ...part, people, ids: people.filter((p) => this.reachable(p)).map((p) => p.id) };
    }),
  );

  constructor() {
    let latest = 0;
    effect(() => {
      this.api.changes();
      const call = ++latest;
      untracked(() =>
        this.api.withoutAccount().then(
          (people) => {
            if (call !== latest) return;
            this.people.set(people);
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

  protected groupName(group: InvitationGroup): string {
    const g = GROUPS.find((x) => x.group === group);
    return g ? this.i18n.t(g.key) : '';
  }

  /** The button for a screen reader: whom it invites. */
  protected inviteWhom(label: I18nKey, p: PersonWithoutAccount): string {
    return `${this.i18n.t(label)}: ${p.name}`;
  }

  /** An invitation can reach her. */
  protected reachable(p: PersonWithoutAccount): boolean {
    return !p.noOwnAddress && !p.undeliverable;
  }

  protected when(p: PersonWithoutAccount): string {
    if (!p.invited) return '';
    if (!p.invitedAt) return this.i18n.t('people.invitations.onItsWay');
    return this.i18n.t('people.invitations.sentOn', { date: zurichDay(p.invitedAt) });
  }

  /** *Einladen* and *Nochmals senden*: each of them gets a new link, an earlier one stops working. */
  protected async invite(ids: readonly string[]): Promise<void> {
    if (this.busy() || ids.length === 0) return;
    this.busy.set(true);
    this.notSent.set(false);
    this.sent.set('');
    try {
      const { sent: n } = await this.api.invite(ids);
      this.sent.set(this.i18n.t(n === 1 ? 'people.invite.sent.one' : 'people.invite.sent.other', { n }));
    } catch (error) {
      console.warn('the invitations were not sent', error);
      this.notSent.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
