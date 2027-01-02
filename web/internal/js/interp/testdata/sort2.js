let seed=7;const R=n=>(seed=(seed*48271)%2147483647)%n,L=[];
function go(name,ks,cmp){const a=ks.map((k,i)=>({k,i}));let h=0,c=0;const mix=v=>h=(h*31+v)%1000003;
a.sort((x,y)=>{c++;mix(x.i*7+y.i);return cmp(x.k,y.k)});for(const x of a)mix(x.i);L.push(name+":"+ks.length+":"+c+":"+h)}
const num=(a,b)=>a-b;
for(const n of[17,20,40,64,90,150,400,2100]){
 const A=f=>Array.from({length:n},(_,i)=>f(i));
 go("same",A(()=>1),num);go("steps-down",A(i=>-(i>>2)),num);go("steps-up",A(i=>i>>2),num);
 go("eq-then-down",A(i=>i<5?0:-i),num);go("down-eq-down",A(i=>i<4?-i:i<9?-4:-i),num);go("down-eq-up",A(i=>i<4?-i:i<9?-4:i),num);go("up-eq-down",A(i=>i<6?i:i<9?5:-i),num);go("eq-up",A(i=>i<5?0:i),num);
 go("saw",A(i=>i%7),num);go("sawdown",A(i=>-i%13),num);go("blocks",A(i=>(i/37|0)%3*1000+i%37),num);go("pipe",A(i=>i<n/2?i:n-i),num);
 go("bool",A(()=>R(100)),(a,b)=>a>b);go("boolrev",A(()=>R(100)),(a,b)=>a<b);go("always-1",A(()=>R(100)),()=>-1);go("always1",A(()=>R(100)),()=>1);go("nonsense",A(()=>R(100)),()=>R(3)-1);go("nan",A(()=>R(100)),(a,b)=>R(4)?a-b:NaN);
 let s="";const o=A(()=>({toString(){s+=".";return "k"+this.v},v:R(50)}));o.sort();L.push("objs:"+n+":"+s.length+":"+o.map(x=>x.v).join("").length);
 L.push("dflt:"+n+":"+A(i=>i%5?R(3000)/8:i%3?"s"+R(9):[null,undefined,true,-0,R(99)+1e21][i%5]).sort().join().split("").reduce((h,c)=>(h*31+c.charCodeAt())%1000003,0));
}
const big=[];for(let i=0;i<20;i++){const t=Float64Array.from({length:30+i*9},()=>R(50));let h=0,c=0;t.sort((a,b)=>{c++;h=(h*31+a*7+b)%1000003;return a-b});big.push(c+"/"+h)}L.push("typed:"+big.join());
L.join("\n")
