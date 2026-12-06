// The colours of the system the designer runs on (webview.systemColors in the backend): the designer shows the
// palettes that follow the system with them, as the GUI will when it runs. Outside the app (a browser) there are none.
import { onSystemColors, systemColors, type SystemColors } from './backend';

export const sys = $state({ colors: null as SystemColors | null });

/** Reads the colours of the system again. */
export async function refreshSystemColors() {
  try {
    sys.colors = await systemColors();
  } catch {
    sys.colors = null;
  }
}

refreshSystemColors();
onSystemColors((c) => (sys.colors = c));
