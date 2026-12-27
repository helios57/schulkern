import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import { PrintButton } from './print-button';

const FILE = ExportFile.fromPartial({
  fileName: 'epochenplan-epoche-2.pdf',
  contentType: 'application/pdf',
  data: new Uint8Array([1]),
});

@Component({
  imports: [PrintButton],
  template: `<sk-print-button label="Epochenplan als PDF" failure="Es ging nicht." e2e="week.pdf" [make]="make()" />`,
})
class Host {
  readonly make = signal<() => Promise<ExportFile>>(() => Promise.resolve(FILE));
}

describe('PrintButton (slice 2E.5)', () => {
  const saved: string[] = [];
  beforeEach(() => {
    saved.length = 0;
    URL.createObjectURL = () => 'blob:x';
    URL.revokeObjectURL = () => undefined;
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      saved.push(this.download);
    });
  });
  // The files of one worker share the page: a click that stays silent would hold up the next one.
  afterEach(() => vi.restoreAllMocks());

  it('saves the file the server made under its name', async () => {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    const button = (fixture.nativeElement as HTMLElement).querySelector<HTMLButtonElement>('[data-e2e="week.pdf"]')!;
    expect(button.textContent).toContain('Epochenplan als PDF');
    button.click();
    await fixture.whenStable();
    expect(saved).toEqual(['epochenplan-epoche-2.pdf']);
    expect((fixture.nativeElement as HTMLElement).querySelector('[role="alert"]')).toBeNull();
  });

  it('says so when the server could not make it, and is ready again', async () => {
    const fixture = TestBed.createComponent(Host);
    fixture.componentInstance.make.set(() => Promise.reject(new Error('no')));
    fixture.detectChanges();
    const root = fixture.nativeElement as HTMLElement;
    root.querySelector<HTMLButtonElement>('[data-e2e="week.pdf"]')!.click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(root.querySelector('[data-e2e="week.pdf.failed"]')?.textContent).toContain('Es ging nicht.');
    expect(saved).toEqual([]);
    expect(root.querySelector<HTMLButtonElement>('[data-e2e="week.pdf"]')!.disabled).toBe(false);
  });
});
