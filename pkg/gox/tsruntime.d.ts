// Declarations of the "garmi" module that .ts templates import (ADR 0008).
// `garmi run ssr` and `garmi run typecheck` write this file to
// dist/ts/garmi.d.ts; the goja runtime provides the implementation.
declare module "garmi" {
  const safe: unique symbol;
  /** HTML inserted as is: the result of html`…` or raw(). Only those create it. */
  export interface SafeHTML {
    readonly [safe]: true;
  }
  /**
   * html is a tagged template that HTML-escapes every interpolated value
   * (& < > " '), so values are safe in text and in quoted attributes. A
   * SafeHTML value, or an array of them, is inserted as is; null and
   * undefined insert nothing. Do not interpolate into unquoted attributes,
   * <script> or <style>.
   */
  export function html(strings: TemplateStringsArray, ...values: unknown[]): SafeHTML;
  /** raw marks trusted HTML: it is inserted without escaping. */
  export function raw(s: string): SafeHTML;
  /** url returns s if it is an http, https, mailto, relative or # URL, and "#" otherwise. */
  export function url(s: string): string;
  /** A page or view: export default function render(p: Props): SafeHTML. */
  export type Render<P> = (props: P) => SafeHTML;
  /** A layout: export default function layout(p: Props, content: SafeHTML): SafeHTML. */
  export type Layout<P> = (props: P, content: SafeHTML) => SafeHTML;
  /** PageOptions are the frontmatter of a .ts page: export const page = {…} satisfies PageOptions. */
  export interface PageOptions {
    /** The layout to render inside, or "none". Default: the folder's layout, then "main". */
    layout?: string;
    /** Targets the page ships to. Default: ["web"]. */
    platforms?: ("web" | "ios" | "android")[];
    /** The island this page hydrates. */
    wasm?: string;
    /** Render on the server. Default: true. */
    ssr?: boolean;
  }
}
