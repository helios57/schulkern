import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../i18n/i18n';
import { officeView } from '../people/office';
import { SessionStore } from '../rpc/session.store';
import { Button } from '../../ui/button';

/** The pages of *Personen* (design/AUTHORING §4): a teacher has the lists of the children, the care staff the
 * coach list, what is allowed, the lists the team puts together and, while the feature health is on, everybody of them the emergency list and the diagnoses, the office its own pages besides. */
@Component({
  selector: 'sk-people-tabs',
  imports: [Button, RouterLink, RouterLinkActive],
  template: `
    <nav class="sk-tabs" [attr.aria-label]="i18n.t('lists.tabs')">
      @for (t of tabs(); track t.id) {
        <a
          skButton
          variant="ghost"
          [type]="null"
          [routerLink]="t.link"
          routerLinkActive
          ariaCurrentWhenActive="page"
          [routerLinkActiveOptions]="{ exact: true }"
          [attr.data-e2e]="'people.tab.' + t.id"
          >{{ i18n.t(t.label) }}</a
        >
      }
    </nav>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PeopleTabs {
  protected readonly i18n = inject(I18n);
  private readonly session = inject(SessionStore);
  private readonly all = [
    { id: 'list', link: '/people', label: 'lists.tab.list', office: true },
    { id: 'phones', link: '/lists/phones', label: 'lists.tab.phones', office: false },
    { id: 'emergencyList', link: '/lists/emergency', label: 'lists.tab.emergencyList', office: false },
    { id: 'diagnoses', link: '/lists/diagnoses', label: 'lists.tab.diagnoses', office: false },
    { id: 'classList', link: '/lists/classes', label: 'lists.tab.classList', office: false },
    { id: 'coaches', link: '/lists/coaches', label: 'lists.tab.coaches', office: false },
    { id: 'allowed', link: '/lists/allowed', label: 'lists.tab.allowed', office: false },
    { id: 'own', link: '/lists/own', label: 'lists.tab.own', office: false },
    { id: 'classes', link: '/people/classes', label: 'lists.tab.classes', office: true },
    { id: 'staff', link: '/people/staff-plan', label: 'lists.tab.staff', office: true },
    { id: 'invitations', link: '/people/invitations', label: 'lists.tab.invitations', office: true },
    { id: 'restrictions', link: '/people/restrictions', label: 'lists.tab.restrictions', office: true },
    { id: 'forms', link: '/family-form/changes', label: 'lists.tab.forms', office: true },
    { id: 'documents', link: '/papers/list', label: 'lists.tab.documents', office: true },
    { id: 'letters', link: '/letters', label: 'lists.tab.letters', office: true },
    { id: 'calendars', link: '/people/calendars', label: 'lists.tab.calendars', office: true },
    { id: 'import', link: '/people/import', label: 'lists.tab.import', office: true },
  ] as const;
  protected readonly tabs = computed(() => {
    const view = this.session.view();
    const health = (id: string) => id === 'emergencyList' || id === 'diagnoses';
    const on = (feature: string) => this.session.features().includes(feature);
    // The calendars of other people hold their modules.
    const all = this.all.filter((t) => (!health(t.id) || on('health')) && (t.id !== 'calendars' || on('epochs')));
    if (view === Role.ROLE_CARE_STAFF)
      return all.filter((t) => ['coaches', 'allowed', 'own'].includes(t.id) || health(t.id));
    return all.filter((t) => !t.office || officeView(view));
  });
}
