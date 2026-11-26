// Dropdowns (Paper "10 Dropdowns"): every <select> of components.Select becomes the design's
// trigger and menu panel, with a search from 8 options up; the table's Filter menu gets the same
// search. The native <select> stays in the form (hidden), so forms post as before, change events
// still fire for htmx, and without this script the native control works.
(function () {
  "use strict";
  var SEARCH_FROM = 8;
  var seq = 0;
  var open = null; // the select whose panel is open

  function text(key, fallback) {
    return document.body.getAttribute("data-select-" + key) || fallback;
  }

  // ---------- the select ----------

  function enhance(sel) {
    if (sel.multiple || sel.hasAttribute("data-native") || sel.__dd) return;
    var well = sel.closest(".c-input--select");
    if (!well) return;
    var id = "dd" + (++seq);
    var trigger = document.createElement("button");
    trigger.type = "button";
    trigger.className = "c-select__trigger";
    trigger.setAttribute("role", "combobox");
    trigger.setAttribute("aria-haspopup", "listbox");
    trigger.setAttribute("aria-expanded", "false");
    trigger.setAttribute("aria-controls", id + "-list");
    var label = sel.id && document.querySelector('label[for="' + sel.id + '"]');
    if (label) {
      if (!label.id) label.id = id + "-label";
      trigger.setAttribute("aria-labelledby", label.id + " " + id + "-value");
    } else if (sel.getAttribute("aria-label")) {
      trigger.setAttribute("aria-label", sel.getAttribute("aria-label"));
    }
    var value = document.createElement("span");
    value.className = "c-select__value";
    value.id = id + "-value";
    trigger.appendChild(value);
    sel.classList.add("c-select__native");
    sel.tabIndex = -1;
    sel.setAttribute("aria-hidden", "true");
    well.classList.add("c-input--enhanced");
    well.insertBefore(trigger, sel);
    var dd = { sel: sel, well: well, trigger: trigger, value: value, id: id, panel: null, active: -1, items: [] };
    sel.__dd = dd;
    sync(dd);

    trigger.addEventListener("click", function () { dd.panel ? close(dd, true) : show(dd); });
    trigger.addEventListener("keydown", function (e) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp" || e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        show(dd);
      } else if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
        show(dd, e.key); // type to search
        e.preventDefault();
      }
    });
    sel.addEventListener("change", function () { sync(dd); });
    if (sel.form) sel.form.addEventListener("reset", function () { setTimeout(function () { sync(dd); }, 0); });
  }

  function selected(sel) { return sel.options[sel.selectedIndex] || null; }

  function sync(dd) {
    var o = selected(dd.sel);
    var empty = !o || o.value === "";
    dd.value.textContent = o ? o.text : "";
    dd.value.classList.toggle("c-select__value--empty", empty);
    dd.trigger.disabled = dd.sel.disabled;
  }

  function show(dd, typed) {
    if (dd.sel.disabled) return;
    if (open && open !== dd) close(open, false);
    var panel = document.createElement("div");
    panel.className = "c-menu c-select__menu";
    panel.id = dd.id + "-list";
    var list = document.createElement("div");
    list.setAttribute("role", "listbox");
    list.tabIndex = -1;
    list.className = "c-select__list";
    var opts = Array.prototype.slice.call(dd.sel.options);
    var input = null, none = null;
    if (opts.length >= SEARCH_FROM) {
      var box = document.createElement("label");
      box.className = "c-menu__search";
      box.innerHTML = '<svg class="c-icon" width="14" height="14" viewBox="0 0 24 24" aria-hidden="true"><circle cx="11" cy="11" r="7"></circle><path d="m20 20-3.5-3.5"></path></svg>';
      input = document.createElement("input");
      input.type = "search";
      input.autocomplete = "off";
      input.placeholder = text("search", "Search");
      input.setAttribute("aria-label", input.placeholder);
      input.setAttribute("aria-controls", list.id = dd.id + "-options");
      box.appendChild(input);
      panel.appendChild(box);
      none = document.createElement("p");
      none.className = "c-menu__none";
      none.hidden = true;
      none.textContent = text("none", "Nothing matches");
    }
    dd.items = [];
    var group = null;
    opts.forEach(function (o, i) {
      if (o.hidden) return;
      var g = o.parentElement && o.parentElement.tagName === "OPTGROUP" ? o.parentElement : null;
      if (g && g !== group) {
        var h = document.createElement("p");
        h.className = "c-menu__group";
        h.textContent = g.label;
        list.appendChild(h);
      }
      group = g;
      var row = document.createElement("div");
      row.className = "c-menu__item c-select__option";
      row.id = dd.id + "-o" + i;
      row.setAttribute("role", "option");
      var on = i === dd.sel.selectedIndex;
      row.setAttribute("aria-selected", on ? "true" : "false");
      if (on) row.classList.add("c-menu__item--active");
      if (o.disabled) {
        row.setAttribute("aria-disabled", "true");
        row.classList.add("c-select__option--disabled");
      }
      var l = document.createElement("span");
      l.className = "c-menu__label";
      l.textContent = o.text;
      row.appendChild(l);
      var tick = document.createElement("span");
      tick.className = "c-menu__tick";
      if (on) tick.innerHTML = '<svg class="c-icon" width="15" height="15" viewBox="0 0 24 24" aria-hidden="true"><path d="M5 12l5 5L20 7"></path></svg>';
      row.appendChild(tick);
      row.addEventListener("mousedown", function (e) { e.preventDefault(); });
      row.addEventListener("click", function () { if (!o.disabled) pick(dd, i); });
      row.addEventListener("mousemove", function () { focusItem(dd, dd.items.indexOf(item)); });
      list.appendChild(row);
      var item = { row: row, index: i, text: o.text.toLowerCase(), disabled: o.disabled, group: g };
      dd.items.push(item);
    });
    panel.appendChild(list);
    if (none) panel.appendChild(none);
    document.body.appendChild(panel);
    dd.panel = panel;
    dd.input = input;
    dd.none = none;
    dd.list = list;
    open = dd;
    dd.trigger.setAttribute("aria-expanded", "true");
    dd.well.classList.add("c-input--open");
    place(dd);
    var keys = input || list;
    keys.addEventListener("keydown", function (e) { onKey(dd, e); });
    if (input) {
      input.addEventListener("input", function () { filter(dd); });
      if (typed) input.value = typed;
      input.focus();
      filter(dd);
    } else {
      list.focus();
    }
    var cur = -1;
    dd.items.forEach(function (it, k) { if (it.index === dd.sel.selectedIndex) cur = k; });
    focusItem(dd, cur >= 0 && !(typed && input) ? cur : firstVisible(dd, 0, 1));
  }

  function filter(dd) {
    var q = dd.input.value.trim().toLowerCase();
    var shown = 0;
    dd.items.forEach(function (it) {
      var hit = !q || it.text.indexOf(q) !== -1;
      it.row.hidden = !hit;
      if (hit) shown++;
    });
    Array.prototype.forEach.call(dd.list.querySelectorAll(".c-menu__group"), function (h) {
      var n = h.nextElementSibling, any = false;
      while (n && !n.classList.contains("c-menu__group")) { if (!n.hidden) any = true; n = n.nextElementSibling; }
      h.hidden = !any;
    });
    if (dd.none) dd.none.hidden = shown > 0;
    focusItem(dd, firstVisible(dd, 0, 1));
  }

  function visible(it) { return it && !it.row.hidden && !it.disabled; }

  function firstVisible(dd, from, step) {
    for (var k = from; k >= 0 && k < dd.items.length; k += step) if (visible(dd.items[k])) return k;
    return -1;
  }

  function focusItem(dd, k) {
    if (dd.active >= 0 && dd.items[dd.active]) dd.items[dd.active].row.classList.remove("c-select__option--focus");
    dd.active = k;
    var keys = dd.input || dd.list;
    if (k < 0) { keys.removeAttribute("aria-activedescendant"); return; }
    var row = dd.items[k].row;
    row.classList.add("c-select__option--focus");
    keys.setAttribute("aria-activedescendant", row.id);
    var top = row.offsetTop, bottom = top + row.offsetHeight, p = dd.panel;
    if (top < p.scrollTop) p.scrollTop = top - 6;
    else if (bottom > p.scrollTop + p.clientHeight) p.scrollTop = bottom - p.clientHeight + 6;
  }

  function onKey(dd, e) {
    var k;
    switch (e.key) {
      case "ArrowDown":
        k = firstVisible(dd, dd.active + 1, 1);
        if (k >= 0) focusItem(dd, k);
        e.preventDefault();
        break;
      case "ArrowUp":
        k = firstVisible(dd, dd.active - 1, -1);
        if (k >= 0) focusItem(dd, k);
        e.preventDefault();
        break;
      case "Home":
        if (!dd.input) { focusItem(dd, firstVisible(dd, 0, 1)); e.preventDefault(); }
        break;
      case "End":
        if (!dd.input) { focusItem(dd, firstVisible(dd, dd.items.length - 1, -1)); e.preventDefault(); }
        break;
      case "Enter":
        if (dd.active >= 0) pick(dd, dd.items[dd.active].index);
        e.preventDefault();
        break;
      case " ":
        if (!dd.input && dd.active >= 0) { pick(dd, dd.items[dd.active].index); e.preventDefault(); }
        break;
      case "Escape":
        close(dd, true);
        e.preventDefault();
        e.stopPropagation();
        break;
      case "Tab":
        close(dd, false);
        break;
    }
  }

  function pick(dd, index) {
    var changed = dd.sel.selectedIndex !== index;
    dd.sel.selectedIndex = index;
    close(dd, true);
    sync(dd);
    if (changed) {
      dd.sel.dispatchEvent(new Event("input", { bubbles: true }));
      dd.sel.dispatchEvent(new Event("change", { bubbles: true }));
    }
  }

  function close(dd, focus) {
    if (!dd.panel) return;
    dd.panel.remove();
    dd.panel = dd.input = dd.none = dd.list = null;
    dd.active = -1;
    if (open === dd) open = null;
    dd.trigger.setAttribute("aria-expanded", "false");
    dd.well.classList.remove("c-input--open");
    if (focus && document.body.contains(dd.trigger)) dd.trigger.focus();
  }

  // place puts the panel under the trigger, or above it near the bottom of the window. The
  // panel lives in <body> with position: fixed, so a scrolling drawer or card doesn't clip it.
  function place(dd) {
    var r = dd.well.getBoundingClientRect(), p = dd.panel;
    if (!document.body.contains(dd.well)) { close(dd, false); return; }
    p.style.minWidth = r.width + "px";
    p.style.left = Math.max(8, Math.min(r.left, window.innerWidth - p.offsetWidth - 8)) + "px";
    var below = window.innerHeight - r.bottom, h = p.offsetHeight;
    if (below < h + 12 && r.top > below) {
      p.style.top = Math.max(8, r.top - h - 6) + "px";
      p.classList.add("c-select__menu--up");
    } else {
      p.style.top = r.bottom + 6 + "px";
      p.classList.remove("c-select__menu--up");
    }
  }

  document.addEventListener("mousedown", function (e) {
    if (open && !open.panel.contains(e.target) && !open.trigger.contains(e.target)) close(open, false);
  });
  window.addEventListener("resize", function () { if (open) place(open); });
  document.addEventListener("scroll", function (e) {
    if (open && !open.panel.contains(e.target)) place(open);
  }, true);
  // A label of a hidden native select opens the styled one instead.
  document.addEventListener("click", function (e) {
    var l = e.target.closest && e.target.closest("label[for]");
    if (!l) return;
    var sel = document.getElementById(l.htmlFor);
    if (sel && sel.__dd) { e.preventDefault(); sel.__dd.trigger.focus(); }
  });
  document.addEventListener("htmx:beforeSwap", function () { if (open) close(open, false); });

  // ---------- the table's Filter menu: search from 8 options up ----------

  function menuSearch(menu) {
    if (menu.__dd) return;
    menu.__dd = true;
    var input = menu.querySelector(".c-menu__search input");
    if (!input) return;
    var none = menu.querySelector(".c-menu__none");
    var links = Array.prototype.slice.call(menu.querySelectorAll(".c-menu__item"));
    input.addEventListener("input", function () {
      var q = input.value.trim().toLowerCase(), shown = 0;
      links.forEach(function (a) {
        var hit = !q || a.textContent.toLowerCase().indexOf(q) !== -1;
        a.hidden = !hit;
        if (hit) shown++;
      });
      Array.prototype.forEach.call(menu.querySelectorAll(".c-menu__section"), function (s) {
        s.hidden = !s.querySelector(".c-menu__item:not([hidden])");
      });
      if (none) none.hidden = shown > 0;
    });
    input.addEventListener("keydown", function (e) {
      if (e.key === "Enter") {
        var first = menu.querySelector(".c-menu__item:not([hidden])");
        if (first) first.click();
        e.preventDefault();
      } else if (e.key === "ArrowDown") {
        var f = menu.querySelector(".c-menu__item:not([hidden])");
        if (f) f.focus();
        e.preventDefault();
      } else if (e.key === "Escape") {
        var d = menu.closest("details");
        if (d) { d.open = false; d.querySelector("summary").focus(); }
      }
    });
    var details = menu.closest("details");
    if (details) details.addEventListener("toggle", function () {
      if (details.open) input.focus();
    });
  }

  // A <details> menu closes when the click lands elsewhere, and on Escape.
  document.addEventListener("click", function (e) {
    Array.prototype.forEach.call(document.querySelectorAll("details.c-dropdown[open]"), function (d) {
      if (!d.contains(e.target)) d.open = false;
    });
  });
  document.addEventListener("keydown", function (e) {
    if (e.key !== "Escape") return;
    var d = e.target.closest && e.target.closest("details.c-dropdown[open]");
    if (d) { d.open = false; d.querySelector("summary").focus(); }
  });

  function init(root) {
    Array.prototype.forEach.call(root.querySelectorAll("select.c-input__control"), enhance);
    Array.prototype.forEach.call(root.querySelectorAll('.c-menu[data-menu-search="on"]'), menuSearch);
  }
  document.documentElement.classList.add("js");
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", function () { init(document); });
  else init(document);
  document.addEventListener("htmx:load", function (e) { init(e.detail.elt || document); });
})();
