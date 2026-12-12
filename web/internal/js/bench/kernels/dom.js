// Host-binding calls: walk a host object tree (see host.go), read and
// write attributes, as DOM-walking page scripts do.
function run(n) {
  let sum = 0;
  for (let r = 0; r < n; r++) {
    for (let sec = document.root.firstChild; sec !== null; sec = sec.nextSibling) {
      for (let el = sec.firstChild; el !== null; el = el.nextSibling) {
        if (el.tagName === "div" && el.getAttribute("class") === "item") {
          sum += el.getAttribute("id").length;
          el.setAttribute("data-seen", r);
        }
      }
    }
  }
  return sum * 10 + n;
}
