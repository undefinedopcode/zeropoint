package web

import "testing"

// IndexedDB: a database made in an upgrade, records put and read back
// (keys of each type in their order, values as clones), an index and
// cursors over it, a transaction aborted (its changes undone), and the
// errors the spec gives.
func TestIndexedDB(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
var log = [], done = false;
function threw(f) { try { f(); return "none"; } catch (e) { return e.name; } }
var del = indexedDB.deleteDatabase("t");
var open = indexedDB.open("t", 2);
open.onupgradeneeded = function (e) {
  var db = open.result;
  log.push("upgrade:" + e.oldVersion + ">" + e.newVersion + ":" + (open.transaction.mode));
  var s = db.createObjectStore("s", { keyPath: "id", autoIncrement: true });
  s.createIndex("by", "tag");
  s.put({ tag: "b", n: 1 });
  s.put({ tag: "a", n: 2 });
  s.put({ tag: "b", n: 3, id: 10 });
  var o = db.createObjectStore("o");
  [3, "x", new Date(5), [1, 2], -1, "ab", [1]].forEach(function (k, i) { o.put(i, k); });
  log.push("dup:" + threw(function () { db.createObjectStore("s"); }));
};
open.onsuccess = function () {
  var db = open.result;
  log.push("names:" + Array.from(db.objectStoreNames).join(",") + ":" + db.version);
  var tx = db.transaction(["s", "o"], "readwrite");
  var s = tx.objectStore("s");
  s.get(2).onsuccess = function (e) { log.push("gen:" + (e.target.result && e.target.result.n)); };
  s.index("by").getAll("b").onsuccess = function (e) { log.push("index:" + e.target.result.map(function (v) { return v.n; }).join(",")); };
  tx.objectStore("o").getAllKeys().onsuccess = function (e) { log.push("keys:" + JSON.stringify(e.target.result)); };
  var seen = [];
  s.index("by").openCursor(null, "prev").onsuccess = function (e) {
    var c = e.target.result;
    if (c) { seen.push(c.key + c.primaryKey); c.continue(); } else log.push("cursor:" + seen.join(","));
  };
  log.push("ro:" + threw(function () { db.transaction("s").objectStore("s").put({}); }));
  log.push("inline:" + threw(function () { s.put({}, 1); }));
  log.push("key:" + threw(function () { s.get({}); }));
  tx.oncomplete = function () {
    log.push("complete");
    setTimeout(function () {
      log.push("inactive:" + threw(function () { s.get(1); }));
      var t2 = db.transaction("o", "readwrite");
      t2.objectStore("o").put("gone", 99);
      t2.abort();
      t2.onabort = function () {
        db.transaction("o").objectStore("o").count().onsuccess = function (e) {
          log.push("count:" + e.target.result);
          log.push("cmp:" + indexedDB.cmp([1], "a") + indexedDB.cmp("a", 1));
          done = true;
        };
      };
    }, 0);
  };
};
</script>`), "https://e.com/")
	waitJS(t, z, `done`)
	got := eval(t, z, `log.join(" | ")`)
	want := `upgrade:0>2:versionchange | dup:ConstraintError | names:o,s:2 | ro:ReadOnlyError | inline:DataError | key:DataError | gen:2 | index:1,3 | keys:[-1,3,"1970-01-01T00:00:00.005Z","ab","x",[1],[1,2]] | cursor:b10,b1,a2 | complete | inactive:TransactionInactiveError | count:7 | cmp:11`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
