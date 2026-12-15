// 三種玩法的規則（純函式），和 main.go 的試算同一套數值。提案頁原樣貼進 <script id="logic">。
const STRIPS=["K O R O B D D D A C K Q K E J B O A O R K J Q E K B A C Q J","W R B E A K D D D O Q O A C R E J W Q O A O J R E B C K Q J","W R O E O K D D D J Q B A K R C J W O B O K J R E B A C Q J","W R B O A O D D D J W B C Q K R E J B A K W J R C B A O K O","R B O K O D D D Q J C B A R Q E J K B A Q J C R E B O K O J"].map(s=>s.split(' '));
const PAYING='DREBAKQJ'.split('');
const PAYS={D:[20,75,300],R:[15,45,150],E:[10,30,90],B:[8,20,60],A:[4,10,40],K:[4,9,30],Q:[3,8,25],J:[2,6,20]};
const UNITS=25,COIN_VALUES=[1,1,1,2,2,2,3,3,4,6],CELL_LEN=12,GRAND=100,TRIGGER=6;
const LADDER=[1,3,6,12,24,48],METER_N=30,PRIZES=[3,4,5,6,8,10,10,12,15,24];
// 盤面：cells[i]，i = 輪 × 3 + 列（第 1 輪由上到下，再第 2 輪…）
const spinStops=d=>[0,1,2,3,4].map(r=>d.draw(30,`第 ${r+1} 輪停點`));
const windowOf=stops=>{const c=[];stops.forEach((s,r)=>{for(let y=0;y<3;y++)c.push(STRIPS[r][(s+y)%30])});return c};
// 路數判獎：贏分（線注倍數）、中獎格、每一筆
function ways(cells){
  let total=0;const hit=new Set(),wins=[];
  for(const s of PAYING){
    let n=0,prod=1;const m=[];
    for(let r=0;r<5;r++){let c=0;for(let y=0;y<3;y++){const v=cells[r*3+y];if(v===s||v==='W'){c++;m.push(r*3+y)}}if(!c)break;n++;prod*=c}
    if(n>=3){const pay=PAYS[s][n-3]*prod;total+=pay;wins.push({s,n,ways:prod,pay});m.filter(i=>Math.floor(i/3)<n).forEach(i=>hit.add(i))}
  }
  return{total,hit,wins};
}
// 鎖定重轉：基本局路數＋礦石；6 顆以上觸發，3 次重轉、新礦石重設為 3，15 格全滿另加 GRAND
function playHold(d){
  const stops=spinStops(d),cells=windowOf(stops),base=ways(cells),val={};
  cells.forEach((s,i)=>{if(s==='O')val[i]=COIN_VALUES[d.draw(COIN_VALUES.length,`第 ${(i/3|0)+1} 輪第 ${i%3+1} 列礦石的值`)]});
  const coins=Object.keys(val).length;
  const steps=[{kind:'stop',cells:cells.slice(),val:{...val},hit:[...base.hit],wins:base.wins,draws:d.n,coins}];
  let feature=0,full=false;
  if(coins>=TRIGGER){
    const lock={...val};let left=3,round=0;
    while(left>0&&Object.keys(lock).length<15){
      round++;const fresh=[];
      for(let i=0;i<15;i++){if(i in lock)continue;if(d.draw(CELL_LEN,`重轉 ${round}：第 ${(i/3|0)+1} 輪第 ${i%3+1} 列`)===0){lock[i]=COIN_VALUES[d.draw(COIN_VALUES.length,`重轉 ${round}：新礦石的值`)];fresh.push(i)}}
      left=fresh.length?3:left-1;
      steps.push({kind:'respin',round,lock:{...lock},fresh,left,draws:d.n});
    }
    full=Object.keys(lock).length===15;
    feature=Object.values(lock).reduce((a,b)=>a+b,0)+(full?GRAND:0);
    steps.push({kind:'collect',lock:{...lock},full,feature,draws:d.n});
  }
  return{stops,steps,base:base.total,feature,trigger:coins>=TRIGGER,full,total:base.total/UNITS+feature};
}
// 連消掉落＋倍數軌：中獎格消除，同一輪上方的格往下掉、空位由輪帶接著補（停點往上挪），不另抽亂數
function playCascade(d){
  const stops=spinStops(d),top=stops.slice();let cells=windowOf(stops);
  const steps=[];let total=0,k=0;
  for(;;){
    const w=ways(cells),mul=LADDER[Math.min(k,LADDER.length-1)];
    if(!w.total){steps.push({kind:'end',cells:cells.slice(),k,draws:d.n});break}
    total+=w.total*mul;
    steps.push({kind:'win',cells:cells.slice(),hit:[...w.hit],wins:w.wins,mul,pay:w.total*mul,k,draws:d.n});
    const next=[],fresh=[];
    for(let r=0;r<5;r++){
      const keep=[];let gone=0;for(let y=0;y<3;y++){const i=r*3+y;if(w.hit.has(i))gone++;else keep.push(cells[i])}
      top[r]=((top[r]-gone)%30+30)%30;
      for(let j=0;j<gone;j++){next.push(STRIPS[r][(top[r]+j)%30]);fresh.push(r*3+j)}
      next.push(...keep);
    }
    cells=next;k++;
    steps.push({kind:'drop',cells:cells.slice(),fresh,top:top.slice(),k,draws:d.n});
    if(k>50)throw new Error('連消超過上限');
  }
  return{stops,steps,base:total,total:total/UNITS,cascades:k};
}
// 跨局收集條：before 是這一局開始時這個押注的格數（公開輸入，不在種子裡）
function playMeter(d,before){
  const stops=spinStops(d),cells=windowOf(stops),base=ways(cells);
  const carts=cells.reduce((a,s,i)=>s==='C'?a.concat(i):a,[]);
  let m=before+carts.length,prize=0;const filled=m>=METER_N;
  if(filled){prize=PRIZES[d.draw(PRIZES.length,'收集條滿了：礦車獎')];m-=METER_N}
  const steps=[{kind:'stop',cells,hit:[...base.hit],wins:base.wins,carts,draws:5},{kind:'meter',before,carts:carts.length,after:m,filled,prize,draws:d.n}];
  return{stops,steps,base:base.total,before,after:m,filled,prize,total:base.total/UNITS+prize};
}
if(typeof module!=='undefined')module.exports={STRIPS,ways,windowOf,playHold,playCascade,playMeter,UNITS,METER_N};
