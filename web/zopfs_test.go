//go:build !sobek

package web

import (
	"strings"
	"testing"
	"time"
)

// opfsRun runs an async script on a page of host's, and gives what it
// returned.
func opfsRun(t *testing.T, dir, host, src string) string {
	t.Helper()
	u := "https://" + host + "/"
	z := scripted(t, &site{pages: map[string]string{u: `<!doctype html><body>`}}, u, func(o *ZeroOptions) { o.StorageDir = dir })
	eval(t, z, `window.res=undefined;(async()=>{var root=await navigator.storage.getDirectory();`+src+`})().then(v=>{res=String(v)},e=>{res=e.name+": "+e.message});1`)
	for i := 0; i < 200; i++ {
		if got := eval(t, z, `res`); got != "undefined" {
			return got
		}
		time.Sleep(10 * time.Millisecond)
		z.Settle(testText, 800, 600, 1e8)
	}
	t.Fatal("no answer")
	return ""
}

// Files kept by a page: on disk they last, in odd names and long, by
// origin; what's written shows once its stream's closed.
func TestPrivateFiles(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("é", 120)
	for name, d := range map[string]string{"disk": dir, "memory": ""} {
		host := "opfs-" + name + ".test"
		if got := opfsRun(t, d, host, `
var f=await root.getFileHandle("A b.TXT",{create:true}),w=await f.createWritable();
await w.write("hello");await w.write({type:"write",position:7,data:new Uint8Array([65,66])});await w.seek(1);await w.write(new Blob(["E"]));
var before=(await f.getFile()).size;await w.close();
var d=await root.getDirectoryHandle("..x",{create:true});await d.getFileHandle("`+long+`",{create:true});await d.getFileHandle("a",{create:true});await d.getFileHandle("A",{create:true});
var x=await f.getFile(),names=[];for await(var [k,h] of root)names.push(k+":"+h.kind);var in2=[];for await(var k2 of d.keys())in2.push(k2.length);
var lock=await f.createWritable(),busy=await f.move("z").catch(e=>e.name);await lock.abort();
return [before,x.type,JSON.stringify(await x.text()),names,in2,busy,await root.resolve(await d.getFileHandle("a")),await d.isSameEntry(structuredClone(d)),(await navigator.storage.estimate()).usage]`); got !=
			`0,text/plain,"hEllo\u0000\u0000AB",..x:directory,A b.TXT:file,1,1,120,NoModificationAllowedError,..x,a,true,9` {
			t.Errorf("%s: %s", name, got)
		}
		for src, want := range map[string]string{
			`await root.getFileHandle("no")`:                                     "NotFoundError: A requested file or directory could not be found at the time an operation was processed.",
			`await root.getFileHandle("a/b",{create:true})`:                      "TypeError: Failed to execute 'getFileHandle' on 'FileSystemDirectoryHandle': Name is not allowed.",
			`await root.getFileHandle("..x")`:                                    "TypeMismatchError: The path supplied exists, but was not an entry of requested type.",
			`await root.removeEntry("..x")`:                                      "InvalidModificationError: The object can not be modified in this way.",
			`return (await(await root.getFileHandle("A b.TXT")).getFile()).size`: "9",
		} {
			if got := opfsRun(t, d, host, src); got != want {
				t.Errorf("%s: %s: %s", name, src, got)
			}
		}
	}
	if got := opfsRun(t, dir, "other.test", `var n=0;for await(var k of root.keys())n++;return n`); got != "0" {
		t.Errorf("another origin's: %s", got)
	}
}

// Workers have access handles, one at a time.
func TestPrivateFileSyncAccess(t *testing.T) {
	if got := opfsRun(t, t.TempDir(), "opfs-sync.test", `
var w=new Worker(URL.createObjectURL(new Blob([`+"`"+`(async()=>{try{
var f=await (await navigator.storage.getDirectory()).getFileHandle("db",{create:true}),h=await f.createSyncAccessHandle();
var again=await f.createSyncAccessHandle().catch(e=>e.name);
var n=h.write(new Uint8Array([1,2,3,4]));h.write(new Uint8Array([9]),{at:6});var b=new Uint8Array(4);var r=h.read(b,{at:4});h.truncate(5);var s=h.getSize();h.flush();h.close();
var gone;try{h.getSize()}catch(e){gone=e.name}
postMessage([again,n,r,[...b],s,gone,typeof FileSystemSyncAccessHandle])}catch(e){postMessage(String(e))}})()`+"`"+`])));
var m=await new Promise(r=>w.onmessage=e=>r(e.data));w.terminate();return JSON.stringify(m)+typeof self.FileSystemSyncAccessHandle`); got !=
		`["NoModificationAllowedError",4,3,[0,0,9,0],5,"InvalidStateError","function"]undefined` {
		t.Error(got)
	}
}
