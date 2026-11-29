(function () {
  var q = document.getElementById("mkdocs-search-query");
  var r = document.getElementById("mkdocs-search-results");
  if (!q || !r) return;
  q.addEventListener("input", function () {
    r.classList.toggle("open", q.value.trim().length > 0);
  });
  document.addEventListener("click", function (e) {
    if (!e.target.closest(".search")) r.classList.remove("open");
  });
  document.addEventListener("keydown", function (e) {
    if (e.key === "/" && document.activeElement !== q) {
      e.preventDefault();
      q.focus();
    }
    if (e.key === "Escape") r.classList.remove("open");
  });
})();

(function () {
  var self = document.currentScript;
  var blocks = document.querySelectorAll("pre > code.language-mermaid");
  if (!blocks.length) return;
  var originals = [];
  blocks.forEach(function (code) {
    var div = document.createElement("div");
    div.className = "mermaid";
    div.textContent = code.textContent;
    originals.push([div, code.parentNode]);
    code.parentNode.replaceWith(div);
  });
  var script = document.createElement("script");
  script.src = self.src.replace(/rela\.js(\?.*)?$/, "mermaid.min.js");
  script.onload = function () {
    window.mermaid.initialize({ startOnLoad: false, theme: "neutral" });
    window.mermaid.run({ querySelector: ".mermaid" });
  };
  script.onerror = function () {
    originals.forEach(function (pair) { pair[0].replaceWith(pair[1]); });
  };
  document.head.appendChild(script);
})();

