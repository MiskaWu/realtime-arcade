// 示意頁用的 SHA-256 與 game-rules §4 的抽樣（同步版）。這一段會原樣貼進提案頁。
const K32=new Uint32Array([0x428a2f98,0x71374491,0xb5c0fbcf,0xe9b5dba5,0x3956c25b,0x59f111f1,0x923f82a4,0xab1c5ed5,0xd807aa98,0x12835b01,0x243185be,0x550c7dc3,0x72be5d74,0x80deb1fe,0x9bdc06a7,0xc19bf174,0xe49b69c1,0xefbe4786,0x0fc19dc6,0x240ca1cc,0x2de92c6f,0x4a7484aa,0x5cb0a9dc,0x76f988da,0x983e5152,0xa831c66d,0xb00327c8,0xbf597fc7,0xc6e00bf3,0xd5a79147,0x06ca6351,0x14292967,0x27b70a85,0x2e1b2138,0x4d2c6dfc,0x53380d13,0x650a7354,0x766a0abb,0x81c2c92e,0x92722c85,0xa2bfe8a1,0xa81a664b,0xc24b8b70,0xc76c51a3,0xd192e819,0xd6990624,0xf40e3585,0x106aa070,0x19a4c116,0x1e376c08,0x2748774c,0x34b0bcb5,0x391c0cb3,0x4ed8aa4a,0x5b9cca4f,0x682e6ff3,0x748f82ee,0x78a5636f,0x84c87814,0x8cc70208,0x90befffa,0xa4506ceb,0xbef9a3f7,0xc67178f2]);
function sha256(msg){
  const n=msg.length,l=((n+9+63)>>6)<<6,b=new Uint8Array(l);b.set(msg);b[n]=0x80;
  const dv=new DataView(b.buffer);dv.setUint32(l-4,n*8);dv.setUint32(l-8,Math.floor(n/0x20000000));
  const h=new Uint32Array([0x6a09e667,0xbb67ae85,0x3c6ef372,0xa54ff53a,0x510e527f,0x9b05688c,0x1f83d9ab,0x5be0cd19]),w=new Uint32Array(64);
  const r=(x,k)=>(x>>>k)|(x<<(32-k));
  for(let o=0;o<l;o+=64){
    for(let i=0;i<16;i++)w[i]=dv.getUint32(o+i*4);
    for(let i=16;i<64;i++){const a=w[i-15],c=w[i-2];w[i]=(w[i-16]+(r(a,7)^r(a,18)^(a>>>3))+w[i-7]+(r(c,17)^r(c,19)^(c>>>10)))|0}
    let[A,B,C,D,E,F,G,H]=h;
    for(let i=0;i<64;i++){const t1=(H+(r(E,6)^r(E,11)^r(E,25))+((E&F)^(~E&G))+K32[i]+w[i])|0,t2=((r(A,2)^r(A,13)^r(A,22))+((A&B)^(A&C)^(B&C)))|0;H=G;G=F;F=E;E=(D+t1)|0;D=C;C=B;B=A;A=(t1+t2)|0}
    h[0]+=A;h[1]+=B;h[2]+=C;h[3]+=D;h[4]+=E;h[5]+=F;h[6]+=G;h[7]+=H;
  }
  const out=new Uint8Array(32),ov=new DataView(out.buffer);h.forEach((x,i)=>ov.setUint32(i*4,x));return out;
}
const hex=u=>Array.from(u,x=>x.toString(16).padStart(2,'0')).join('');
const unhex=s=>Uint8Array.from(s.match(/../g),x=>parseInt(x,16));
const ascii=s=>Uint8Array.from(s,c=>c.charCodeAt(0));
const cat=(...a)=>{const o=new Uint8Array(a.reduce((s,x)=>s+x.length,0));let p=0;for(const x of a){o.set(x,p);p+=x.length}return o};
// K = SHA-256("slots/v1" ‖ server_seed ‖ client_seed)
const keyOf=(server,client)=>sha256(cat(ascii('slots/v1'),unhex(server),ascii(client)));
// 一局的抽樣器：draw 從 0 起；每次記下 u 與結果，示意頁拿來列出「第幾次抽樣」
function drawer(K,nonce){
  const log=[];let d=0;const TWO64=1n<<64n;
  return{log,get n(){return d},draw(n,why){
    const N=BigInt(n),rem=TWO64%N;
    for(;;){
      const c=new Uint8Array(8),cv=new DataView(c.buffer);
      cv.setUint32(0,Math.floor(nonce/65536));cv.setUint16(4,nonce%65536);cv.setUint16(6,d);
      const u=new DataView(sha256(cat(K,Uint8Array.of(1),c)).buffer).getBigUint64(0);
      const i=d++;
      if(rem!==0n&&u>=TWO64-rem){log.push({i,u,n,why,rej:true});continue}
      const v=Number(u%N);log.push({i,u,n,v,why});return v;
    }
  }};
}
if(typeof module!=='undefined')module.exports={sha256,hex,keyOf,drawer};
