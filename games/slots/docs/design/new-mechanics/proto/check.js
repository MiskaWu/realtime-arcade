const {sha256,hex,keyOf,drawer}=require('./prf.js');
const M=require('./mech.js');
// 0) 亂數：第二款規格 §10 的測試向量（K 與序號 0、1、927 的停點）
{
  const K=keyOf('000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f','player-seed-01');
  const wantK='dc8d33d3fafc78cd8ed9339ce7e3d9dcac0cbbca01011299c8886538abeddfb3';
  const want={0:[12,14,24,6,11],1:[2,7,12,14,25],927:[6,5,5,8,7]};
  let ok=hex(K)===wantK;
  for(const [n,st] of Object.entries(want)){const d=drawer(K,Number(n));const got=st.map(()=>d.draw(30));if(got.join()!==st.join())ok=false}
  console.log('規格測試向量（K、序號 0／1／927 的停點）',ok?'全部相符':'不符');
  if(!ok)process.exitCode=1;
}
// 1) 連消：窮舉 30^5 個停點，總贏分要等於 Go 的精確值 19253263/20250000 × 25 × 30^5
const t0=Date.now();let sum=0,sumBase=0,maxK=0;
const fake=st=>{let i=0;return{n:0,draw:()=>st[i++]}};
for(let a=0;a<30;a++)for(let b=0;b<30;b++)for(let c=0;c<30;c++)for(let e=0;e<30;e++)for(let f=0;f<30;f++){
  const r=M.playCascade(fake([a,b,c,e,f]));sum+=r.base;if(r.cascades>maxK)maxK=r.cascades;
}
const want=19253263/20250000*25*24300000;
console.log('連消窮舉 Σ贏分',sum,'應為',want,sum===Math.round(want)?'相符':'不符','最多判獎',maxK,'耗時',(Date.now()-t0)/1000,'秒');
// 2) 鎖定重轉與收集條：真實抽樣路徑的蒙地卡羅
const K=keyOf('000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f','player-seed-01');
const N=300000;let h=0,hs=0,trig=0,m=0,ms=0,fills=0,meter=0;
for(let n=0;n<N;n++){
  const r=M.playHold(drawer(K,n));h+=r.total;hs+=r.total*r.total;if(r.trigger)trig++;
  const q=M.playMeter(drawer(K,n),meter);meter=q.after;m+=q.total;ms+=q.total*q.total;if(q.filled)fills++;
}
const z=(mean,exact,sd,n)=>((mean-exact)/(sd/Math.sqrt(n))).toFixed(2);
const hm=h/N,hsd=Math.sqrt(hs/N-hm*hm),pt=2917/253125;
console.log('鎖定重轉 RTP',(hm*100).toFixed(3)+'%','精確 96.0665%','z',z(hm,0.960665,hsd,N),'觸發',trig,'期望',(pt*N).toFixed(1),'z',((trig-pt*N)/Math.sqrt(N*pt*(1-pt))).toFixed(2));
const mm=m/N,msd=Math.sqrt(ms/N-mm*mm);
console.log('收集條 RTP',(mm*100).toFixed(3)+'%','精確 96.0985%','z',z(mm,0.960985,msd,N),'發獎',fills,'期望約',(N/30).toFixed(1));
