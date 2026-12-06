// The animations of a Loading item: an SVG per kind, drawn in the item's
// Text color and scaled to fit its box. Their motion is in
// codegen/widgets.css (wf-rotate, wf-fade, ...).
//
// The same table is in codegen/templates/gui.js.txt (LOADING), for the
// generated GUI. Change both together.

const INFINITY = 'M6 8c-2.2 0-4 1.8-4 4s1.8 4 4 4c4 0 8-8 12-8 2.2 0 4 1.8 4 4s-1.8 4-4 4c-4 0-8-8-12-8z';
const ARC = 'cx="12" cy="12" r="9.5" fill="none" stroke="currentColor" stroke-width="3"';

export const LOADING: Record<string, string> = {
  spinner: `<svg viewBox="0 0 24 24"><circle class="wf-rotate" ${ARC} stroke-linecap="round" stroke-dasharray="44 16"/></svg>`,
  dots:
    '<svg viewBox="0 0 24 24" fill="currentColor"><circle class="wf-fade" cx="4" cy="12" r="3"/>' +
    '<circle class="wf-fade" style="animation-delay:.2s" cx="12" cy="12" r="3"/><circle class="wf-fade" style="animation-delay:.4s" cx="20" cy="12" r="3"/></svg>',
  ring: `<svg viewBox="0 0 24 24"><circle ${ARC} opacity=".25"/><circle class="wf-rotate" ${ARC} stroke-linecap="round" stroke-dasharray="15 45"/></svg>`,
  ball: '<svg viewBox="0 0 24 24" fill="currentColor"><circle class="wf-bounce" cx="12" cy="12" r="5"/></svg>',
  bars:
    '<svg viewBox="0 0 24 24" fill="currentColor"><rect class="wf-bar" x="2" y="4" width="4" height="16" rx="1"/>' +
    '<rect class="wf-bar" style="animation-delay:.15s" x="10" y="4" width="4" height="16" rx="1"/><rect class="wf-bar" style="animation-delay:.3s" x="18" y="4" width="4" height="16" rx="1"/></svg>',
  infinity:
    `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5"><path opacity=".25" d="${INFINITY}"/>` +
    `<path class="wf-trace" pathLength="100" d="${INFINITY}" stroke-linecap="round" stroke-dasharray="30 70"/></svg>`,
};

/** The kinds of animation, the default first. */
export const LOADING_KINDS = Object.keys(LOADING);

/** The SVG of a kind; an unknown kind is a spinner. */
export const loadingSVG = (kind: unknown) => LOADING[String(kind)] ?? LOADING.spinner;
