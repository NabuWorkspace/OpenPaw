const DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];

function clock(h: number, m: number): string {
  const d = new Date(2000, 0, 1, h, m);
  return d.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
}

/**
 * Plain-English label for the common cron shapes the scheduler uses
 * ("Every day at 7:30 AM"). Accepts 5- or 6-field expressions and returns
 * null for anything it doesn't recognise, so callers can show the raw text.
 */
export function describeCron(expr: string): string | null {
  const f = expr.trim().split(/\s+/);
  if (f.length === 5) f.unshift('0');
  if (f.length !== 6) return null;
  const [sec, min, hour, dom, mon, dow] = f;
  if (sec !== '0' || mon !== '*') return null;
  const num = (v: string) => (/^\d+$/.test(v) ? Number(v) : null);
  const step = (v: string) => (/^\*\/\d+$/.test(v) ? Number(v.slice(2)) : null);

  if (hour === '*' && dom === '*' && dow === '*') {
    const n = step(min);
    if (n) return n === 1 ? 'Every minute' : `Every ${n} minutes`;
    if (num(min) === 0) return 'Every hour';
    return null;
  }
  const hs = step(hour);
  if (hs && num(min) === 0 && dom === '*' && dow === '*') return hs === 1 ? 'Every hour' : `Every ${hs} hours`;

  const h = num(hour);
  const m = num(min);
  if (h === null || m === null) return null;
  const at = clock(h, m);
  if (dom === '*' && dow === '*') return `Every day at ${at}`;
  if (dom === '*' && dow === '1-5') return `Weekdays at ${at}`;
  if (dom === '*' && num(dow) !== null && Number(dow) <= 6) return `Every ${DAYS[Number(dow)]} at ${at}`;
  if (dow === '*' && num(dom) !== null) return `Monthly on day ${dom} at ${at}`;
  return null;
}
