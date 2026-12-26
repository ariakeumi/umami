import assert from 'node:assert/strict';
import test from 'node:test';

Object.defineProperty(globalThis, 'localStorage', { value: { timezone: 'America/New_York' } });
const { reportPeriod, serialReports } = await import('./dates.mjs');
const now = Date.parse('2025-12-01T01:00:00Z');
const first = '2025-01-02T02:00:00Z';

test('all time starts on the first local date and ends now', () => {
  const period = reportPeriod('all', first, now);
  assert.equal(period.start, Date.parse('2025-01-01T05:00:00Z'));
  assert.equal(period.end, now);
  assert.equal(period.today, '2025-11-30');
  assert.equal(reportPeriod('7', undefined, now).start, Date.parse('2025-11-24T05:00:00Z'));
});

test('empty site starts today', () => {
  assert.equal(reportPeriod('all', null, now).start, Date.parse('2025-11-30T05:00:00Z'));
});

test('custom dates include the entire last local day across clock changes', () => {
  for (const [date, hours] of [['2025-03-09', 23], ['2025-11-02', 25]]) {
    const p = reportPeriod({ from: date, to: date }, first, now);
    assert.equal(p.end - p.start + 1, hours * 3600000);
    assert.equal(p.hour, true);
  }
});

test('large reports run one at a time and stop on range change', async () => {
  const controller = new AbortController();
  const calls = [];
  let finish;
  const load = serialReports(route => {
    calls.push(route);
    return new Promise(resolve => { finish = resolve; });
  }, controller.signal);
  const stats = load('stats');
  const trend = load('pageviews');
  await Promise.resolve();
  assert.deepEqual(calls, ['stats']);
  controller.abort();
  finish();
  await stats;
  await assert.rejects(trend, { name: 'AbortError' });
  assert.deepEqual(calls, ['stats']);
});
