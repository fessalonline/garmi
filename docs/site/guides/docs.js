// Garmi documentation pages: copy buttons on code blocks and the active
// table-of-contents entry. Works without it: the pages are plain HTML.
(function () {
  "use strict";

  // Copy buttons: copy the block's text without prompts or output lines
  // (elements with class "p" are prompts and are skipped).
  document.querySelectorAll(".code").forEach(function (block) {
    var pre = block.querySelector("pre");
    var label = block.querySelector(".code-label");
    if (!pre || !label || pre.classList.contains("out") || pre.classList.contains("tree")) return;
    var btn = document.createElement("button");
    btn.type = "button";
    btn.className = "copy";
    btn.textContent = "Copy";
    btn.setAttribute("aria-label", "Copy code to clipboard");
    btn.addEventListener("click", function () {
      var clone = pre.cloneNode(true);
      clone.querySelectorAll(".p").forEach(function (p) { p.remove(); });
      var text = clone.textContent.replace(/\n$/, "");
      var done = function () {
        btn.textContent = "Copied";
        setTimeout(function () { btn.textContent = "Copy"; }, 1500);
      };
      if (navigator.clipboard && window.isSecureContext) {
        navigator.clipboard.writeText(text).then(done);
      } else {
        var ta = document.createElement("textarea");
        ta.value = text;
        document.body.appendChild(ta);
        ta.select();
        try { document.execCommand("copy"); done(); } finally { ta.remove(); }
      }
    });
    label.appendChild(btn);
  });

  // Highlight the table-of-contents entry of the section being read.
  var links = Array.prototype.slice.call(document.querySelectorAll(".toc a[href^='#']"));
  var byId = {};
  links.forEach(function (a) { byId[a.getAttribute("href").slice(1)] = a; });
  var sections = links
    .map(function (a) { return document.getElementById(a.getAttribute("href").slice(1)); })
    .filter(Boolean);
  if (links.length) links[0].classList.add("active");
  if (!("IntersectionObserver" in window) || sections.length === 0) return;
  var visible = {};
  var observer = new IntersectionObserver(function (entries) {
    entries.forEach(function (e) { visible[e.target.id] = e.isIntersecting; });
    var current = null;
    for (var i = 0; i < sections.length; i++) {
      if (visible[sections[i].id]) { current = sections[i].id; break; }
    }
    if (!current) return;
    links.forEach(function (a) { a.classList.remove("active"); });
    byId[current].classList.add("active");
  }, { rootMargin: "-64px 0px -60% 0px" });
  sections.forEach(function (s) { observer.observe(s); });
})();
