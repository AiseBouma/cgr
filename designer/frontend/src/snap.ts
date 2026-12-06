// Snapping while an item is dragged or resized: its edges and centre snap to the edges and centres of the items
// next to it and of its container, and guide lines show where. Coordinates are those of the container (the Left and
// Top of its items).

/** How close (in pixels) an edge must come to a line to snap to it. */
export const SNAP_DISTANCE = 5;

export interface Box {
  left: number;
  top: number;
  width: number;
  height: number;
}

/** The lines to snap to, across (xs) and up and down (ys): of the other items and of the room of the container. */
export function snapLines(others: Box[], room: { width: number; height: number }): { xs: number[]; ys: number[] } {
  const xs = [0, Math.round(room.width / 2), room.width];
  const ys = [0, Math.round(room.height / 2), room.height];
  for (const b of others) {
    xs.push(b.left, Math.round(b.left + b.width / 2), b.left + b.width);
    ys.push(b.top, Math.round(b.top + b.height / 2), b.top + b.height);
  }
  return { xs, ys };
}

/**
 * The smallest shift (at most SNAP_DISTANCE either way) that puts one of values on one of lines, and the lines they
 * are on after it. No shift and no lines when none is close enough.
 */
export function snapAxis(values: number[], lines: number[]): { shift: number; hits: number[] } {
  let shift = 0;
  let best = SNAP_DISTANCE + 1;
  for (const v of values) {
    for (const l of lines) {
      const d = l - v;
      if (Math.abs(d) < Math.abs(best)) best = d;
    }
  }
  if (Math.abs(best) > SNAP_DISTANCE) return { shift: 0, hits: [] };
  shift = best;
  const hits = [...new Set(lines.filter((l) => values.some((v) => Math.abs(v + shift - l) < 0.5)))];
  return { shift, hits };
}

/** The values of a box that snap across: left edge, centre, right edge. */
export const xsOf = (b: Box) => [b.left, b.left + b.width / 2, b.left + b.width];
/** The values of a box that snap up and down: top edge, middle, bottom edge. */
export const ysOf = (b: Box) => [b.top, b.top + b.height / 2, b.top + b.height];
