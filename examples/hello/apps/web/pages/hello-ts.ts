import { html, url, type PageOptions, type SafeHTML } from "garmi";
import type { PageProps } from "./props.gen";

// A .ts template (ADR 0008). `garmi run ssr` compiles it with the native
// TypeScript 7.1 compiler, without Node.js; PageProps is generated from
// Globals in site.go by `garmi g wire -p web`.
export const page = { layout: "main" } satisfies PageOptions;

const features = ["typed from Go", "escaped by default", "no Node.js"];

export default function render(p: PageProps): SafeHTML {
  return html`<h1>${p.title} from TypeScript</h1>
<p>${p.tagline}</p>
<ul>
${features.map((f) => html`  <li>${f}</li>
`)}</ul>
<p>This is <code>pages/hello-ts.ts</code>, served at ${p.path}. Back to <a href="${url("/")}">home</a>.</p>`;
}
