// A hash of every question asked and of the result, for many lists.
let seed=1;const R=n=>(seed=(seed*48271)%2147483647)%n,L=[];
function one(n,kind){const a=Array.from({length:n},(_,i)=>({k:kind==0?R(n*4):kind==1?R(5):kind==2?i:kind==3?n-i:kind==4?(i%40<30?i:R(n)):(R(9)?i:R(n)),i}));
let h=0,c=0;const mix=v=>h=(h*31+v)%1000003;const odd=kind==1&&n%3==0;
a.sort((x,y)=>{c++;mix(x.i*7+y.i);return odd?R(3)-1:x.k-y.k});for(const x of a)mix(x.i);return n+":"+kind+":"+c+":"+h}
for(const n of[2,3,5,10,31,32,33,63,64,65,100,127,128,200,500,1000,3000])for(let k=0;k<6;k++)L.push(one(n,k));
L.join("\n")
