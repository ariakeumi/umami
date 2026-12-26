export const zone = localStorage.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone;
const formatter = new Intl.DateTimeFormat('sv-SE', {
  timeZone: zone,
  dateStyle: 'short',
  timeStyle: 'medium',
});
export function wall(ms) {
  return Date.parse(formatter.format(ms).replace(' ', 'T') + 'Z');
}

function dateAt(ms) {
  return new Date(wall(ms)).toISOString().slice(0, 10);
}

const day = 86400000;
function midnight(date, offset = 0) {
  const target = Date.parse(date) + offset * day;
  let utc = target;
  for (let i = 0; i < 3; i++) utc += target - wall(utc);
  return utc;
}

export function reportPeriod(range, startDate, now = Date.now()) {
  const today = dateAt(now);
  const first = startDate ? dateAt(Math.min(now, Date.parse(startDate))) : today;
  const custom = typeof range === 'object';
  const from = custom && range.from >= first && range.from <= today ? range.from : first;
  const to = custom && range.to >= from && range.to <= today ? range.to : today;
  const end = to === today ? now : midnight(to, 1) - 1;
  let start = midnight(from);
  if (range === '24h') start = now - day;
  else if (!custom && range !== 'all') start = midnight(today, 1 - Number(range));
  const hour = range === '24h' || dateAt(start) === to;
  return { first, today, from, to, start: Math.max(0, start), end, hour };
}

export function serialReports(load, signal) {
  let pending = Promise.resolve();
  return route => {
    const result = pending.then(() => {
      signal.throwIfAborted();
      return load(route);
    });
    pending = result.catch(() => {});
    return result;
  };
}
