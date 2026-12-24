import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { provideNgGoRpc } from 'nggorpc';
import { MyChild } from '../../../gen/schulkern/core/v1/family';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { shellDictionary } from './shell.i18n';
import { familyDictionary } from '../family/family.i18n';
import { MyChildren } from './my-children';

const child = (classTeacherName: string): MyChild =>
  MyChild.fromPartial({
    studentId: '0198',
    firstName: 'Leo',
    lastName: 'Keller',
    className: '3./4. Klasse',
    classTeacherName,
    coachName: 'Lukas Meier',
    infoOnly: false,
    hasLogin: false,
    seesTimetable: true,
    custody: true,
  });

describe('MyChildren', () => {
  async function show(c: MyChild, features: string[] = []): Promise<HTMLElement> {
    TestBed.configureTestingModule({
      providers: [
        provideNgGoRpc(),
        provideRouter([]),
        { provide: SessionStore, useValue: { features: signal(features) } },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('shell', shellDictionary);
    await i18n.register('family', familyDictionary);
    const fixture = TestBed.createComponent(MyChildren);
    // The real client is never connected: the card reads only the signal that the answer of ListMyChildren fills.
    (fixture.componentInstance as unknown as { children: { set(v: readonly MyChild[]): void } }).children.set([c]);
    await fixture.whenStable();
    return fixture.nativeElement as HTMLElement;
  }

  // UJ-17.S88
  it('names no class teacher where the class has none', async () => {
    const el = await show(child(''));
    const text = el.textContent ?? '';
    expect(text).toContain('3./4. Klasse');
    expect(text).toContain('Lukas Meier');
    expect(text).not.toContain('Klassenlehrperson');
    expect(el.querySelector('[data-e2e="shell.child.classTeacher"]')).toBeNull();
  });

  // UJ-17.E72
  it('shows the class teacher once the class has one', async () => {
    const el = await show(child('Lukas Meier'));
    expect(el.querySelector('[data-e2e="shell.child.classTeacher"]')!.textContent).toContain('Lukas Meier');
    expect(el.textContent).toContain('Klassenlehrperson');
  });

  // UJ-02.S1; PROFILES §3, "View child schedule & calendar"
  it('leads to the timetable of a child only a guardian who may read it', async () => {
    const link = '[data-e2e="shell.child.halfDays"]';
    expect((await show(child(''), ['schedules'])).querySelector(link)).not.toBeNull();
    TestBed.resetTestingModule();
    expect((await show({ ...child(''), seesTimetable: false }, ['schedules'])).querySelector(link)).toBeNull();
    TestBed.resetTestingModule();
    expect((await show(child(''))).querySelector(link)).toBeNull();
  });

  // UJ-06.S1; PROFILES §3, "Emergency card": custody
  it('leads to Gesundheit und Notfall only a guardian with custody, while the feature is on', async () => {
    const link = '[data-e2e="shell.child.health"]';
    expect((await show(child(''), ['health'])).querySelector(link)).not.toBeNull();
    TestBed.resetTestingModule();
    expect((await show({ ...child(''), custody: false }, ['health'])).querySelector(link)).toBeNull();
    TestBed.resetTestingModule();
    expect((await show(child(''))).querySelector(link)).toBeNull();
  });
});
