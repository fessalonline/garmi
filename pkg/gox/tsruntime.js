// The "garmi" module of .ts templates (ADR 0008), run by goja. Its types
// are in tsruntime.d.ts.
"use strict";
function SafeHTML(s) { this.__html = s; }
SafeHTML.prototype.toString = function () { return this.__html; };
var entities = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&#34;", "'": "&#39;" };
function escape(s) { return String(s).replace(/[&<>"']/g, function (c) { return entities[c]; }); }
function insert(v) {
  if (v === null || v === undefined) return "";
  if (v instanceof SafeHTML) return v.__html;
  if (Array.isArray(v)) {
    var out = "";
    for (var i = 0; i < v.length; i++) out += insert(v[i]);
    return out;
  }
  return escape(v);
}
exports.html = function (strings) {
  var out = strings[0];
  for (var i = 1; i < strings.length; i++) out += insert(arguments[i]) + strings[i];
  return new SafeHTML(out);
};
exports.raw = function (s) { return new SafeHTML(s === null || s === undefined ? "" : String(s)); };
exports.url = function (s) {
  s = s === null || s === undefined ? "" : String(s).trim();
  // Browsers ignore control characters and whitespace inside a scheme.
  var scheme = /^([a-z][a-z0-9+.\-]*):/i.exec(s.replace(/[\u0000- ]/g, ""));
  if (!scheme) return s;
  var name = scheme[1].toLowerCase();
  return name === "http" || name === "https" || name === "mailto" ? s : "#";
};
// Used by the Go side only.
exports.__unwrap = function (v, what) {
  if (v instanceof SafeHTML) return v.__html;
  throw new TypeError(what + " must return html`…` (a SafeHTML value), got " + (v === null ? "null" : typeof v));
};
