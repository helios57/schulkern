import { afterEach, beforeEach, describe, expect, it, onTestFinished } from 'vitest';
import { loadStyles } from './styles';

const sheet = (rule: string) => `data:text/css,${encodeURIComponent(rule)}`;
const links = () => [...document.head.querySelectorAll<HTMLLinkElement>('link[data-test], link[href^="data:"]')];

describe('loadStyles', () => {
  let app: HTMLLinkElement;
  beforeEach(() => {
    // The place of app.css in index.html: the bundle "styles".
    app = document.createElement('link');
    app.rel = 'stylesheet';
    app.href = 'styles-TEST.css';
    app.dataset['test'] = '';
    document.head.prepend(app);
  });
  afterEach(() => links().forEach((link) => link.remove()));

  it('has applied the sheets when it resolves, in their order and before app.css', async () => {
    const first = sheet('.t1{z-index:1}.t2{z-index:1}');
    const second = sheet('.t2{z-index:2}');
    const probe = document.body.appendChild(document.createElement('i'));
    probe.className = 't2';
    await loadStyles(first, second);
    expect(getComputedStyle(probe).zIndex).toBe('2');
    expect(links().map((link) => link.getAttribute('href'))).toEqual([first, second, 'styles-TEST.css']);
    probe.remove();
  });

  it('links a sheet once, also for two pages that ask at the same time', async () => {
    const one = sheet('.t3{z-index:3}');
    await Promise.all([loadStyles(one), loadStyles(one)]);
    await loadStyles(one);
    expect(links().filter((link) => link.getAttribute('href') === one)).toHaveLength(1);
  });

  it('rejects when the sheet of the app is not there to come after it', async () => {
    // The test run links the real app.css as well.
    const linked = [...document.head.querySelectorAll('link[rel="stylesheet"][href^="styles"]')];
    linked.forEach((link) => link.remove());
    onTestFinished(() => document.head.append(...linked));
    const homeless = sheet('.t4{z-index:4}');
    await expect(loadStyles(homeless)).rejects.toThrow('No stylesheet of the app');
    expect(links()).toHaveLength(0);
  });

  it('rejects when a sheet does not load, and asks again the next time', async () => {
    const gone = 'http://127.0.0.1:1/gone.css';
    const found = () => document.head.querySelectorAll(`link[href="${gone}"]`).length;
    await expect(loadStyles(gone)).rejects.toThrow('did not load');
    expect(found()).toBe(0);
    const again = loadStyles(gone);
    expect(found()).toBe(1);
    await expect(again).rejects.toThrow('did not load');
  });
});
