package main

// eventPage is the whole visitor experience: one self-contained document, no
// CDN, no build step, no account. It reads its slug from the address, asks
// /api/info what is allowed, and shows only what that allows.
//
// NOTE: this is a Go raw string, so the JavaScript below must not use
// backticks; it concatenates strings instead.
const eventPage = `<!doctype html>
<html lang="fr">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<meta name="robots" content="noindex,nofollow">
<title>Photos</title>
<style>
:root{--bg:#f6f5f2;--fg:#1c1b19;--mut:#78756e;--card:#fff;--line:#e4e1da;--acc:#2f6f4f;--accfg:#fff;--bad:#b3261e}
@media(prefers-color-scheme:dark){:root{--bg:#121211;--fg:#eceae4;--mut:#9a968c;--card:#1b1b19;--line:#2b2a27;--acc:#6fbf94;--accfg:#0d1f16;--bad:#f2867f}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.45 ui-sans-serif,system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;
  padding:0 max(16px,env(safe-area-inset-right)) 96px max(16px,env(safe-area-inset-left))}
main{max-width:960px;margin:0 auto}
header{padding:28px 0 14px}
h1{font-size:1.6rem;line-height:1.15;margin:0;letter-spacing:-.01em}
.sub{color:var(--mut);margin:.35rem 0 0;font-size:.92rem}
.btn{appearance:none;border:0;border-radius:12px;background:var(--acc);color:var(--accfg);font:inherit;font-weight:600;
  padding:.85rem 1.2rem;cursor:pointer;display:inline-flex;align-items:center;justify-content:center;gap:.5rem}
.btn.ghost{background:transparent;color:var(--fg);border:1px solid var(--line)}
.btn:disabled{opacity:.55;cursor:default}
.bar{display:flex;gap:10px;flex-wrap:wrap;margin:14px 0 18px;align-items:center}
.card{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:18px;max-width:26rem;margin:40px auto}
input[type=password]{width:100%;border:1px solid var(--line);background:var(--bg);color:var(--fg);border-radius:10px;padding:.7rem .8rem;font:inherit;margin:.7rem 0}
.err{color:var(--bad);font-size:.9rem;min-height:1.2em;margin:.2rem 0}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(112px,1fr));gap:6px}
@media(min-width:640px){.grid{grid-template-columns:repeat(auto-fill,minmax(160px,1fr));gap:8px}}
.tile{position:relative;aspect-ratio:1;border-radius:10px;overflow:hidden;background:var(--line);padding:0;border:0;cursor:pointer}
.tile img,.tile video{width:100%;height:100%;object-fit:cover;display:block}
.tile .play{position:absolute;inset:auto 8px 8px auto;background:rgba(0,0,0,.6);color:#fff;border-radius:999px;font-size:.7rem;padding:2px 8px}
.ov{background:var(--card);border:1px solid var(--line);border-radius:12px;padding:12px 14px;margin:0 0 10px;display:grid;gap:8px}
.ov .big{font-weight:600}.ov .det{color:var(--mut);font-size:.85rem}
.pb.lg{height:8px}
.use{color:var(--mut);font-size:.82rem;display:grid;gap:5px;margin:0 0 14px}
.use .pb{height:4px}.use .full i{background:var(--bad)}
.up{display:grid;gap:6px;margin:0 0 16px}
.up div{background:var(--card);border:1px solid var(--line);border-radius:10px;padding:8px 12px;font-size:.88rem;display:grid;gap:6px}
.up .t{display:flex;justify-content:space-between;gap:8px}
.up .t span:first-child{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.pb{height:5px;background:var(--line);border-radius:3px;overflow:hidden}.pb i{display:block;height:100%;width:0;background:var(--acc);transition:width .15s}
.empty{color:var(--mut);text-align:center;padding:48px 0}
#lb{position:fixed;inset:0;background:rgba(0,0,0,.94);display:none;z-index:10;align-items:center;justify-content:center;touch-action:none;overflow:hidden}
#lb.on{display:flex}
#lb img,#lb video{max-width:100vw;max-height:100vh;max-height:100dvh;object-fit:contain}
#lb img{transform-origin:center;user-select:none;-webkit-user-select:none;-webkit-user-drag:none;will-change:transform}
#lb .x{position:absolute;color:#fff;background:rgba(255,255,255,.14);border:0;border-radius:999px;width:46px;height:46px;font-size:1.3rem;cursor:pointer}
#lb .c{top:max(12px,env(safe-area-inset-top));right:12px}#lb .p{left:10px;top:50%}#lb .n{right:10px;top:50%}
#lb .d{bottom:max(14px,env(safe-area-inset-bottom));left:12px;width:auto;border-radius:12px;padding:0 16px;font-size:.9rem}
#lb .dl{bottom:max(14px,env(safe-area-inset-bottom));right:12px;width:auto;border-radius:12px;padding:0 16px;font-size:.9rem;display:flex;align-items:center;text-decoration:none}
.hide{display:none!important}
#cm{position:fixed;inset:0;z-index:40;background:rgba(0,0,0,.62);display:flex;align-items:center;justify-content:center;padding:16px}
#cm.hide{display:none}
#cm .box{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:20px;width:100%;max-width:24rem;display:grid;gap:16px}
#cm p{margin:0;font-size:1.02rem}
#cm .row{display:flex;gap:8px;justify-content:flex-end}
.btn.danger{background:var(--bad);color:#fff}
#fbm{position:fixed;inset:0;z-index:30;background:rgba(0,0,0,.55);display:flex;align-items:center;justify-content:center;padding:16px}
#fbm.hide{display:none}
#fbf{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:18px;width:100%;max-width:26rem;display:grid;gap:10px}
#fbf textarea,#fbf input{width:100%;border:1px solid var(--line);background:var(--bg);color:var(--fg);border-radius:10px;padding:.65rem .75rem;font:inherit}
#fbf .row{display:flex;gap:8px;justify-content:flex-end}
header{display:flex;justify-content:space-between;align-items:flex-start;gap:12px}
.lang{display:flex;gap:2px;border:1px solid var(--line);border-radius:999px;padding:2px;margin-top:6px}
.lang button{border:0;background:transparent;color:var(--mut);font:inherit;font-size:.78rem;font-weight:600;padding:3px 10px;border-radius:999px;cursor:pointer}
.lang button.on{background:var(--acc);color:var(--accfg)}
#drop{position:fixed;inset:0;z-index:20;display:none;align-items:center;justify-content:center;text-align:center;
  background:color-mix(in srgb,var(--bg) 88%,var(--acc));border:3px dashed var(--acc);margin:10px;border-radius:20px;
  font-size:1.3rem;font-weight:600;pointer-events:none}
#drop.on{display:flex}
.zone{border:2px dashed var(--line);border-radius:14px;padding:14px;text-align:center;color:var(--mut);font-size:.9rem;margin:0 0 14px}
@media(hover:none){.zone .dd{display:none}}
footer{max-width:960px;margin:44px auto 0;padding-top:16px;border-top:1px solid var(--line);color:var(--mut);font-size:.8rem;
  display:flex;flex-wrap:wrap;gap:6px 14px;justify-content:center;align-items:center}
footer a{color:inherit;text-decoration:underline;text-underline-offset:2px}
footer svg{width:13px;height:13px;vertical-align:-2px;fill:#d6336c}
</style>
</head>
<body>
<main>
<header><div><h1 id="title"></h1><p class="sub" id="sub"></p></div>
<div class="lang" role="group" aria-label="Language"><button data-l="fr">FR</button><button data-l="en">EN</button></div></header>
<section id="gate" class="card hide">
  <strong id="gt"></strong>
  <input id="pw" type="password" autocomplete="off" autofocus>
  <div class="err" id="gerr"></div>
  <button class="btn" id="gb" style="width:100%"></button>
</section>
<section id="app" class="hide">
  <div class="bar hide" id="bar">
    <button class="btn" id="add"></button>
    <input id="file" type="file" accept="image/*,video/*,.heic,.heif" multiple hidden>
    <span class="sub" id="count"></span>
  </div>
  <div class="zone hide" id="zone"><span class="dd" id="zt"></span></div>
  <div class="ov hide" id="ov"><div class="big" id="ovt"></div><div class="pb lg"><i id="ovb"></i></div><div class="det" id="ovd"></div></div>
  <div class="up" id="up"></div>
  <div class="use hide" id="use"><span id="uset"></span><div class="pb" id="usepb"><i id="useb"></i></div></div>
  <div class="grid" id="grid"></div>
  <div class="empty hide" id="empty"></div>
</section>
<footer>
  <a href="/" id="home" class="hide"></a>
  <a href="https://github.com/javimosch/bkn-drive" target="_blank" rel="noopener">bkn-drive</a>
  <span id="credit" style="display:contents"></span>
  <a href="#" id="fb" class="hide"></a>
</footer>
</main>
<div id="fbm" class="hide"><form id="fbf"><strong id="fbt"></strong>
<textarea id="fbq" rows="5" maxlength="2000" required></textarea>
<input id="fbc" type="text" autocomplete="email" maxlength="120">
<div class="err" id="fbe"></div>
<div class="row"><button type="button" class="btn ghost" id="fbx"></button><button class="btn" id="fbs"></button></div></form></div>
<div id="cm" class="hide"><div class="box"><p id="cmt"></p><div class="row"><button type="button" class="btn ghost" id="cmn"></button><button type="button" class="btn" id="cmy"></button></div></div></div>
<div id="drop"><span id="dt"></span></div>
<div id="lb"><button class="x c" id="lc">✕</button><button class="x p" id="lp">‹</button><button class="x n" id="ln">›</button>
<button class="x d hide" id="ld"></button><a class="x dl" id="ldl" download></a></div>
<script>
(function(){
var T={fr:{add:"Ajouter des photos / vidéos",pw:"Mot de passe",go:"Entrer",wrong:"Mot de passe incorrect",locked:"Cette galerie est protégée.",
 none:"Aucune photo pour le moment. Soyez le premier !",ph:"photo(s)",vi:"vidéo(s)",del:"Supprimer",delq:"Supprimer ce fichier pour tout le monde ?",delq2:"Dernière confirmation : ce fichier va être supprimé pour tout le monde. Vous ne pourrez pas l’annuler vous-même.",cont:"Continuer",delyes:"Oui, supprimer",nodel:"La suppression est désactivée sur cette galerie. Si vous continuez, la tentative sera signalée aux organisateurs. Continuer ?",denied:"La suppression est désactivée sur cette galerie.",
 dl:"Télécharger",big:"trop volumineux",fail:"échec",done:"ajouté",ukn:"Cette galerie n’existe pas.",
 onlyup:"Vos envois sont enregistrés, mais cette galerie ne les affiche pas.",zone:"Glissez-déposez vos photos et vidéos ici, ou utilisez le bouton.",
 drop:"Déposez vos photos et vidéos ici",skip:"ignoré (ni photo ni vidéo)",retry:"nouvelle tentative…",home:"Accueil du drive",closed:"Cet album est clos : consultation seule.",u:["o","Ko","Mo","Go"],dec:",",files:"fichiers",of:"sur",left:"restant",finishing:"finalisation…",waiting:"en attente",speed:"/s",used:"Espace utilisé",gal:"Cette galerie",full:"Espace presque plein",calc:"calcul…",fb:"Signaler un problème",fbt:"Signaler un problème",fbq:"Que s’est-il passé ? (appareil, photo ou vidéo concernée…)",fbc:"Votre e-mail, si vous voulez une réponse (facultatif)",fbs:"Envoyer",fbx:"Annuler",fbok:"Merci, votre message a bien été envoyé !",fbfail:"Impossible d’envoyer pour le moment, réessayez plus tard."},
 en:{add:"Add photos / videos",pw:"Password",go:"Enter",wrong:"Wrong password",locked:"This gallery is protected.",
 none:"No photos yet. Be the first!",ph:"photo(s)",vi:"video(s)",del:"Delete",delq:"Delete this file for everyone?",delq2:"Last confirmation: this file will be deleted for everyone. You will not be able to undo it yourself.",cont:"Continue",delyes:"Yes, delete",nodel:"Deleting is disabled on this gallery. If you continue, the attempt will be reported to the organisers. Continue?",denied:"Deleting is disabled on this gallery.",
 dl:"Download",big:"too large",fail:"failed",done:"added",ukn:"This gallery does not exist.",
 onlyup:"Your uploads are saved, but this gallery does not display them.",zone:"Drag and drop your photos and videos here, or use the button.",
 drop:"Drop your photos and videos here",skip:"skipped (not a photo or video)",retry:"retrying…",home:"Drive home",closed:"This album is closed: view only.",u:["B","KB","MB","GB"],dec:".",files:"files",of:"of",left:"left",finishing:"finishing…",waiting:"waiting",speed:"/s",used:"Space used",gal:"This gallery",full:"Space almost full",calc:"estimating…",fb:"Report a problem",fbt:"Report a problem",fbq:"What happened? (device, which photo or video…)",fbc:"Your email if you want a reply (optional)",fbs:"Send",fbx:"Cancel",fbok:"Thanks, your message was sent!",fbfail:"Could not send right now, please try again later."}};
/* Language: the visitor\u2019s own choice wins, then the event\u2019s language (French by default). */
var L="fr",t=T.fr;
function setLang(l,save){L=T[l]?l:"fr";t=T[L];document.documentElement.lang=L;
  if(save){try{localStorage.setItem("ev_lang",L)}catch(e){}}
  [].slice.call(document.querySelectorAll(".lang button")).forEach(function(b){b.classList.toggle("on",b.getAttribute("data-l")===L)});
  $("add").textContent=t.add;$("gt").textContent=t.locked;$("pw").placeholder=t.pw;$("gb").textContent=t.go;$("zt").textContent=t.zone;
  $("dt").textContent=t.drop;$("home").textContent=(info&&info.portal)||t.home;$("fb").textContent=t.fb;$("fbt").textContent=t.fbt;$("fbq").placeholder=t.fbq;$("fbc").placeholder=t.fbc;$("fbs").textContent=t.fbs;$("fbx").textContent=t.fbx;$("empty").textContent=t.none;
  if(info){$("sub").textContent=info.closed?t.closed:(info.view?"":t.onlyup);if(items.length)render();if(B)ovPaint();if(lastUse)paintUse(lastUse)}}
function savedLang(){try{return localStorage.getItem("ev_lang")}catch(e){return null}}
var slug=location.pathname.split("/")[2],base="/e/"+slug+"/api/",info=null,items=[],cur=-1,sig="";
function $(i){return document.getElementById(i)}
function api(p,o){return fetch(base+p,o).then(function(r){return r.json().catch(function(){return{ok:false}}).then(function(j){j._s=r.status;return j})})}
function show(id,on){$(id).classList[on?"remove":"add"]("hide")}
function fmt(n){var i=0,v=n;while(v>=1024&&i<3){v/=1024;i++}
  var d=(i>=2&&v<100)?(v<10?2:1):0;return v.toFixed(d).replace(".",t.dec)+" "+t.u[i]}
function fmtT(s){s=Math.max(1,Math.round(s));if(s<60)return s+" s";var m=Math.floor(s/60);
  if(m<60)return m+" min"+(s%60?" "+(s%60)+" s":"");return Math.floor(m/60)+" h "+(m%60)+" min"}

function boot(){api("info").then(function(j){
  if(!j.ok){$("title").textContent=t.ukn;return}
  info=j;document.title=j.title;$("credit").innerHTML=j.credit||"";$("title").textContent=j.title;
  setLang(savedLang()||j.lang||"fr",false);
  show("fb",!!j.feedback);show("home",!!j.home);
  if(j.locked){show("gate",true);show("app",false);return}
  show("gate",false);show("app",true);show("bar",j.upload);show("zone",j.upload);show("fb",!!j.feedback);
  refresh();usage();
})}
[].slice.call(document.querySelectorAll(".lang button")).forEach(function(b){b.onclick=function(){setLang(b.getAttribute("data-l"),true)}});
$("gb").onclick=function(){api("unlock",{method:"POST",body:JSON.stringify({password:$("pw").value})}).then(function(j){
  if(j.ok){boot()}else{$("gerr").textContent=j._s===429?j.error.message:t.wrong}})};
$("pw").onkeydown=function(e){if(e.key==="Enter")$("gb").click()};

function refresh(){if(!info||!info.view)return;api("list").then(function(j){
  if(!j.ok){if(j._s===401)boot();return}
  var s=JSON.stringify(j.items);if(s===sig)return;sig=s;items=j.items;render()})}
function render(){
  var g=$("grid");g.innerHTML="";
  items.forEach(function(it,i){
    var b=document.createElement("button");b.className="tile";b.onclick=function(){open_(i)};
    var u="/e/"+slug+"/f/"+encodeURIComponent(it.name),m;
    if(it.kind==="video"){m=document.createElement("video");m.src=u+"#t=0.1";m.preload="metadata";m.muted=true;m.playsInline=true;
      var p=document.createElement("span");p.className="play";p.textContent="▶";b.appendChild(m);b.appendChild(p)}
    else{m=document.createElement("img");m.loading="lazy";m.decoding="async";m.src=u;m.alt="";b.appendChild(m)}
    g.appendChild(b)});
  var v=items.filter(function(x){return x.kind==="video"}).length;
  $("count").textContent=items.length?(items.length-v)+" "+t.ph+(v?" · "+v+" "+t.vi:""):"";
  show("empty",!items.length);$("empty").textContent=t.none}

/* uploads: one request per file, three at a time, with real progress */
$("add").onclick=function(){$("file").click()};
$("file").onchange=function(){var fs=[].slice.call(this.files);this.value="";queue(fs)};
var okExt=/\.(jpe?g|png|gif|webp|avif|heic|heif|bmp|mp4|m4v|mov|webm|3gp|mkv)$/i;
function isMedia(f){return /^(image|video)\//.test(f.type)||okExt.test(f.name)}
function queueFiles(fs){var good=[];fs.forEach(function(f){if(isMedia(f))good.push(f);else note(f.name+" \u2014 "+t.skip)});queue(good)}
function note(msg,good){var r=document.createElement("div"),s=document.createElement("span");s.textContent=msg;s.style.color=good?"var(--acc)":"var(--bad)";r.appendChild(s);$("up").appendChild(r);setTimeout(function(){r.remove()},5000)}
/* drag and drop anywhere on the page; the overlay shows only while files are being dragged */
var dragN=0;
function hasFiles(e){var t=e.dataTransfer&&e.dataTransfer.types;return t&&[].indexOf.call(t,"Files")>=0}
window.addEventListener("dragenter",function(e){if(!info||!info.upload||info.locked||!hasFiles(e))return;e.preventDefault();dragN++;$("drop").classList.add("on")});
window.addEventListener("dragover",function(e){if(hasFiles(e))e.preventDefault()});
window.addEventListener("dragleave",function(e){if(!hasFiles(e))return;dragN=Math.max(0,dragN-1);if(!dragN)$("drop").classList.remove("on")});
window.addEventListener("drop",function(e){if(!hasFiles(e))return;e.preventDefault();dragN=0;$("drop").classList.remove("on");
  if(!info||!info.upload||info.locked)return;queueFiles([].slice.call(e.dataTransfer.files))});
var running=0,pending=[],B=null; /* B = the current batch: one overall progress for however many files were added */
var big=0; /* bkn holds a whole upload in memory, so big videos go one at a time */
function newBatch(){return{n:0,done:0,failed:0,bytes:0,loaded:0,t0:Date.now(),smp:[]}}
function queue(fs){if(!fs.length)return;if(!B)B=newBatch();
  fs.forEach(function(f){pending.push(f);B.n++;B.bytes+=f.size});show("ov",true);ovPaint();pump()}
function pump(){while(running<3&&pending.length){var f=pending[0];if(f.size>50<<20){if(big)break;big=1;f._big=1}send(pending.shift())}}
/* speed = bytes sent over the last ~6 seconds, so the estimate follows the connection instead of the whole-batch average */
function sample(){var now=Date.now();B.smp.push([now,B.loaded]);while(B.smp.length>2&&now-B.smp[0][0]>6000)B.smp.shift()}
function ovPaint(){if(!B)return;
  var tot=B.bytes,ld=Math.min(B.loaded,tot),pct=tot?Math.floor(ld/tot*100):100,left=B.n-B.done-B.failed,sp=0;
  if(B.smp.length>1){var a=B.smp[0],z=B.smp[B.smp.length-1];if(z[0]>a[0])sp=(z[1]-a[1])/((z[0]-a[0])/1000)}
  $("ovt").textContent=B.done+" / "+(B.n-B.failed)+" "+t.files+" \u00b7 "+pct+" %";
  $("ovb").style.width=pct+"%";
  var d=fmt(ld)+" "+t.of+" "+fmt(tot);
  if(left>0){
    if(ld>=tot)d+=" \u00b7 "+t.finishing;
    else if(sp>0&&Date.now()-B.t0>1500)d+=" \u00b7 \u2248 "+fmtT((tot-ld)/sp)+" "+t.left+" \u00b7 "+fmt(sp)+t.speed;
    else d+=" \u00b7 "+t.calc}
  $("ovd").textContent=d}
function batchEnd(){ovPaint();var b=B;if(!b||b.done+b.failed<b.n)return;
  setTimeout(function(){if(B===b&&b.done+b.failed===b.n){B=null;show("ov",false)}},3500)}
/* Big files go in short requests: anything in front of the server (Traefik reads a whole request within 60s by
   default) would cut one long upload on a slow connection. Each chunk is sized to take ~20s at the speed just
   measured, a failed chunk is retried from the offset the server reports, and the file is only assembled at the end. */
var CHUNK_MIN=8<<20;
function sendChunked(f,ui){
  var id=null,off=0,csz=2<<20,fails=0,restarts=0;
  function fail(m){ui.end(m||t.fail,false)}
  function init(){
    api("upload/init",{method:"POST",body:JSON.stringify({name:f.name,size:f.size,type:f.type})}).then(function(j){
      if(!j.ok){fail(j.error&&j.error.message);return}
      id=j.id;off=0;next()}).catch(function(){fail()})}
  function again(m){
    if(++fails>8){fail(m);return}
    ui.msg(t.retry);
    setTimeout(function(){api("upload/status?id="+id).then(function(j){if(j.ok)off=j.offset;next()}).catch(function(){next()})},
      Math.min(30000,1000*Math.pow(2,fails-1)))}
  function next(){
    if(off>=f.size){finish();return}
    var n=Math.min(csz,f.size-off),x=new XMLHttpRequest(),t0=Date.now(),at=off;
    x.open("POST",base+"upload/chunk?id="+id+"&offset="+at);
    x.upload.onprogress=function(e){if(e.lengthComputable)ui.prog(at+Math.round(e.loaded/e.total*n))};
    x.onload=function(){var j={};try{j=JSON.parse(x.responseText)}catch(e){}
      if(x.status>=200&&x.status<300&&j.ok){fails=0;off=j.offset;ui.prog(off);
        csz=Math.max(1<<20,Math.min(32<<20,Math.round(n/(Math.max(1,Date.now()-t0)/1000)*20)));next()}
      else if(x.status===409&&j.offset!=null){off=j.offset;next()}
      else if(x.status===404){if(restarts++<1)init();else fail()}
      else if(x.status===413||x.status===415||x.status===403){fail(j.error&&j.error.message)}
      else again(j.error&&j.error.message)};
    x.onerror=function(){again()};
    x.send(f.slice(at,at+n))}
  function finish(){ui.fin();
    api("upload/finish",{method:"POST",body:JSON.stringify({id:id})}).then(function(j){
      if(j.ok)ui.end(t.done,true);else fail(j.error&&j.error.message)}).catch(function(){fail()})}
  init()}
function send(f){
  running++;var prev=0;
  var row=document.createElement("div"),tt=document.createElement("div"),n=document.createElement("span"),s=document.createElement("span"),pb=document.createElement("div"),bar=document.createElement("i");
  tt.className="t";pb.className="pb";n.textContent=f.name;s.textContent=t.waiting;tt.appendChild(n);tt.appendChild(s);pb.appendChild(bar);row.appendChild(tt);row.appendChild(pb);$("up").appendChild(row);
  function upd(l){B.loaded+=l-prev;prev=l;sample();ovPaint()}
  function end(msg,ok){running--;if(f._big)big=0;s.textContent=msg;s.style.color=ok?"var(--acc)":"var(--bad)";bar.style.width=ok?"100%":"0";
    if(ok){upd(f.size);B.done++}else{B.loaded-=prev;B.bytes-=f.size;B.failed++}
    setTimeout(function(){row.remove()},ok?1500:6000);if(ok){refresh();usage()}batchEnd();pump()}
  if(f.size>info.max_bytes){end(t.big+" ("+fmt(info.max_bytes)+" max)",false);return}
  if(f.size>CHUNK_MIN){
    sendChunked(f,{prog:function(l){var pc=Math.floor(l/f.size*100);bar.style.width=pc+"%";s.style.color="";s.textContent=fmt(l)+" / "+fmt(f.size)+" \u00b7 "+pc+" %";upd(l)},
      msg:function(m){s.textContent=m},fin:function(){bar.style.width="100%";s.textContent=t.finishing;upd(f.size)},end:end});return}
  var x=new XMLHttpRequest(),fd=new FormData();fd.append("file",f,f.name);
  x.open("POST",base+"upload");
  x.upload.onprogress=function(e){if(!e.lengthComputable)return;
    var l=Math.min(f.size,Math.round(e.loaded/e.total*f.size)),pc=Math.floor(l/f.size*100);
    bar.style.width=pc+"%";s.textContent=l>=f.size?t.finishing:fmt(l)+" / "+fmt(f.size)+" \u00b7 "+pc+" %";upd(l)};
  x.onload=function(){var j={};try{j=JSON.parse(x.responseText)}catch(e){}
    if(x.status>=200&&x.status<300)end(t.done,true);else end((j.error&&j.error.message)||t.fail,false)};
  x.onerror=function(){end(t.fail,false)};x.send(fd)}

/* how full the drive is (the quota belongs to the drive account, shared by every event) */
var lastUse=null;
function paintUse(u){lastUse=u;if(!u||!u.ok||!u.max_bytes){show("use",false);return}
  var pct=Math.min(100,Math.round(u.used_bytes/u.max_bytes*100)),txt=t.used+" : "+fmt(u.used_bytes)+" / "+fmt(u.max_bytes)+" ("+pct+" %)";
  if(u.event_files!=null)txt=t.gal+" : "+u.event_files+" "+t.files+" \u00b7 "+fmt(u.event_bytes)+"  \u2014  "+txt;
  if(pct>=90)txt+=" \u00b7 "+t.full;
  $("uset").textContent=txt;$("useb").style.width=pct+"%";$("usepb").className="pb"+(pct>=90?" full":"");show("use",true)}
function usage(){if(!info||info.locked)return;api("usage").then(function(j){if(j.ok)paintUse(j)})}

/* report a problem: relayed by the server to the shared feedback inbox */
$("fb").onclick=function(e){e.preventDefault();$("fbe").textContent="";$("fbm").classList.remove("hide");$("fbq").focus()};
$("fbx").onclick=function(){$("fbm").classList.add("hide")};
$("fbf").onsubmit=function(e){e.preventDefault();var b=$("fbs");b.disabled=true;$("fbe").textContent="";
  api("feedback",{method:"POST",body:JSON.stringify({message:$("fbq").value,contact:$("fbc").value})}).then(function(j){
    b.disabled=false;if(j.ok){$("fbq").value="";$("fbm").classList.add("hide");note(t.fbok,1)}else{$("fbe").textContent=(j._s===429&&j.error&&j.error.message)||t.fbfail}})};

/* lightbox */
var lb=$("lb");
function open_(i){cur=i;paint();lb.classList.add("on")}
function paint(){
  zreset();var it=items[cur];if(!it)return close_();
  [].slice.call(lb.querySelectorAll("img,video")).forEach(function(e){e.remove()});
  var u="/e/"+slug+"/f/"+encodeURIComponent(it.name),m;
  if(it.kind==="video"){m=document.createElement("video");m.controls=true;m.autoplay=true;m.playsInline=true}else{m=document.createElement("img")}
  m.src=u;lb.insertBefore(m,lb.firstChild);
  /* "none" still shows the button: pressing it warns first, and the attempt is reported to the organisers */
  var canDel=!info.closed&&(info.delete!=="own"||it.mine);
  show("ld",canDel);$("ld").textContent=t.del;$("ldl").textContent=t.dl;$("ldl").href=u;$("ldl").setAttribute("download",it.name)}
function close_(){zreset();lb.classList.remove("on");[].slice.call(lb.querySelectorAll("video")).forEach(function(v){v.pause()});[].slice.call(lb.querySelectorAll("img,video")).forEach(function(e){e.remove()})}
function step(d){if(!items.length)return;cur=(cur+d+items.length)%items.length;paint()}
$("lc").onclick=close_;$("lp").onclick=function(){step(-1)};$("ln").onclick=function(){step(1)};
/* A small in-page dialog (not the browser's confirm()): it can stack two steps, and looks the same everywhere. */
function ask(msg,yes,danger,go){$("cmt").textContent=msg;$("cmy").textContent=yes;$("cmn").textContent=t.fbx;
  $("cmy").className="btn"+(danger?" danger":"");$("cm").classList.remove("hide");$("cmn").focus();
  $("cmn").onclick=function(){$("cm").classList.add("hide")};
  $("cmy").onclick=function(){$("cm").classList.add("hide");go()}}
$("ld").onclick=function(){var it=items[cur];if(!it)return;
  function go(){api("delete",{method:"POST",body:JSON.stringify({name:it.name})}).then(function(j){
    if(j.ok){var i=items.indexOf(it);if(i>=0)items.splice(i,1);sig="";render();usage();if(items.length){cur=Math.min(cur,items.length-1);paint()}else close_()}
    else alert(j._s===403?t.denied:((j.error&&j.error.message)||t.fail))})}
  /* "none" keeps the button on purpose: one warning, and the attempt is reported. Otherwise ask once or twice (per event). */
  if(info.delete==="none")ask(t.nodel,t.cont,false,go);
  else if(info.delete_confirm===1)ask(t.delq,t.delyes,true,go);
  else ask(t.delq,t.cont,false,function(){ask(t.delq2,t.delyes,true,go)})};
document.onkeydown=function(e){if(!$("cm").classList.contains("hide")){if(e.key==="Escape")$("cm").classList.add("hide");return}if(!lb.classList.contains("on"))return;if(e.key==="Escape")close_();if(e.key==="ArrowLeft")step(-1);if(e.key==="ArrowRight")step(1)};
/* Zoom and pan for photos: pinch, double-tap, mouse wheel, drag when zoomed.
   Swiping to the next photo only happens with ONE finger on an UNZOOMED photo,
   so a pinch (or a pan while zoomed) never changes the picture. */
var Z={s:1,x:0,y:0},g=null,lastTap=0;
function media(){return lb.querySelector("img,video")}
function isImg(){var m=media();return !!m&&m.tagName==="IMG"}
function zapply(){var m=media();if(m)m.style.transform=(Z.s===1&&!Z.x&&!Z.y)?"":"translate("+Z.x+"px,"+Z.y+"px) scale("+Z.s+")"}
function zreset(){Z.s=1;Z.x=0;Z.y=0;zapply()}
function zclamp(){var m=media();if(!m)return;
  var mx=Math.max(0,(m.clientWidth*Z.s-window.innerWidth)/2),my=Math.max(0,(m.clientHeight*Z.s-window.innerHeight)/2);
  Z.x=Math.max(-mx,Math.min(mx,Z.x));Z.y=Math.max(-my,Math.min(my,Z.y))}
function zat(cx,cy,k){ /* zoom to k times, keeping the point (cx,cy) under the finger */
  var m=media();if(!m)return;m.style.transition="transform .18s";setTimeout(function(){m.style.transition=""},200);
  if(k<=1){zreset();return}
  Z.s=k;Z.x=-(cx-window.innerWidth/2)*(k-1);Z.y=-(cy-window.innerHeight/2)*(k-1);zclamp();zapply()}
function dist(t){return Math.hypot(t[0].clientX-t[1].clientX,t[0].clientY-t[1].clientY)}
lb.addEventListener("touchstart",function(e){
  if(e.target.closest&&e.target.closest(".x"))return;
  if(e.touches.length>1){g=g||{};g.multi=1;g.d=dist(e.touches);g.s=Z.s;g.px=Z.x;g.py=Z.y;return}
  g={multi:0,moved:0,x0:e.touches[0].clientX,y0:e.touches[0].clientY,px:Z.x,py:Z.y}},{passive:false});
lb.addEventListener("touchmove",function(e){if(!g)return;
  if(e.touches.length>1){g.multi=1;if(isImg()){e.preventDefault();Z.s=Math.max(1,Math.min(6,g.s*dist(e.touches)/g.d));zclamp();zapply()}return}
  if(Z.s>1){e.preventDefault();g.moved=1;Z.x=g.px+e.touches[0].clientX-g.x0;Z.y=g.py+e.touches[0].clientY-g.y0;zclamp();zapply()}},{passive:false});
lb.addEventListener("touchend",function(e){if(!g)return;
  if(e.touches.length>0){g.x0=e.touches[0].clientX;g.y0=e.touches[0].clientY;g.px=Z.x;g.py=Z.y;return} /* one finger left after a pinch: pan from here */
  var c=e.changedTouches[0],dx=c.clientX-g.x0,dy=c.clientY-g.y0,w=g;g=null;
  if(Z.s<1.05)zreset();
  if(w.multi||w.moved)return;
  if(Math.abs(dx)<10&&Math.abs(dy)<10){var now=Date.now();
    if(isImg()&&now-lastTap<300){zat(c.clientX,c.clientY,Z.s>1?1:2.5);lastTap=0}else lastTap=now;return}
  if(Z.s===1&&Math.abs(dx)>60&&Math.abs(dx)>Math.abs(dy))step(dx>0?-1:1)});
/* desktop: wheel zooms, double-click toggles, drag pans when zoomed */
lb.addEventListener("wheel",function(e){if(!isImg())return;e.preventDefault();
  Z.s=Math.max(1,Math.min(6,Z.s*Math.exp(-e.deltaY*0.0015)));if(Z.s===1){Z.x=0;Z.y=0}zclamp();zapply()},{passive:false});
lb.addEventListener("dblclick",function(e){if(isImg()&&!(e.target.closest&&e.target.closest(".x")))zat(e.clientX,e.clientY,Z.s>1?1:2.5)});
var md=null;
lb.addEventListener("mousedown",function(e){if(Z.s>1&&isImg()){md={x:e.clientX,y:e.clientY,px:Z.x,py:Z.y};e.preventDefault()}});
window.addEventListener("mousemove",function(e){if(md){Z.x=md.px+e.clientX-md.x;Z.y=md.py+e.clientY-md.y;zclamp();zapply()}});
window.addEventListener("mouseup",function(){md=null});
setInterval(function(){if(!document.hidden&&!lb.classList.contains("on")&&!running){refresh();usage()}},20000);
boot();
})();
</script>
</body>
</html>
`
