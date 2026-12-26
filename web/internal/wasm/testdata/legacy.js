// Random modules with the first exception instructions (try, catch, delegate), and what
// V8 makes of them, a JSON line each: node legacy.js SEED COUNT (TestLegacyExceptions).
const [,, seedArg, nArg] = process.argv;
let seed = +seedArg;
const rnd = n => { seed = (Math.imul(seed, 1103515245) + 12345) >>> 0; return ((seed >>> 8) % n); };
const u = v => { const o=[]; do { let c=v&127; v>>>=7; if(v) c|=128; o.push(c);} while(v); return o; };
const s = v => { const o=[]; for(;;){ let c=v&127; v>>=7; if((v===0&&!(c&64))||(v===-1&&(c&64))){o.push(c);return o;} o.push(c|128);} };
const vec = a => [...u(a.length), ...a.flat()];
const sec = (id, b) => [id, ...u(b.length), ...b];
const I=0x7f, L=0x7e;
// types: 0 ()->(), 1 (i32)->(), 2 (i64 i32)->(), 3 (i32)->i32, 4 (i32)->(i32 i32), 5 (i32 i32)->i32
const types=[[[],[]],[[I],[]],[[L,I],[]],[[I],[I]],[[I],[I,I]],[[I,I],[I]]];
const tagT=[0,1,2];  // tags' types
const NF=4;          // functions 1..NF, each type 3; import 0: h(i32) type 1
// Locals: 0 param, 1..3 i32 scratch, 4 i64.
function body(fi) {
  let budget = 30 + rnd(50);
  const labels = []; // {kind, catching, arity: value types a branch takes}
  const out = [];
  const e = (...b) => out.push(...b);
  const small = () => e(0x41, ...s(rnd(200)-100));
  function value(d) { // leaves an i32
    budget--;
    const k = budget<0||d>5 ? rnd(2) : rnd(12);
    if (k===0) return small();
    if (k===1) return e(0x20, rnd(4));
    if (k<4) { value(d+1); value(d+1); return e([0x6a,0x6b,0x73,0x71][rnd(4)]); }
    if (k===4) { small(); return e(0x22, 1+rnd(3)); }
    if (k===5 && fi<NF) { value(d+1); return e(0x10, ...u(fi+1+rnd(NF-fi))); }
    if (k===6) return block(0x02,[I],d);
    if (k===7) { value(d+1); return blockP(d); }
    return tryIt([I],d);
  }
  function blockP(d) { // a try or block of type 3: (i32)->i32, param on the stack
    const isTry = rnd(3)>0;
    return isTry ? tryIt([I],d,true) : (()=>{ e(0x02,3); labels.push({k:'b',a:[I]}); e(0x21,1+rnd(3)); stmts(d+1); value(d+1); labels.pop(); e(0x0b); })();
  }
  function block(op, res, d) {
    e(op, res.length?I:0x40); labels.push({k:'b',a:op===3?[]:res}); stmts(d+1); if(res.length) value(d+1); labels.pop(); e(0x0b);
  }
  function tryIt(res, d, param) {
    e(0x06, param?3:res.length?I:0x40);
    const l={k:'t',a:res,catching:false}; labels.push(l);
    if (param) e(0x21,1+rnd(3));
    stmts(d+1); if(res.length) value(d+1);
    if (rnd(4)===0) { labels.pop(); e(0x18, ...u(rnd(labels.length))); return; }
    l.catching=true;
    const n=rnd(3), all=rnd(2)||n===0&&rnd(3);
    for (let i=0;i<n;i++) {
      const t=rnd(3); e(0x07,t);
      if (t===1) e(0x21,1+rnd(3));
      if (t===2) { e(0x21,1+rnd(3)); e(0x21,4); e(0x20,4,0xa7,0x21,1+rnd(3)); }
      stmts(d+1); if(res.length) value(d+1);
    }
    if (all) { e(0x19); stmts(d+1); if(res.length) value(d+1); }
    if (!n&&!all) l.catching=false;
    labels.pop(); e(0x0b);
  }
  function stmts(d) { for (let n=rnd(4); n>0; n--) stmt(d); }
  function stmt(d) {
    budget--;
    if (budget<0||d>6) { small(); return e(0x21,1+rnd(3)); }
    switch (rnd(15)) {
    case 0: case 1: value(d+1); return e(0x21, 1+rnd(3));
    case 2: value(d+1); return e(0x10,0);                         // the host: may throw
    case 3: value(d+1); e(0x04,0x40); labels.push({k:'b',a:[]}); stmts(d+1); if(rnd(2)){e(0x05);stmts(d+1);} labels.pop(); return e(0x0b);
    case 4: case 5: return tryIt([],d);
    case 6: return block(0x02,[],d);
    case 7: { // conditional branch
      const i=rnd(labels.length), l=labels[labels.length-1-i]; if (l.loop) return;
      if (l.a.length) { value(d+1); value(d+1); e(0x0d,...u(i)); return e(0x1a); }
      value(d+1); return e(0x0d,...u(i)); }
    case 8: { // br_table under an if
      const c=[]; labels.forEach((l,i)=>{ if(!l.a.length) c.push(labels.length-1-i); }); if(!c.length) return;
      value(d+1); e(0x04,0x40); value(d+1); const p=()=>u(c[rnd(c.length)]+1); e(0x0e,2,...p(),...p(),...p()); return e(0x0b); }
    case 9: case 10: case 11: { // throw, under an if
      value(d+1); e(0x04,0x40); const t=rnd(3); if(t===2){e(0x42,...s(rnd(99)));} if(t) value(d+1); e(0x08,t); return e(0x0b); }
    case 12: case 13: { // rethrow, under an if
      const c=[]; labels.forEach((l,i)=>{ if(l.k==='t'&&l.catching) c.push(labels.length-1-i); }); if(!c.length) return;
      value(d+1); e(0x04,0x40); e(0x09,...u(c[rnd(c.length)]+1)); return e(0x0b); }
    case 14: value(d+1); e(0x04,0x40); value(d+1); e(0x0f); return e(0x0b);
    }
  }
  labels.push({k:'f',a:[I]});
  stmts(0); value(0); e(0x20,1,0x6a,0x20,2,0x73,0x20,3,0x6a);
  labels.pop(); e(0x0b);
  const b=[2,3,I,1,L,...out];
  return [...u(b.length),...b];
}
const out=[];
for (let k=0;k<+nArg;k++) {
  const mod=[0,97,115,109,1,0,0,0,
    ...sec(1,vec(types.map(([p,r])=>[0x60,...u(p.length),...p,...u(r.length),...r]))),
    ...sec(2,vec([[1,109,1,104,0,1]])),
    ...sec(3,vec(Array(NF).fill([3]))),
    ...sec(13,vec(tagT.map(t=>[0,t]))),
    ...sec(7,vec([[1,102,0,1],[1,97,4,0],[1,98,4,1],[1,99,4,2]])),
    ...sec(10,vec(Array.from({length:NF},(_, i)=>body(i+1))))];
  const b=new Uint8Array(mod); let m;
  try { m=new WebAssembly.Module(b); } catch(x) { out.push(JSON.stringify({m:Buffer.from(b).toString('base64'),bad:x.message})); continue; }
  let log=[], calls=0, inst;
  const names=['a','b','c'];
  const h=x=>{ log.push(x); if(++calls>3000) throw new Error('stop'); const t=((x%7)+7)%7;
    if(t===1) throw new Error('js'+x); if(t===2) throw new WebAssembly.Exception(inst.exports.b,[x]); };
  inst=new WebAssembly.Instance(m,{m:{h}});
  const res=[];
  for (const a of [0,1,-3,17]) {
    log=[];calls=0; let r;
    try { r='='+inst.exports.f(a); } catch(x) {
      if (x instanceof WebAssembly.Exception) { const t=names.findIndex(n=>x.is(inst.exports[n])); r='x'+t; if(t===1) r+=','+x.getArg(inst.exports.b,0); if(t===2) r+=','+x.getArg(inst.exports.c,0)+','+x.getArg(inst.exports.c,1); }
      else r='!'+x.message; }
    let hsh=0; for(const x of log) hsh=(Math.imul(hsh,31)+x)|0;
    res.push(r+'#'+log.length+'#'+hsh);
  }
  out.push(JSON.stringify({m:Buffer.from(b).toString('base64'),r:res}));
}
require('fs').writeSync(1,out.join('\n')+'\n');
