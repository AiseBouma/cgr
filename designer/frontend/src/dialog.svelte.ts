// A small in-app message box, with the look of the designer (the native
// dialogs of the webview cannot be styled), so the designer brings its own.
export const dlg = $state({ open: false, title: '', text: '', buttons: [] as string[], input: null as string | null });

let resolver: ((button: string) => void) | null = null;

/** Shows a message box and resolves with the label of the button pressed. */
export function ask(title: string, text: string, buttons: string[] = ['OK']): Promise<string> {
  resolver?.('');
  Object.assign(dlg, { open: true, title, text, buttons, input: null });
  return new Promise((resolve) => (resolver = resolve));
}

export function answer(button: string) {
  dlg.open = false;
  resolver?.(button);
  resolver = null;
}

/**
 * Asks for a line of text (with value to start with). Resolves with the text, or null when the user cancels.
 */
export async function askText(title: string, text: string, value = '', ok = 'OK'): Promise<string | null> {
  resolver?.('');
  Object.assign(dlg, { open: true, title, text, buttons: [ok, 'Cancel'], input: value });
  const button = await new Promise<string>((resolve) => (resolver = resolve));
  return button === ok ? (dlg.input ?? '').trim() : null;
}
