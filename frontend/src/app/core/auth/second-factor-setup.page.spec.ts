import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, provideRouter } from '@angular/router';
import { NavigationNote } from '../navigation-note';
import { TooLate } from '../page-owner';
import { AuthService } from './auth.service';
import { Passkeys } from './passkeys';
import { SecondFactorSetupPage } from './second-factor-setup.page';
import { SignIn } from './sign-in';
import { StepUp, StepUpCancelled } from './step-up';

// REQ-TECH-SEC-010, REQ-TECH-SYS-004: the page leaves when its step-up ends without a second factor, and says why when the prompt did not come.
describe('the set-up of the second factor', () => {
  it.each([true, false])('goes back when the prompt ended; it did not come: %s', async (missing) => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'account', children: [] }]),
        { provide: ActivatedRoute, useValue: { snapshot: { data: { done: '/account' } } } },
        { provide: AuthService, useValue: {} },
        { provide: Passkeys, useValue: { supported: false } },
        { provide: SignIn, useValue: {} },
        {
          provide: StepUp,
          useFactory: () => ({
            run: async () => {
              if (missing) TestBed.inject(NavigationNote).partFailed(new TooLate());
              throw new StepUpCancelled();
            },
          }),
        },
      ],
    });
    const fixture = TestBed.createComponent(SecondFactorSetupPage);
    fixture.detectChanges();
    const router = TestBed.inject(Router);
    await vi.waitUntil(() => router.url === '/account' && !router.currentNavigation());
    expect(TestBed.inject(NavigationNote).note()?.why).toBe(missing ? 'offline' : undefined);
  });
});
