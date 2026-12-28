package main

// Embedded dashboard. Arabic RTL, dark "signal" identity, no external assets
// (works fully offline). Served on loopback only.
const dashboardHTML = `<!doctype html>
<html lang="ar" dir="rtl">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>واصل — نقل الملفات بدون نت</title>
<link rel="icon" type="image/svg+xml" href="/favicon.svg">
<style>
  :root{
    --ink:#070d1a; --panel:#0d1628; --panel2:#111e36; --line:#1e2c47;
    --text:#eef3ff; --muted:#9db0d0; --teal:#2dd4bf; --cyan:#38bdf8;
    --lime:#a3e635; --danger:#fb7185; --amber:#f59e0b;
    --grad:linear-gradient(135deg,var(--teal),var(--cyan));
    --radius-card:24px; --radius-control:14px;
    --space:clamp(14px,2.5vw,24px);
  }
  *{box-sizing:border-box}
  html{-webkit-text-size-adjust:100%}
  body{margin:0;font-family:"Segoe UI",system-ui,Tahoma,sans-serif;background:
    radial-gradient(900px 500px at 85% -10%,#14532d66 0,transparent 60%),
    radial-gradient(800px 520px at 0% 110%,#1e3a8a55 0,transparent 55%),
    radial-gradient(600px 400px at 50% 40%,#0f766e33 0,transparent 60%),var(--ink);
    background-size:140% 140%,140% 140%,140% 140%,auto;
    animation:glowdrift 18s ease-in-out infinite alternate;
    color:var(--text);min-height:100vh;line-height:1.6}
  @keyframes glowdrift{from{background-position:0% 0%,100% 100%,50% 40%,0 0}
    to{background-position:12% 8%,88% 92%,42% 52%,0 0}}
  .wrap{max-width:1180px;margin:auto;padding:clamp(16px,3vw,32px) clamp(12px,3vw,24px) 48px}
  header{display:flex;align-items:center;gap:16px;flex-wrap:wrap}
  .logo{flex:0 0 auto;animation:logofloat 4.5s ease-in-out infinite;width:58px;height:58px}
  .logo svg{display:block;width:100%;height:100%;border-radius:18px;box-shadow:0 10px 30px #2dd4bf44}
  h1{margin:0;font-size:clamp(26px,4vw,36px);letter-spacing:-.5px;line-height:1.2}
  h1 .dot{color:var(--lime)}
  .tag{color:var(--muted);margin-top:2px;font-size:clamp(13px,1.6vw,15px)}
  .pills{margin-inline-start:auto;display:flex;gap:10px;flex-wrap:wrap}
  .pill{display:flex;align-items:center;gap:8px;min-height:44px;
    background:var(--panel);border:1px solid var(--line);border-radius:999px;
    padding:9px 16px;font-size:14px;color:var(--muted)}
  .pill svg{flex:0 0 auto}
  .dotlive{flex:0 0 auto;width:10px;height:10px;border-radius:50%;background:#64748b}
  .dotlive.on{background:var(--lime);box-shadow:0 0 0 5px #a3e63522}
  .lockpill{color:var(--teal);border-color:#2dd4bf55}
  .localpill{color:var(--lime);border-color:#a3e63566;font-weight:700}
  .grid{display:grid;grid-template-columns:minmax(300px,380px) minmax(0,1fr);gap:20px;margin-top:26px;align-items:start}
  .stack{display:grid;gap:20px;min-width:0}
  .card{background:linear-gradient(180deg,var(--panel2),var(--panel));transition:transform .25s ease,border-color .25s ease,box-shadow .25s ease;
    border:1px solid var(--line);border-radius:var(--radius-card);padding:var(--space);
    box-shadow:0 18px 40px #0006;min-width:0}
  .card h2{margin:0 0 6px;font-size:clamp(17px,2vw,20px)}
  .sub{color:var(--muted);font-size:14px;line-height:1.85;margin:0 0 16px}
  .qrbox{position:relative;width:min(248px,72vw);aspect-ratio:1;margin:8px auto 14px;
    background:#fff;border-radius:20px;padding:14px}
  .qrbox img{width:100%;height:100%;display:block}
  .qrbox::before,.qrbox::after{content:"";position:absolute;inset:-14px;
    border:2px solid #2dd4bf55;border-radius:28px;animation:pulse 2.6s infinite;pointer-events:none}
  .qrbox::after{animation-delay:1.3s}
  @keyframes logofloat{0%,100%{transform:translateY(0)}50%{transform:translateY(-4px)}}
  @keyframes pulse{0%{transform:scale(.97);opacity:.9}70%{transform:scale(1.05);opacity:0}100%{opacity:0}}
  @media(prefers-reduced-motion:reduce){body,.logo,.empty .big,.bar i{animation:none}.qrbox::before,.qrbox::after{animation:none}
    *{transition:none!important}}
  .steps{display:grid;gap:10px;margin-top:18px}
  .step{display:flex;gap:12px;align-items:flex-start;background:#0a1322;
    border:1px solid var(--line);border-radius:16px;padding:12px 14px;font-size:14.5px;line-height:1.75}
  .num{flex:0 0 28px;height:28px;border-radius:50%;background:var(--grad);
    color:#04222b;font-weight:800;display:grid;place-items:center}
  .rowbtns{display:flex;gap:10px;flex-wrap:wrap;margin-top:16px}
  button{font:inherit;cursor:pointer;border-radius:var(--radius-control);
    min-height:48px;padding:11px 18px;border:1px solid var(--line);
    background:#0a1322;color:var(--text);transition:border-color .15s,transform .15s}
  button:hover{border-color:var(--teal);transform:translateY(-1px)}
  button:focus-visible{outline:3px solid var(--cyan);outline-offset:2px}
  button.primary{background:var(--grad);color:#04222b;font-weight:800;border:0}
  .meta{font-size:13px;color:var(--muted);line-height:2;overflow-wrap:anywhere}
  .meta b{color:var(--text)}
  .empty{text-align:center;color:var(--muted);padding:30px 10px;line-height:2}
  .empty .big{font-size:36px;color:var(--teal);animation:logofloat 3.5s ease-in-out infinite}
  .item{padding:14px 0;border-bottom:1px solid var(--line)}
  .item:last-child{border-bottom:0}
  .item .top{display:flex;justify-content:space-between;gap:12px;align-items:baseline;flex-wrap:wrap}
  .fname{font-weight:700;overflow-wrap:anywhere;min-width:0}
  .fmeta{color:var(--muted);font-size:13px}
  .bar{height:9px;background:#0a1322;border-radius:99px;overflow:hidden;margin-top:10px}
  .bar i{display:block;height:100%;width:0;border-radius:99px;transition:width .35s;background:linear-gradient(90deg,var(--teal),var(--cyan),var(--lime),var(--teal));background-size:200% 100%;animation:barflow 1.6s linear infinite}
  @keyframes barflow{from{background-position:0% 0}to{background-position:200% 0}}
  .state{font-size:13px;margin-top:7px;color:var(--muted)}
  .state.ok{color:var(--lime)} .state.err{color:var(--danger)}
  footer{color:var(--muted);font-size:13px;text-align:center;margin-top:26px;line-height:2}
  .upd-msg{line-height:1.9;margin-top:12px}
  .upd-notes{color:var(--muted);white-space:pre-wrap;line-height:1.9;font-size:14px}
  button:disabled{opacity:.45;cursor:default;transform:none}

  /* Light motion: entrance, status, press feedback. Transform/opacity
     only, so layout never reflows and transfer rendering stays smooth. */
  @keyframes rise{from{opacity:0;transform:translateY(14px)}to{opacity:1;transform:none}}
  header,.grid>.card,.stack>.card,.wrap>section.card{animation:rise .55s cubic-bezier(.22,.8,.32,1) both}
  .grid>.card:nth-child(1){animation-delay:.05s}
  .stack>.card:nth-child(1){animation-delay:.12s}
  .stack>.card:nth-child(2){animation-delay:.19s}
  .wrap>section.card{animation-delay:.26s}
  .dotlive{transition:background .35s,box-shadow .35s}
  .pill{transition:border-color .3s}
  button:active{transform:scale(.97)}
  .item{animation:rise .4s ease both}
  @media(prefers-reduced-motion:reduce){
    header,.grid>.card,.stack>.card,.wrap>section.card,.item{animation:none}
    button:active{transform:none}
  }

  .conn-banner{display:none;align-items:center;gap:12px;margin-top:20px;
    border-radius:18px;padding:16px 20px;font-weight:800;font-size:clamp(15px,2vw,18px);
    border:2px solid var(--line);background:var(--panel);color:var(--muted)}
  .conn-banner.show{display:flex;animation:rise .45s cubic-bezier(.22,.8,.32,1) both}
  .conn-banner.on{border-color:var(--lime);color:var(--text);
    background:linear-gradient(135deg,#a3e63522,#2dd4bf14)}
  .conn-banner .bigdot{flex:0 0 auto;width:16px;height:16px;border-radius:50%;background:#64748b}
  .conn-banner.on .bigdot{background:var(--lime);animation:dotpulse 1.8s ease-in-out infinite}
  @keyframes dotpulse{0%,100%{box-shadow:0 0 0 0 #a3e63555}50%{box-shadow:0 0 0 9px #a3e63500}}
  .pill.live-on{border-color:var(--lime);color:var(--text)}
  .pill.live-on .dotlive{animation:dotpulse 1.8s ease-in-out infinite}
  @media(prefers-reduced-motion:reduce){
    .conn-banner.show{animation:none}
    .conn-banner.on .bigdot,.pill.live-on .dotlive{animation:none}
  }
  @media(max-width:900px){
    .grid{grid-template-columns:1fr}
    .pills{margin-inline-start:0;width:100%}
  }
  @media(max-width:560px){
    .logo{width:48px;height:48px}.logo svg{border-radius:14px}
    .pill{flex:1 1 100%;justify-content:center;text-align:center}
    .rowbtns button{flex:1 1 100%}
    .qrbox{width:min(230px,78vw)}
    .item .top{flex-direction:column;gap:2px}
  }
</style>
</head>
<body>
<div class="wrap">
  <header>
    <div class="logo"><svg viewBox="0 0 512 512" role="img" aria-label="شعار واصل"><defs><linearGradient id="wbg" x1="0" y1="1" x2="1" y2="0"><stop offset="0" stop-color="#082f3f"/><stop offset="1" stop-color="#0e7490"/></linearGradient></defs><rect width="512" height="512" rx="115" fill="url(#wbg)"/><g fill="none" stroke="#eef3ff" stroke-linecap="round"><rect x="64" y="92" width="132" height="96" rx="18" stroke-width="22"/><path d="M130 196v28M96 228h68" stroke-width="18"/><circle cx="340" cy="178" r="66" stroke-width="44"/><path d="M374 224c30 108-44 184-140 184-46 0-74-14-82-36" stroke-width="44"/><rect x="76" y="322" width="68" height="114" rx="20" stroke-width="22"/></g><g fill="#a3e635"><circle cx="226" cy="128" r="11"/><circle cx="254" cy="142" r="11"/><circle cx="340" cy="178" r="20"/><circle cx="110" cy="409" r="7"/></g></svg></div>
    <div>
      <h1>واصل<span class="dot">.</span></h1>
      <div class="tag">ملفاتك توصل من الموبايل للكمبيوتر… من غير ما تسحب من الباقة</div>
    </div>
    <div class="pills">
      <div class="pill localpill">نقل محلي 100% · بدون إنترنت · مش بيسحب من الباقة</div>
      <div class="pill lockpill"><svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" aria-hidden="true"><rect x="4" y="10" width="16" height="10" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/></svg>اتصال مشفّر TLS</div>
      <div class="pill" role="status" aria-live="polite"><span class="dotlive" id="liveDot"></span><span id="liveText">بانتظار الموبايل</span></div>
    </div>
  </header>

  <div class="conn-banner" id="connBanner" role="status" aria-live="polite">
    <span class="bigdot"></span><span id="connBannerText"></span>
  </div>

  <div class="grid">
    <section class="card">
      <h2>امسح واتصل</h2>
      <p class="sub">افتح تطبيق «واصل» على الموبايل وامسح الرمز ده مرة واحدة بس. الرمز فيه بصمة تشفير الكمبيوتر، فالموبايل بيتأكد إنه بيكلم جهاز الكمبيوتر ده، والملفات بتسافر مشفّرة. بعد كده الاتصال بيتم لوحده.</p>
      <div class="qrbox"><img id="qr" src="/qr.png" alt="رمز الاتصال QR"></div>
      <div class="steps">
        <div class="step"><span class="num">١</span><span>خلي الموبايل والكمبيوتر على نفس الواي فاي، أو وصّل الكمبيوتر بهوت سبوت الموبايل واقفل بيانات الهاتف.</span></div>
        <div class="step"><span class="num">٢</span><span>امسح رمز QR من التطبيق.</span></div>
        <div class="step"><span class="num">٣</span><span>حدّد ملفاتك ودوس «إرسال» — هتوصل هنا على طول.</span></div>
      </div>
      <div class="rowbtns">
        <button class="primary" onclick="openFolder()">فتح مجلد الاستقبال</button>
        <button onclick="rotate()">رمز QR جديد</button>
      </div>
      <p class="meta" id="meta"></p>
    </section>

    <section class="stack">
      <div class="card">
        <h2>النقل الآن</h2>
        <div id="transfers"><div class="empty"><div class="big" aria-hidden="true">◎</div>لسه ما فيش ملفات بتتنقل.<br>أول ما تدوس «إرسال» من الموبايل هتشوف التقدم هنا لحظة بلحظة.</div></div>
      </div>
      <div class="card">
        <h2>وصلت إلى الكمبيوتر</h2>
        <div id="files"><div class="empty">المجلد فاضي لحد دلوقتي.</div></div>
      </div>
    </section>
  </div>

  <section class="card" style="margin-top:20px">
    <h2>التحديثات</h2>
    <p class="sub">البرنامج بيتحقق من التحديثات لوحده عند الفتح. لو في نسخة جديدة دوس «حدّث النسخة» وهي هتنزّل وتتحقق من بصمتها وتتثبّت ويعيد البرنامج تشغيل نفسه — من غير روابط ومن غير إعادة تسطيب ولا مسح QR من جديد.</p>
    <div class="rowbtns">
      <button class="primary" id="updateBtn" onclick="handleUpdate()">حدّث النسخة</button>
    </div>
    <div class="upd-msg" id="updMsg"></div>
    <div class="upd-notes" id="updNotes"></div>
    <div class="bar" id="updBar" style="display:none"><i id="updBarFill"></i></div>
    <div class="state" id="updProgress"></div>
  </section>

  <footer>النقل بيتم داخل شبكتك المحلية مباشرة ومشفّر بـ TLS — الملفات لا تمر على الإنترنت ولا على أي خادم خارجي.<br>واصل <span id="ver"></span></footer>
</div>
<script>
const $=id=>document.getElementById(id);
function fmt(n){const u=['B','KB','MB','GB','TB'];let i=0;while(n>=1024&&i<u.length-1){n/=1024;i++}return n.toFixed(i?1:0)+' '+u[i]}
function esc(s){return s.replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]))}
async function openFolder(){await fetch('/v1/open-folder',{method:'POST'})}
async function rotate(){
  if(!confirm('رمز QR جديد هيلغي اتصال الموبايل الحالي تمامًا (رمز وبصمة تشفير جداد)، والموبايل هيحتاج يمسح الرمز الجديد مرة واحدة. متأكد؟'))return;
  await fetch('/v1/rotate-token',{method:'POST'});$('qr').src='/qr.png?t='+Date.now()
}
let updateState='idle';
async function handleUpdate(){
  if(updateState==='available'){await fetch('/v1/update/apply',{method:'POST'});}
  else{await fetch('/v1/update/check',{method:'POST'});}
}
function ago(sec){
  if(sec<10)return 'من لحظات';
  if(sec<60)return 'من '+sec+' ثانية';
  if(sec<3600)return 'من '+Math.round(sec/60)+' دقيقة';
  return 'من '+Math.round(sec/3600)+' ساعة';
}
function renderUpdate(u){
  if(!u)return;
  const icons={'error':'تنبيه: '};
  $('updMsg').innerHTML=(icons[u.state]||'')+' '+esc(u.message||'');
  $('updNotes').textContent=(u.state==='available'&&u.notes)?('الجديد في الإصدار ده:\n'+u.notes):'';
  updateState=u.state;
  const busy=['checking','downloading','verifying','restarting'].includes(u.state);
  $('updateBtn').disabled=busy;
  $('updateBtn').textContent=u.state==='available'?('حدّث النسخة إلى '+u.version)
    :u.state==='checking'?'بنتحقق من التحديثات…'
    :busy?'جارٍ تحديث النسخة…':'حدّث النسخة';
  const showBar=u.state==='downloading'||u.state==='verifying';
  $('updBar').style.display=showBar?'':'none';
  if(showBar){
    const pct=u.total?Math.min(100,Math.round(u.downloaded*100/u.total)):0;
    $('updBarFill').style.width=pct+'%';
    $('updProgress').textContent=u.state==='verifying'?'بنثبّت النسخة الجديدة…'
      :(fmt(u.downloaded)+(u.total?' / '+fmt(u.total)+' · '+pct+'٪':''));
  }else $('updProgress').textContent='';
}
async function tick(){
  try{
    const s=await (await fetch('/v1/status')).json();
    $('ver').textContent='v'+s.version;
    const fresh=!!s.phoneConnected;
    $('liveDot').className='dotlive'+(fresh?' on':'');
    $('liveDot').parentElement.classList.toggle('live-on',fresh);
    if(window._wasFresh!==fresh){
      window._wasFresh=fresh;
      const banner=$('connBanner');
      banner.className='conn-banner show'+(fresh?' on':'');
      $('connBannerText').textContent=fresh
        ?('الموبايل متصل الآن'+(s.lastPhone?' ('+s.lastPhone+')':'')+' — اتصال مشفّر وجاهز لاستقبال الملفات')
        :(s.lastPhone?'الموبايل غير متصل دلوقتي — أول ما يرجع على نفس الشبكة هيتصل لوحده'
                     :'بانتظار اتصال الموبايل — امسح رمز QR من التطبيق مرة واحدة');
    }
    $('liveText').textContent=fresh?('متصل بالموبايل: '+(s.lastPhone||'الموبايل')+' — اتصال مشفّر وجاهز للنقل')
      :(s.lastPhone?('الموبايل مش متصل دلوقتي ('+s.lastPhone+'، آخر اتصال '+ago(Math.max(0,s.now-s.lastSeen))+') — هيتصل لوحده أول ما يرجع على نفس الشبكة'):'بانتظار الموبايل — امسح QR مرة واحدة وهيتصل لوحده بعد كده');
    renderUpdate(s.update);
    $('meta').innerHTML='الكمبيوتر: <b>'+esc(s.pcName)+'</b><br>عناوين الشبكة: <b>'+s.hosts.join(' ، ')+'</b><br>بصمة التشفير: <b>'+esc((s.fingerprint||'').slice(0,16))+'…</b><br>مجلد الاستقبال: <b>'+esc(s.folder)+'</b>';
    const act=s.transfers.filter(t=>!t.done||(s.now-t.updatedAt)<20);
    $('transfers').innerHTML=act.length?act.map(t=>{
      const pct=t.total?Math.min(100,Math.round(t.received*100/t.total)):100;
      const st=t.failed?'<div class="state err">'+esc(t.failed)+' — دوس إرسال تاني وهيكمّل من حيث وقف</div>'
        :t.done?'<div class="state ok">وصل بنجاح</div>'
        :'<div class="state">بيتنقل دلوقتي… '+pct+'٪'+(t.speedBps?' بسرعة '+fmt(t.speedBps)+'/ث':'')+'</div>';
      return '<div class="item"><div class="top"><span class="fname">'+esc(t.finalName||t.name)+'</span><span class="fmeta">'+fmt(t.received)+' / '+fmt(t.total)+'</span></div><div class="bar"><i style="width:'+pct+'%"></i></div>'+st+'</div>';
    }).join(''):'<div class="empty"><div class="big" aria-hidden="true">◎</div>لسه ما فيش ملفات بتتنقل.</div>';
    $('files').innerHTML=s.files.length?s.files.map(f=>
      '<div class="item"><div class="top"><span class="fname">'+esc(f.name)+'</span><span class="fmeta">'+fmt(f.size)+' · '+new Date(f.at*1000).toLocaleString('ar-EG')+'</span></div></div>'
    ).join(''):'<div class="empty">المجلد فاضي لحد دلوقتي.</div>';
  }catch(e){}
}
tick();setInterval(tick,800);
</script>
</body>
</html>`

// Favicon: same و connection-path mark as the dashboard header logo.
const faviconSVG = `<svg viewBox="0 0 512 512" xmlns="http://www.w3.org/2000/svg"><defs><linearGradient id="wbg" x1="0" y1="1" x2="1" y2="0"><stop offset="0" stop-color="#082f3f"/><stop offset="1" stop-color="#0e7490"/></linearGradient></defs><rect width="512" height="512" rx="115" fill="url(#wbg)"/><g fill="none" stroke="#eef3ff" stroke-linecap="round"><rect x="64" y="92" width="132" height="96" rx="18" stroke-width="22"/><path d="M130 196v28M96 228h68" stroke-width="18"/><circle cx="340" cy="178" r="66" stroke-width="44"/><path d="M374 224c30 108-44 184-140 184-46 0-74-14-82-36" stroke-width="44"/><rect x="76" y="322" width="68" height="114" rx="20" stroke-width="22"/></g><g fill="#a3e635"><circle cx="226" cy="128" r="11"/><circle cx="254" cy="142" r="11"/><circle cx="340" cy="178" r="20"/><circle cx="110" cy="409" r="7"/></g></svg>`
