// Progressive enhancement only: every form and link works without this script.
"use strict";
document.addEventListener("DOMContentLoaded", function () {
  // Mentor calls can take a few seconds, so forms marked data-busy show it instead of a frozen page:
  // the wizard appears and casts until the response page replaces this one.
  var thinking = document.querySelector(".thinking");
  document.querySelectorAll("form[data-busy]").forEach(function (form) {
    form.addEventListener("submit", function () {
      var button = form.querySelector("button");
      if (button) {
        button.dataset.label = button.textContent;
        button.disabled = true;
        button.textContent = form.dataset.busy;
      }
      form.setAttribute("aria-busy", "true");
      if (thinking) {
        thinking.querySelector(".thinking-text").textContent = form.dataset.busy.replace(/\.+$/, "");
        thinking.hidden = false;
      }
    });
  });
  // Coming back with the browser's Back button can restore the page from cache with the overlay on.
  window.addEventListener("pageshow", function (e) {
    if (!e.persisted) return;
    if (thinking) thinking.hidden = true;
    document.querySelectorAll("form[aria-busy]").forEach(function (form) {
      form.removeAttribute("aria-busy");
      var button = form.querySelector("button");
      if (button) {
        button.disabled = false;
        if (button.dataset.label) button.textContent = button.dataset.label;
      }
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

    // Only the shown card is reachable by Tab and by screen readers; the others are inert, so
    // focus never jumps to an off-screen card. Without this script every card stays reachable.
    var index = 0;
    function activate(i) {
      index = i;
      cards.forEach(function (c, j) { c.inert = j !== i; });
      pips.forEach(function (p, j) { p.classList.toggle("current", j === i); });
      pos.textContent = "Step " + (i + 1) + " of " + cards.length;
      prev.disabled = i === 0;
      next.disabled = i === cards.length - 1;
    }
    function show(i, smooth) {
      i = Math.max(0, Math.min(cards.length - 1, i));
      activate(i);
      track.scrollTo({ left: cards[i].offsetLeft - cards[0].offsetLeft, behavior: smooth && !reduce ? "smooth" : "auto" });
      return i;
    }
    function current() {
      var x = track.scrollLeft, best = 0;
      cards.forEach(function (c, i) {
        if (Math.abs(c.offsetLeft - cards[0].offsetLeft - x) < Math.abs(cards[best].offsetLeft - cards[0].offsetLeft - x)) best = i;
      });
      return best;
    }
    function update() { activate(current()); }

    nav.hidden = false;
    prev.addEventListener("click", function () { show(index - 1, true); });
    next.addEventListener("click", function () { show(index + 1, true); });
    pips.forEach(function (p, j) {
      p.addEventListener("click", function (e) {
        e.preventDefault();
        show(j, true);
        // The strip can sit above the fold on small screens: bring the card into view vertically too.
        cards[j].scrollIntoView({ block: "nearest", inline: "start", behavior: reduce ? "auto" : "smooth" });
        cards[j].focus({ preventScroll: true });
        history.replaceState(null, "", p.getAttribute("href"));
      });
    });
    track.addEventListener("keydown", function (e) {
      if (e.target !== track) return;
      if (e.key === "ArrowRight") { e.preventDefault(); show(index + 1, true); }
      if (e.key === "ArrowLeft") { e.preventDefault(); show(index - 1, true); }
    });
    var timer;
    track.addEventListener("scroll", function () { clearTimeout(timer); timer = setTimeout(update, 60); });
    window.addEventListener("resize", function () { show(index, false); });

    var start = cards.findIndex(function (c) { return "#" + c.id === location.hash; });
    if (start < 0) start = cards.findIndex(function (c) { return c.classList.contains("next"); });
    show(Math.max(0, start), false);
    update();
  });
});
