import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { Subject, of, throwError } from 'rxjs';
import { ThemeCorners, ThemeFont, ThemeScheme } from '../../../gen/schulkern/core/v1/theme';
import { EventStream } from '../rpc/events';
import { ThemePage } from './theme.page';

/** Two admins in the studio (UJ-11.E8): the second save never takes back the first without a word. */
describe('ThemePage', () => {
  it('keeps the choice and its version when somebody else saves', async () => {
    const state = (version: bigint, hue: number) => ({
      theme: {
        hue,
        chroma: 11,
        accentHue: 70,
        corners: ThemeCorners.THEME_CORNERS_SOFT,
        font: ThemeFont.THEME_FONT_INTER,
        defaultScheme: ThemeScheme.THEME_SCHEME_DEVICE,
      },
      hasLogo: false,
      version,
    });
    let stored = state(1n, 220);
    const saves: { expectedVersion: bigint; theme: { hue: number } }[] = [];
    const transport = {
      request: (_service: unknown, method: { name: string }, request: (typeof saves)[number]) => {
        if (method.name !== 'SetTheme') return of({ state: stored });
        saves.push(request);
        return throwError(() => new GrpcError(GrpcStatus.ABORTED, 'stale'));
      },
    };
    const changes = new Subject<{ rowVersion: bigint }>();
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } },
        { provide: EventStream, useValue: { of: () => changes, snapshots: new Subject() } },
      ],
    });
    const fixture = TestBed.createComponent(ThemePage);
    const host = fixture.nativeElement as HTMLElement;
    const find = (id: string) => host.querySelector<HTMLElement>(`[data-e2e="theme.${id}"]`);
    const settle = async () => {
      await fixture.whenStable();
      fixture.detectChanges();
    };
    await settle();
    find('preset.wald')!.click();
    await settle();

    stored = state(2n, 300);
    changes.next({ rowVersion: 2n });
    await settle();
    expect(find('stale')).not.toBeNull();
    expect(find('preset.wald')!.getAttribute('aria-pressed')).toBe('true');
    find('save')!.click();
    await settle();
    expect(saves.map((s) => [s.expectedVersion, s.theme.hue])).toEqual([[1n, 155]]);
    expect(find('stale')).not.toBeNull();

    // Only this click drops the choice; the next save goes out with the new version.
    find('loadNew')!.click();
    await settle();
    expect(find('stale')).toBeNull();
    expect(find('preset.wald')!.getAttribute('aria-pressed')).toBe('false');
    find('preset.wald')!.click();
    await settle();
    find('save')!.click();
    await settle();
    expect(saves[1]!.expectedVersion).toBe(2n);
  });
});
