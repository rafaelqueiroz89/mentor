// Progressive enhancement only: every form and link works without this script.
"use strict";
document.addEventListener("DOMContentLoaded", function () {
  // Mentor calls can take a few seconds, so forms marked data-busy show it instead of a frozen page.
  document.querySelectorAll("form[data-busy]").forEach(function (form) {
    form.addEventListener("submit", function () {
      var button = form.querySelector("button");
      if (!button) return;
      button.disabled = true;
      button.textContent = form.dataset.busy;
      form.setAttribute("aria-busy", "true");
    });
  });

  // The learning path carousel: arrow buttons, a position counter, a highlighted step number,
  // and it opens at the step in the URL fragment or else at the next step.
  document.querySelectorAll("[data-carousel]").forEach(function (root) {
    var track = root.querySelector(".track");
    var cards = Array.prototype.slice.call(root.querySelectorAll(".steps > li"));
    var pips = Array.prototype.slice.call(root.querySelectorAll(".pip"));
    var nav = root.querySelector(".carousel-nav");
    var pos = root.querySelector(".pos");
    var prev = root.querySelector('[data-dir="-1"]');
    var next = root.querySelector('[data-dir="1"]');
    if (!track || cards.length === 0) return;
    var reduce = window.matchMedia("(prefers-reduced-motion: reduce)").matches;

    function show(i, smooth) {
      i = Math.max(0, Math.min(cards.length - 1, i));
      track.scrollTo({ left: cards[i].offsetLeft - cards[0].offsetLeft, behavior: smooth && !reduce ? "smooth" : "auto" });
    }
    function current() {
      var x = track.scrollLeft, best = 0;
      cards.forEach(function (c, i) {
        if (Math.abs(c.offsetLeft - cards[0].offsetLeft - x) < Math.abs(cards[best].offsetLeft - cards[0].offsetLeft - x)) best = i;
      });
      return best;
    }
    function update() {
      var i = current();
      pos.textContent = "Step " + (i + 1) + " of " + cards.length;
      prev.disabled = i === 0;
      next.disabled = i === cards.length - 1;
      pips.forEach(function (p, j) { p.classList.toggle("current", j === i); });
    }

    nav.hidden = false;
    prev.addEventListener("click", function () { show(current() - 1, true); });
    next.addEventListener("click", function () { show(current() + 1, true); });
    pips.forEach(function (p, j) {
      p.addEventListener("click", function (e) {
        e.preventDefault();
        show(j, true);
        cards[j].focus({ preventScroll: true });
        history.replaceState(null, "", p.getAttribute("href"));
      });
    });
    track.addEventListener("keydown", function (e) {
      if (e.target !== track) return;
      if (e.key === "ArrowRight") { e.preventDefault(); show(current() + 1, true); }
      if (e.key === "ArrowLeft") { e.preventDefault(); show(current() - 1, true); }
    });
    var timer;
    track.addEventListener("scroll", function () { clearTimeout(timer); timer = setTimeout(update, 60); });
    window.addEventListener("resize", function () { show(current(), false); });

    var start = cards.findIndex(function (c) { return "#" + c.id === location.hash; });
    if (start < 0) start = cards.findIndex(function (c) { return c.classList.contains("next"); });
    show(Math.max(0, start), false);
    update();
  });
});
