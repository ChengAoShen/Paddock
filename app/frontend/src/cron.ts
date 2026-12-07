// Five-field cron (minute hour day month weekday), as the Hub runs it
// (client.ParseCron in Go): parsing, the next runs, and the friendly
// builder the start page shows (every day at…, weekdays, every N hours).

type Fields = boolean[][];
const bounds: [number, number][] = [[0, 59], [0, 23], [1, 31], [1, 12], [0, 6]];

/** parseCron returns the expression's fields, or an English error. */
export function parseCron(expr: string): Fields | string {
  const parts = expr.trim().split(/\s+/).filter(Boolean);
  if (parts.length !== 5) return "A cron expression has 5 fields: minute hour day month weekday.";
  const out: Fields = [];
  for (let f = 0; f < 5; f++) {
    const [lo, hi] = bounds[f];
    const set: boolean[] = new Array(hi + 2).fill(false);
    for (let item of parts[f].split(",")) {
      let step = 1;
      const slash = item.indexOf("/");
      if (slash >= 0) { step = Number(item.slice(slash + 1)); item = item.slice(0, slash); if (!Number.isInteger(step) || step < 1) return `Bad step in field ${f + 1}.`; }
      let a = lo, b = hi;
      if (item !== "*") {
        const [x, y] = item.split("-");
        a = Number(x); b = y !== undefined ? Number(y) : slash >= 0 ? hi : a;
        if (!Number.isInteger(a) || !Number.isInteger(b) || a < lo || b > hi + (f === 4 ? 1 : 0) || a > b) return `Bad value "${item}" in field ${f + 1}.`;
      }
      for (let v = a; v <= b; v += step) set[v] = true;
    }
    if (f === 4 && set[7]) set[0] = true;
    out.push(set);
  }
  return out;
}

/** nextRuns lists the next n times the expression matches after from
 *  (local time), looking a year ahead. */
export function nextRuns(expr: string, n = 5, from = new Date()): Date[] {
  const c = parseCron(expr);
  if (typeof c === "string") return [];
  const domAll = c[2].slice(1, 32).every(Boolean), dowAll = c[4].slice(0, 7).every(Boolean);
  const out: Date[] = [];
  const t = new Date(from); t.setSeconds(0, 0); t.setMinutes(t.getMinutes() + 1);
  const end = from.getTime() + 366 * 86400e3;
  while (out.length < n && t.getTime() < end) {
    if (!c[3][t.getMonth() + 1]) { t.setMonth(t.getMonth() + 1, 1); t.setHours(0, 0); continue; }
    const dom = c[2][t.getDate()], dow = c[4][t.getDay()];
    if (!(!domAll && !dowAll ? dom || dow : dom && dow)) { t.setDate(t.getDate() + 1); t.setHours(0, 0); continue; }
    if (!c[1][t.getHours()]) { t.setHours(t.getHours() + 1, 0); continue; }
    if (!c[0][t.getMinutes()]) { t.setMinutes(t.getMinutes() + 1); continue; }
    out.push(new Date(t));
    t.setMinutes(t.getMinutes() + 1);
  }
  return out;
}

/** What the friendly builder holds. */
export interface CronPlan { mode: "daily" | "weekdays" | "hours" | "raw"; time: string; hours: number; raw: string }

export const defaultPlan: CronPlan = { mode: "daily", time: "03:00", hours: 6, raw: "0 3 * * *" };

/** planCron turns the builder's choice into an expression. */
export function planCron(p: CronPlan): string {
  const [h, m] = p.time.split(":").map((x) => Math.max(0, Number(x) || 0));
  switch (p.mode) {
    case "daily": return `${m} ${h} * * *`;
    case "weekdays": return `${m} ${h} * * 1-5`;
    case "hours": return `0 */${Math.min(23, Math.max(1, p.hours))} * * *`;
    default: return p.raw.trim();
  }
}
