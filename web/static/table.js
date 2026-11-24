// Bulk selection (components.BulkAll): the header's box ticks every row of its table, and shows
// "some" when only part of them is ticked. Everything else about bulk selection works without it.
document.addEventListener("change", function (e) {
  var box = e.target;
  if (!box.classList || !box.classList.contains("c-bulk__box")) return;
  var form = box.getAttribute("form");
  var rows = document.querySelectorAll('.c-bulk__check[form="' + form + '"]');
  var all = document.querySelector('.c-bulk__all[form="' + form + '"]');
  if (box === all) {
    rows.forEach(function (r) { r.checked = all.checked; });
    return;
  }
  if (!all) return;
  var on = 0;
  rows.forEach(function (r) { if (r.checked) on++; });
  all.checked = on > 0 && on === rows.length;
  all.indeterminate = on > 0 && on < rows.length;
});
// Clear (a reset button) unticks the header box too.
document.addEventListener("reset", function (e) {
  var all = document.querySelector('.c-bulk__all[form="' + e.target.id + '"]');
  if (all) { all.checked = false; all.indeterminate = false; }
});
