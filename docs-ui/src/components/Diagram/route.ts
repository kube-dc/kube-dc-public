type Point = readonly [number, number];

/** Round orthogonal turns without moving a card anchor or consuming a short segment. */
export function connector(points: readonly [Point, Point, ...Point[]], radius = 9): string {
  const [start, ...rest] = points;
  let path = 'M' + start.join(' ');
  for (const [i, corner] of rest.entries()) {
    const before = points[i];
    const after = rest[i + 1];
    if (!after) return path + ' L' + corner.join(' ');
    const [x, y] = corner;
    const distance = ([a, b]: Point) => Math.hypot(a - x, b - y);
    const r = Math.min(radius, distance(before) / 2, distance(after) / 2);
    const offset = ([a, b]: Point) => [x + Math.sign(a - x) * r, y + Math.sign(b - y) * r].join(' ');
    path += ' L' + offset(before) + ' Q' + corner.join(' ') + ' ' + offset(after);
  }
  return path;
}
