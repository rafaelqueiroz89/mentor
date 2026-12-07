// Progressive enhancement only: every form works without this script.
// Mentor calls can take a few seconds, so forms marked data-busy show it instead of a frozen page.
"use strict";
document.addEventListener("DOMContentLoaded", function () {
  document.querySelectorAll("form[data-busy]").forEach(function (form) {
    form.addEventListener("submit", function () {
      var button = form.querySelector("button");
      if (!button) return;
      button.disabled = true;
      button.textContent = form.dataset.busy;
      form.setAttribute("aria-busy", "true");
    });
  });
});
