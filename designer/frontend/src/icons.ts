// Ribbon icons: path data for a 24x24 viewBox, drawn as 1.7px strokes.
// Border icons: a square with one side drawn and the rest dotted.
const dots = (x1: number, y1: number, x2: number, y2: number) => {
  let d = '';
  for (let i = 0; i <= 5; i++) d += `M${x1 + ((x2 - x1) * i) / 5} ${y1 + ((y2 - y1) * i) / 5}h.01`;
  return d;
};
const EDGES = { top: [4, 4, 20, 4], right: [20, 4, 20, 20], bottom: [4, 20, 20, 20], left: [4, 4, 4, 20] } as const;
const edge = (e: keyof typeof EDGES) => { const [a, b, c, d] = EDGES[e]; return `M${a} ${b}L${c} ${d}`; };
const sideIcon = (side: keyof typeof EDGES) =>
  (Object.keys(EDGES) as (keyof typeof EDGES)[]).map((e) => (e === side ? edge(e) : dots(EDGES[e][0], EDGES[e][1], EDGES[e][2], EDGES[e][3]))).join(' ');

export const ICONS = {
  new: 'M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z M14 3v5h5 M12 12v6 M9 15h6',
  open: 'M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z',
  save: 'M5 3h11l4 4v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z M7 3v5h8V3 M7 21v-7h10v7',
  saveAs: 'M4 8h8l3 3v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-9a2 2 0 0 1 2-2z M5.5 8v3.5h5V8 M5.5 21v-5h6v5 M18.5 2.5l3 3-6.5 6.5h-3V9z',
  undo: 'M9 14L4 9l5-5 M4 9h10a6 6 0 0 1 0 12h-3',
  redo: 'M15 14l5-5-5-5 M20 9H10a6 6 0 0 0 0 12h3',
  cut: 'M9 6a3 3 0 1 1-6 0a3 3 0 0 1 6 0z M9 18a3 3 0 1 1-6 0a3 3 0 0 1 6 0z M20 4L8.1 15.9 M14.5 14.5L20 20 M8.1 8.1L12 12',
  copy: 'M11 9h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-8a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2z M5 15H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v1',
  paste: 'M9 3h6v4H9z M15 5h2a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h2',
  delete: 'M4 7h16 M10 11v6 M14 11v6 M6 7l1 12a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2l1-12 M9 7V4h6v3',
  selectAll: 'M4 4h3 M10.5 4h3 M17 4h3v3 M20 10.5v3 M20 17v3h-3 M13.5 20h-3 M7 20H4v-3 M4 13.5v-3 M4 7V4 M9 9h6v6H9z',
  alignLeft: 'M4 3v18 M8 6h11v4H8z M8 14h6v4H8z',
  alignRight: 'M20 3v18 M5 6h11v4H5z M10 14h6v4h-6z',
  alignTop: 'M3 4h18 M6 8h4v11H6z M14 8h4v6h-4z',
  alignBottom: 'M3 20h18 M6 5h4v11H6z M14 10h4v6h-4z',
  alignCenter: 'M12 3v18 M6 6h12v4H6z M9 14h6v4H9z',
  alignMiddle: 'M3 12h18 M6 6h4v12H6z M14 9h4v6h-4z',
  sameWidth: 'M5 4h14v5H5z M5 15h14v5H5z M3 12h18 M3 10.5v3 M21 10.5v3',
  sameHeight: 'M4 5h5v14H4z M15 5h5v14h-5z M12 3v18 M10.5 3h3 M10.5 21h3',
  sameSize: 'M3 3h8v8H3z M13 13h8v8h-8z M15 3h6v6 M3 15v6h6',
  distributeH: 'M3 3v18 M21 3v18 M9 7h6v10H9z',
  distributeV: 'M3 3h18 M3 21h18 M7 9h10v6H7z',
  centerH: 'M3 4v16 M21 4v16 M8 9h8v6H8z M12 6v3 M12 15v3',
  centerV: 'M4 3h16 M4 21h16 M9 8h6v8H9z M6 12h3 M15 12h3',
  menuBar: 'M3 4h18v16H3z M3 9h18 M6 6.5h3 M11 6.5h3 M11 12h6v6h-6z',
  translate: 'M4 5h8 M8 3v2 M10 5c-1 4-3 7-6 9 M6 9c1 2 3 4 6 5 M13 21l4-10 4 10 M14.5 17.5h5',
  language: 'M12 3a9 9 0 1 0 0 18a9 9 0 0 0 0-18z M3 12h18 M12 3c3 3 3 15 0 18 M12 3c-3 3-3 15 0 18',
  snap: 'M6 4v8a6 6 0 0 0 12 0V4h-4v8a2 2 0 0 1-4 0V4z M6 8h4 M14 8h4',
  front: 'M9 9h11v11H9z M15 5V4H4v11h1',
  back: 'M4 4h11v11H4z M19 9h1v11H9v-1',
  preview: 'M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12z M12 9a3 3 0 1 0 0 6a3 3 0 0 0 0-6z',
  about: 'M21 12a9 9 0 1 1-18 0a9 9 0 0 1 18 0z M12 11v6 M12 7.5v.5',
  run: 'M8 5l11 7-11 7z',
  stop: 'M6 6h12v12H6z',
  build: 'M14.5 6.5a4 4 0 0 0-5.2 5.200L3.5 17.500l3 3 5.8-5.800a4 4 0 0 0 5.2-5.200l-2.7 2.7-2.3-.700-.700-2.300z',
  code: 'M8 7l-5 5 5 5 M16 7l5 5-5 5 M14 4l-4 16',
  output: 'M3 4h18v16H3z M3 14h18 M7 17h6',
  borderAll: 'M4 4h16v16H4z',
  borderTop: sideIcon('top'),
  borderRight: sideIcon('right'),
  borderBottom: sideIcon('bottom'),
  borderLeft: sideIcon('left'),
  borderNone: dots(4, 4, 20, 4) + dots(20, 4, 20, 20) + dots(4, 20, 20, 20) + dots(4, 4, 4, 20),
  borderDefault: 'M4 4h16v16H4z M8 16L16 8',
  lineStyle: 'M3 6h18 M3 12h4 M10 12h4 M17 12h4 M3 18h.01 M7 18h.01 M11 18h.01 M15 18h.01 M19 18h.01',
  lineWidth: 'M3 5h18 M3 11h18 M3 11.6h18 M3 17h18 M3 17.7h18 M3 18.4h18',
  penColor: 'M4 20h16 M7 16l9-9 2 2-9 9H7z',
  corner: 'M4 20V12a8 8 0 0 1 8-8h8',
  theme: 'M12 3a9 9 0 1 0 0 18V3z M12 3a9 9 0 0 1 0 18',
  reset: 'M4 12a8 8 0 1 0 2.3-5.7 M4 4v4h4',
  panelLeft: 'M3 4h18v16H3z M9 4v16',
  panelRight: 'M3 4h18v16H3z M15 4v16',
} as const;

export type IconName = keyof typeof ICONS;
