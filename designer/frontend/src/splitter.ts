// Dragging a Splitter: the bar between two items of a FlexBox. In a row it is
// a vertical bar that moves left and right, in a column a horizontal bar
// that moves up and down. It resizes one of its two neighbours: the one
// before it, unless only that one grows (then the one after it), so the
// item that fills the rest keeps doing so. Neither gets smaller than the
// Splitter's Min size.
//
// The same code is in codegen/templates/gui.js.txt (splitterDrag), for the
// generated GUI. Change both together.

/** The item next to bar on side -1 (before) or 1 (after) that is shown. */
function neighbour(bar: HTMLElement, side: -1 | 1): HTMLElement | null {
  let el = side < 0 ? bar.previousElementSibling : bar.nextElementSibling;
  while (el && getComputedStyle(el).display === 'none') el = side < 0 ? el.previousElementSibling : el.nextElementSibling;
  return el as HTMLElement | null;
}

export function splitterDrag(bar: HTMLElement, e: PointerEvent) {
  if (e.button !== 0 || bar.classList.contains('wf-disabled')) return;
  const box = bar.parentElement;
  const before = neighbour(bar, -1);
  const after = neighbour(bar, 1);
  if (!box || !before || !after) return;
  e.preventDefault();
  const direction = getComputedStyle(box).flexDirection;
  const row = direction.startsWith('row');
  const sign = direction.endsWith('reverse') ? -1 : 1;
  const size = (el: HTMLElement) => (row ? el.getBoundingClientRect().width : el.getBoundingClientRect().height);
  const grows = (el: HTMLElement) => parseFloat(getComputedStyle(el).flexGrow) > 0;
  const target = grows(before) && !grows(after) ? after : before;
  const a = size(before);
  const b = size(after);
  const min = Math.max(0, Number(bar.dataset.min) || 0);
  const start = row ? e.clientX : e.clientY;
  bar.setPointerCapture(e.pointerId);
  bar.classList.add('wf-dragging');
  const move = (ev: PointerEvent) => {
    let d = ((row ? ev.clientX : ev.clientY) - start) * sign;
    // Both neighbours keep at least min (or what they had, if that was less).
    d = Math.max(d, Math.min(0, min - a));
    d = Math.min(d, Math.max(0, b - min));
    const px = `${Math.round(target === before ? a + d : b - d)}px`;
    target.style.flexBasis = px;
    target.style.flexGrow = '0';
    target.style.flexShrink = '0';
    target.style.setProperty(row ? 'width' : 'height', px);
  };
  const up = () => {
    bar.removeEventListener('pointermove', move);
    bar.removeEventListener('pointerup', up);
    bar.removeEventListener('pointercancel', up);
    bar.classList.remove('wf-dragging');
  };
  bar.addEventListener('pointermove', move);
  bar.addEventListener('pointerup', up);
  bar.addEventListener('pointercancel', up);
}
