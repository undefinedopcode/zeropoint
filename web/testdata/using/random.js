// Random functions with using declarations among loops, tries, switches,
// returns, yields and awaits, and what each does. random.txt is what V8
// (node 26) makes of main(7, 400):
//	node -e "$(cat random.js);main(7,400).then(r=>console.log(r.join('\n')))"
// (None has a closure: V8 disposes of a for's using twice if there's one in its body.)
function rng(s){return()=>{s=Math.imul(s^s>>>15,1|s);s^=s+Math.imul(s^s>>>7,61|s);return((s^s>>>14)>>>0)/4294967296}}
var log,n;
class E extends Error{constructor(m){super(m)}}
function show(e){return typeof SuppressedError=='function'&&e instanceof SuppressedError?'S('+show(e.error)+','+show(e.suppressed)+')':e instanceof E?e.message:String(e).slice(0,60)}
function L(x){log.push(x);if(log.length>400)throw new E('long')}
function mk(k,i){switch(k){case 0:return null;case 1:return{[Symbol.dispose](){L('d'+i)}};case 2:return{[Symbol.dispose](){L('D'+i);throw new E('t'+i)}};
 case 3:return{async[Symbol.asyncDispose](){L('a'+i);await 0;L('b'+i)}};case 4:return{async[Symbol.asyncDispose](){L('A'+i);await 0;throw new E('u'+i)}};case 5:return{[Symbol.asyncDispose](){L('c'+i);throw new E('v'+i)}};case 6:return 5}}
function gen(R,kind){ // kind 0 fn,1 async,2 gen,3 asyncgen
 var id=0,r=k=>Math.floor(R()*k),as=kind&1;
 function decl(){var a=as&&R()<.5,k=R()<.04?6:a?[0,1,2,3,3,4,5][r(7)]:[0,1,1,2][r(4)];var i=++id;return[(a?'await ':'')+'using',`x${i}=mk(${k},${i})`]}
 function stmts(d,c){var s='';for(var i=0,m=1+r(4);i<m;i++)s+=st(d,c);return s}
 function st(d,c){var i=++id;switch(r(d>0?15:7)){
 case 0:case 1:{var q=decl();return c.sw?`L(${i});`:q.join(' ')+';'}
 case 2:return `L(${i});`;
 case 3:return R()<.4?`if(n++%3==1)throw new E('e${i}');`:`L(${i});`;
 case 4:return c.loop?`if(n++%2)${R()<.5?'break':'continue'}${c.labels.length&&R()<.5?' '+c.labels[r(c.labels.length)]:''};`:`L('n'+n);`;
 case 5:return `if(n++%4==2)return ${i};`;
 case 6:return kind==0?`L(${i});`:kind==1?`L(await ${i});`:`L('y'+(yield ${i}));`;
 case 7:case 8:return `{${stmts(d-1,{...c,sw:0})}}`;
 case 9:return `try{${stmts(d-1,{...c,sw:0})}}catch(e){L(show(e));${stmts(d-1,{...c,sw:0})}}`;
 case 10:return `try{${stmts(d-1,{...c,sw:0})}}finally{${stmts(d-1,{...c,sw:0})}}`;
 case 11:{var l='l'+i;return `${l}:for(let k=0;k<3;k++){L('.');${stmts(d-1,{loop:1,labels:[...c.labels,l]})}}`}
 case 12:{var l='l'+i,q=decl();return `${l}:for(${q[0]} of${i} of [mk(${r(3)},'p${i}'),mk(${as&&q[0][0]=='a'?r(6):r(3)},'q${i}')]){${stmts(d-1,{loop:1,labels:[...c.labels,l]})}}`}
 case 13:{var q=decl();return `for(${q.join(' ')},j${i}=null;L('.')||n++%4;){${stmts(d-1,{loop:1,labels:c.labels})}}`}
 case 14:return `switch(n%3){case 0:${stmts(d-1,{...c,loop:c.loop,sw:1})}case 1:{${stmts(d-1,{...c,sw:0})}}}`;
 case 15:return `{let f${i}=()=>[${i},typeof f${i}];${stmts(d-1,{...c,sw:0})}L(f${i}().join())}`;
 case 16:return `for(const z of(function*(){try{yield 1;yield 2}finally{L('fin${i}')}})()){${stmts(d-1,{loop:1,labels:c.labels})}}`;
 }}
 return ['function','async function','function*','async function*'][kind]+` f(){${stmts(4,{loop:0,labels:[]})}return 'end'}`}
async function main(seed,count){var out=[];for(var t=0;t<count;t++){var R=rng(seed*100003+t),kind=t%4,src=gen(R,kind),f;log=[];n=t%5;
 try{f=(0,eval)('('+src+')')}catch(e){out.push(t+' '+e.name);continue}
 try{if(kind==0)L('r'+f());else if(kind==1)L('r'+await f());else{var g=f(),mode=t%3,c=0;for(;;){var x=mode==1&&c==2?g.return('R'):mode==2&&c==2?g.throw(new E('T')):g.next(c);x=await x;L('v'+x.value);if(x.done)break;if(++c>8){L(show((await g.return('Q')).value));break}}}}catch(e){log.push('X'+show(e))}
 await 0;out.push(t+' '+log.join(' '))}
 return out}
