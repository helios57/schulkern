import { FeedbackRoute } from './feedback-route';

describe('FeedbackRoute', () => {
  it('holds the route a page declared and drops it when the page goes', () => {
    const route = new FeedbackRoute();
    expect(route.current()).toBeNull();
    route.set('/epochs/2/enrolments');
    expect(route.current()).toBe('/epochs/2/enrolments');
    route.set(null);
    expect(route.current()).toBeNull();
  });

  it('ignores a route that is not a path', () => {
    const route = new FeedbackRoute();
    route.set('/epochs/2/enrolments');
    route.set('epochs/2');
    expect(route.current()).toBeNull();
    route.set('https://example.ch/');
    expect(route.current()).toBeNull();
  });
});
