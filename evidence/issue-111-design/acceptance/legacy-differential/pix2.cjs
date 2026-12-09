const { chromium } = require("/projects/sandbox/work/node_modules/playwright"); const fs=require("fs");
(async()=>{const b=await chromium.launch({args:["--no-sandbox"]});const p=await b.newPage();
for (const f of fs.readdirSync("base").filter(f=>f.endsWith(".png")).sort()){
 const A=fs.readFileSync("base/"+f).toString("base64"),B=fs.readFileSync("final/"+f).toString("base64");
 const n=await p.evaluate(async([a,b])=>{const load=s=>new Promise(r=>{const i=new Image();i.onload=()=>r(i);i.src="data:image/png;base64,"+s});const[x,y]=await Promise.all([load(a),load(b)]);
 const c=document.createElement("canvas");c.width=x.width;c.height=x.height;const g=c.getContext("2d");g.drawImage(x,0,0);const d1=g.getImageData(0,0,c.width,c.height).data;g.clearRect(0,0,c.width,c.height);g.drawImage(y,0,0);const d2=g.getImageData(0,0,c.width,c.height).data;
 let n=0;for(let i=0;i<d1.length;i+=4){if(Math.max(Math.abs(d1[i]-d2[i]),Math.abs(d1[i+1]-d2[i+1]),Math.abs(d1[i+2]-d2[i+2]))>24)n++}return n},[A,B]);
 const ja=JSON.parse(fs.readFileSync("base/"+f.replace(".png",".json"))), jb=JSON.parse(fs.readFileSync("final/"+f.replace(".png",".json")));
 const norm=c=>c.filter(x=>!/enhanced-map-capability|map-preview-config|map-estimate|\/local\/maps\//.test(x));
 console.log(f, "pixels", n, "ids", JSON.stringify(ja.ids.sort())===JSON.stringify(jb.ids.sort())?"same":"diff", "text", JSON.stringify(ja.text)===JSON.stringify(jb.text)?"same":"diff", "calls", JSON.stringify(norm(ja.calls))===JSON.stringify(norm(jb.calls))?"same":"diff");}
await b.close()})();
