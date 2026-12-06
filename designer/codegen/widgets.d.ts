// Types of widgets.js for the designer's TypeScript.
export interface WidgetDef {
  cls: string;
  props: string[];
  state?: string;
  /** More properties the user changes, sent with every event (a DataGrid: rows, edited). */
  more?: string[];
  html(p: Record<string, unknown>): string;
  fix?(p: Record<string, unknown>): void;
  /** Changes it in place for prop (true), so that a field keeps its focus. */
  update?(el: HTMLElement, prop: string): boolean;
  /** Draws it for its size (a Chart), again when that changes. */
  draw?(el: HTMLElement): void;
}
export const WIDGETS: Record<string, WidgetDef>;
export function buildWidget(el: HTMLElement, kind: string, props: Record<string, unknown>): void;
export function wireWidget(el: HTMLElement, report: (prop: string, value: unknown) => void): void;
export function setWidgetProp(el: HTMLElement, prop: string, value: unknown): boolean;
export function widgetState(el: HTMLElement): [string, unknown] | null;
export function widgetValues(el: HTMLElement): Record<string, unknown> | null;
export function wireHints(root: HTMLElement): void;
export const ICON_NAMES: string[];
export function showToast(root: HTMLElement, text: string, variant: string, seconds: number): void;
/** The regular expression of a Pattern (it must match the whole text); null when it is not one. */
export function checkPattern(pattern: string): RegExp | null;
/** What is wrong with input item el by its checks (Required, Min length, ...): a message, or '' when it is right. */
export function checkProblem(el: HTMLElement): string;
export interface Checks {
  /** Checks the items in scope, marks those that are not right, and gives whether all are right. */
  check(scope: HTMLElement): boolean;
  /** Takes the marks away in scope. */
  clear(scope: HTMLElement): void;
  /** Checks a marked item again. */
  recheck(el: HTMLElement): void;
}
export function wireChecks(root: HTMLElement): Checks;
/** Replaces the messages of the checks (fill, min, max, pattern, tick, choose, file, folder, on, range, boxes). */
export function setCheckTexts(texts: Record<string, string>): void;
