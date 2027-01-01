type Aspect = { width?: number; height?: number };
type Row = { start: number; end: number; height: number; header: number };

export function photoRatio(v: Aspect) {
  return v.width && v.height
    ? Math.min(2, Math.max(0.55, v.width / v.height))
    : 1;
}

export function photoRows(items: Aspect[], days: string[], width: number, target: number) {
  const rows: Row[] = [];
  if (width <= 0) return rows;
  let start = 0;
  while (start < items.length) {
    let end = start, ratio = 0;
    do {
      ratio += photoRatio(items[end++]);
    } while (
      end < items.length && days[end] === days[start] &&
      ratio * target + 3 * (end - start - 1) < width
    );
    const header = days[start] !== days[start - 1] ? 48 : 0;
    const fit = (width - 3 * (end - start - 1)) / ratio;
    const h = Math.max(1, Math.min(target * 1.35, fit));
    rows.push({ start, end, height: h + header + 3, header });
    start = end;
  }
  return rows;
}

export function uniqueItems<T extends { id: string }>(pages: { items: T[] }[]) {
  const seen = new Set<string>();
  const result: T[] = [];
  for (const page of pages) {
    for (const item of page.items) {
      if (seen.has(item.id)) continue;
      seen.add(item.id);
      result.push(item);
    }
  }
  return result;
}