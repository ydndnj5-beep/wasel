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
    color:var(--text);min-height:100vh;line-height:1.6}
  .wrap{max-width:1180px;margin:auto;padding:clamp(16px,3vw,32px) clamp(12px,3vw,24px) 48px}
  header{display:flex;align-items:center;gap:16px;flex-wrap:wrap}
  .logo{flex:0 0 auto;width:58px;height:58px}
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
  .card{background:linear-gradient(180deg,var(--panel2),var(--panel));transition:border-color .25s ease;
    border:1px solid var(--line);border-radius:var(--radius-card);padding:var(--space);
    box-shadow:0 18px 40px #0006;min-width:0}
  .card h2{margin:0 0 6px;font-size:clamp(17px,2vw,20px)}
  .sub{color:var(--muted);font-size:14px;line-height:1.85;margin:0 0 16px}
  .qrbox{position:relative;width:min(248px,72vw);aspect-ratio:1;margin:8px auto 14px;
    background:#fff;border-radius:20px;padding:14px}
  .qrbox img{width:100%;height:100%;display:block}
  .qrbox{border:2px solid #2dd4bf55}
  @media(prefers-reduced-motion:reduce){*{animation:none!important;transition:none!important}}
  .steps{display:grid;gap:10px;margin-top:18px}
  .step{display:flex;gap:12px;align-items:flex-start;background:#0a1322;
    border:1px solid var(--line);border-radius:16px;padding:12px 14px;font-size:14.5px;line-height:1.75}
  .num{flex:0 0 28px;height:28px;border-radius:50%;background:var(--grad);
    color:#04222b;font-weight:800;display:grid;place-items:center}
  .rowbtns{display:flex;gap:10px;flex-wrap:wrap;margin-top:16px}
  button{font:inherit;cursor:pointer;border-radius:var(--radius-control);
    min-height:48px;padding:11px 18px;border:1px solid var(--line);
    background:#0a1322;color:var(--text);transition:border-color .15s,transform .15s}
  button:hover{border-color:var(--teal)}
  button:focus-visible{outline:3px solid var(--cyan);outline-offset:2px}
  button.primary{background:var(--grad);color:#04222b;font-weight:800;border:0}
  .meta{font-size:13px;color:var(--muted);line-height:2;overflow-wrap:anywhere}
  .meta b{color:var(--text)}
  .empty{text-align:center;color:var(--muted);padding:30px 10px;line-height:2}
  .empty .big{font-size:36px;color:var(--teal)}
  .item{padding:14px 0;border-bottom:1px solid var(--line)}
  .item:last-child{border-bottom:0}
  .item .top{display:flex;justify-content:space-between;gap:12px;align-items:baseline;flex-wrap:wrap}
  .fname{font-weight:700;overflow-wrap:anywhere;min-width:0}
  .fmeta{color:var(--muted);font-size:13px}
  .bar{height:9px;background:#0a1322;border-radius:99px;overflow:hidden;margin-top:10px}
  .bar i{display:block;height:100%;width:0;border-radius:99px;transition:width .35s ease;background:linear-gradient(90deg,var(--teal),var(--cyan),var(--lime))}
  .state{font-size:13px;margin-top:7px;color:var(--muted)}
  .state.ok{color:var(--lime)} .state.err{color:var(--danger)}
  .state.paused{color:var(--amber)}
  .tbtns{display:flex;gap:8px;flex-wrap:wrap;margin-top:10px}
  .tbtns button{min-height:40px;padding:6px 16px;font-size:14px}
  .speed-diag{color:var(--muted);font-size:14px;line-height:1.9;margin-top:10px}
  .speed-diag b{color:var(--text)}
  footer{color:var(--muted);font-size:13px;text-align:center;margin-top:26px;line-height:2}
  .upd-msg{line-height:1.9;margin-top:12px}
  .upd-notes{color:var(--muted);white-space:pre-wrap;line-height:1.9;font-size:14px}
  button:disabled{opacity:.45;cursor:default}

  /* Calm motion only: one gentle fade on entrance. No pulsing,
     floating, shimmering or shaking anywhere (user feedback). */
  @keyframes rise{from{opacity:0}to{opacity:1}}
  header,.grid>.card,.stack>.card,.wrap>section.card{animation:rise .55s cubic-bezier(.22,.8,.32,1) both}
  .grid>.card:nth-child(1){animation-delay:.05s}
  .stack>.card:nth-child(1){animation-delay:.12s}
  .stack>.card:nth-child(2){animation-delay:.19s}
  .wrap>section.card{animation-delay:.26s}
  .dotlive{transition:background .35s,box-shadow .35s}
  .pill{transition:border-color .3s}
  button:active{opacity:.85}
  .item{animation:rise .4s ease both}
  @media(prefers-reduced-motion:reduce){
    header,.grid>.card,.stack>.card,.wrap>section.card,.item{animation:none}
  }

  .conn-banner{display:none;align-items:center;gap:12px;margin-top:20px;
    border-radius:18px;padding:16px 20px;font-weight:800;font-size:clamp(15px,2vw,18px);
    border:2px solid var(--line);background:var(--panel);color:var(--muted)}
  .conn-banner.show{display:flex;animation:rise .45s cubic-bezier(.22,.8,.32,1) both}
  .conn-banner.on{border-color:var(--lime);color:var(--text);
    background:linear-gradient(135deg,#a3e63522,#2dd4bf14)}
  .conn-banner .bigdot{flex:0 0 auto;width:16px;height:16px;border-radius:50%;background:#64748b}
  .conn-banner.on .bigdot{background:var(--lime);box-shadow:0 0 0 5px #a3e63522}
  .pill.live-on{border-color:var(--lime);color:var(--text)}
  @media(prefers-reduced-motion:reduce){.conn-banner.show{animation:none}}
  .phone-tools{display:flex;gap:10px;flex-wrap:wrap;align-items:center;margin:14px 0}
  .phone-tools input{flex:1 1 220px;min-height:48px;border-radius:var(--radius-control);
    border:1px solid var(--line);background:#0a1322;color:var(--text);
    padding:11px 16px;font:inherit}
  .crumbs{display:flex;gap:8px;flex-wrap:wrap;align-items:center;color:var(--muted);font-size:14px}
  .crumbs button{min-height:40px;padding:6px 14px}
  .phone-list{display:grid;gap:2px;max-height:520px;overflow:auto}
  .phone-item{display:flex;align-items:center;gap:12px;padding:11px 12px;border-radius:14px;
    border:1px solid transparent}
  .phone-item:hover{background:#0a1322;border-color:var(--line)}
  .phone-item .ic{flex:0 0 auto;width:40px;height:40px;border-radius:12px;display:grid;
    place-items:center;background:#0a1322;border:1px solid var(--line);font-size:19px}
  .phone-item .nm{font-weight:700;overflow-wrap:anywhere;min-width:0}
  .phone-item .mt{color:var(--muted);font-size:12.5px}
  .phone-item input[type=checkbox]{width:22px;height:22px;accent-color:var(--teal);flex:0 0 auto}
  .phone-item .grow{flex:1;min-width:0;text-align:start}
  .phone-state{color:var(--muted);line-height:2;padding:18px 6px;text-align:center}
  .phone-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(150px,1fr));gap:12px}
  .phone-card{position:relative;border:1px solid var(--line);border-radius:16px;
    overflow:hidden;background:#0a1322;text-align:start;padding:0;min-height:0}
  .phone-card .thumb{width:100%;aspect-ratio:4/3;object-fit:cover;display:block;background:#111e36}
  .phone-card .ph{width:100%;aspect-ratio:4/3;display:grid;place-items:center;
    font-size:40px;background:#111e36}
  .thumbwrap{position:relative;background:#111e36}
  .thumbwrap .ph{position:absolute;inset:0}
  .thumbwrap .thumb{position:relative;opacity:0;transition:opacity .25s}
  .thumbwrap .thumb.ok{opacity:1}
  .thumbwrap .ph small{font-size:12px;color:var(--muted);display:block;text-align:center}
  .phone-card .cap{padding:9px 11px}
  .phone-card .nm{font-weight:700;font-size:13.5px;overflow-wrap:anywhere;
    display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
  .phone-card .mt{color:var(--muted);font-size:12px}
  .phone-card input[type=checkbox]{position:absolute;top:8px;inset-inline-start:8px;
    width:24px;height:24px;accent-color:var(--teal);z-index:2;
    background:#0a1322cc;border-radius:6px}
  .phone-card.sel{border-color:var(--teal);box-shadow:0 0 0 2px #2dd4bf55}
  .skel{display:grid;grid-template-columns:repeat(auto-fill,minmax(150px,1fr));gap:12px}
  .skel i{display:block;aspect-ratio:4/3;border-radius:16px;background:#111e36;
    border:1px solid var(--line)}
  .lightbox{position:fixed;inset:0;background:#04070fd9;z-index:50;display:none;
    place-items:center;padding:22px}
  .lightbox.show{display:grid}
  .lightbox img{max-width:min(1100px,96vw);max-height:82vh;border-radius:16px;
    box-shadow:0 24px 70px #000c}
  .lightbox .cap{color:var(--text);text-align:center;margin-top:12px;font-weight:700}
  .lightbox .bar2{display:flex;gap:10px;justify-content:center;margin-top:12px;flex-wrap:wrap}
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
      <button id="refreshBtn" onclick="refreshAll()" title="تحديث الاتصال والقوائم (F5)">⟳ تحديث</button>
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
        <div class="speed-diag" id="speedDiag"></div>
        <div id="transfers"><div class="empty"><div class="big" aria-hidden="true">◎</div>لسه ما فيش ملفات بتتنقل.<br>أول ما تدوس «إرسال» من الموبايل هتشوف التقدم هنا لحظة بلحظة.</div></div>
      </div>
      <div class="card">
        <h2>وصلت إلى الكمبيوتر</h2>
        <div id="files"><div class="empty">المجلد فاضي لحد دلوقتي.</div></div>
      </div>
    </section>
  </div>

  <section class="card" style="margin-top:20px">
    <h2>النقل بالكابل (أسرع حاجة) ⚡</h2>
    <p class="sub">لو الواي فاي عندك 2.4GHz وسرعة النقل قليلة، الكابل هو الحل: النقل بيعدي في كابل USB مباشرة بسرعة أكبر بكتير، وبرضه من غير ما يسحب من الباقة.</p>
    <div class="steps">
      <div class="step"><span class="num">١</span><span>وصّل الموبايل بالكمبيوتر بكابل USB (كابل الشحن نفسه).</span></div>
      <div class="step"><span class="num">٢</span><span>على الموبايل: افتح واصل ودوس «فتح إعدادات ربط USB» في خانة الكابل، وفعّل «ربط USB / USB tethering».</span></div>
      <div class="step"><span class="num">٣</span><span><b>اقفل بيانات الهاتف</b> على الموبايل، عشان الكمبيوتر ما يستخدمش باقتك في أي حاجة تانية. واصل نفسه بينقل محليًا بس ومش بيطلع على الإنترنت أبدًا.</span></div>
      <div class="step"><span class="num">٤</span><span>خلاص — واصل هيكتشف الكابل لوحده ويحوّل النقل عليه. لو فصلت الكابل هيرجع للواي فاي لوحده ويكمّل النقل من مكانه.</span></div>
    </div>
    <div class="speed-diag" id="cableState" role="status" aria-live="polite">الكابل مش متوصل دلوقتي — النقل شغال على الواي فاي.</div>
  </section>

  <section class="card" style="margin-top:20px">
    <h2>ملفات الموبايل</h2>
    <p class="sub">شوف ملفات موبايلك من هنا واختار اللي عايزه ونزّله على الكمبيوتر. لازم تفعّل «السماح للكمبيوتر بتصفح ملفاتي» من تطبيق الموبايل الأول — وتقدر تقفله في أي وقت.</p>
    <div class="crumbs" id="phoneCrumbs"></div>
    <div class="phone-tools">
      <input id="phoneSearch" type="search" placeholder="ابحث في كل ملفات الموبايل…" oninput="phoneSearchInput()">
      <button onclick="loadPhone(phonePath,true)">⟳ تحديث القائمة</button>
      <button class="primary" id="phoneDownloadBtn" onclick="downloadSelected()" disabled>تنزيل المحدد</button>
      <button onclick="openExplorer()">فتح في مستكشف ويندوز</button>
    </div>
    <div class="speed-diag" id="explorerMsg">تقدر كمان تشوف ملفات موبايلك جوه «مستكشف ويندوز» نفسه وتنسخ منها على الكمبيوتر (للقراءة والنسخ من الموبايل بس، ولازم تصفح الملفات يكون مفعّل على الموبايل). الملفات الكبيرة أوي (أكتر من 50 ميجا) نزّلها من هنا، لأن مستكشف ويندوز ليه حد افتراضي لحجم الملف.</div>
    <div id="phoneState" class="phone-state">دوس «تصفح ملفات الموبايل» عشان تشوف ملفاتك هنا.</div>
    <div class="rowbtns" id="phoneStartRow">
      <button class="primary" onclick="loadPhone('root')">تصفح ملفات الموبايل</button>
    </div>
    <div class="phone-list" id="phoneList"></div>
    <div class="rowbtns"><button id="phoneMoreBtn" onclick="loadMorePhone()" style="display:none">عرض المزيد</button></div>
    <div class="lightbox" id="lightbox" role="dialog" aria-label="معاينة الصورة">
      <div>
        <img id="lightImg" alt="معاينة">
        <div class="cap" id="lightCap"></div>
        <div class="bar2">
          <button class="primary" id="lightDownload">تنزيل الصورة دي</button>
          <button onclick="closeLightbox()">إغلاق</button>
        </div>
      </div>
    </div>
  </section>

  <section class="card" style="margin-top:20px">
    <h2>التحديثات</h2>
    <p class="sub">البرنامج بيتحقق من التحديثات لوحده عند الفتح. لو في نسخة جديدة دوس «حدّث النسخة» وهي هتنزّل وتتحقق من بصمتها وتتثبّت ويعيد البرنامج تشغيل نفسه — من غير روابط ومن غير إعادة تسطيب ولا مسح QR من جديد.</p>
    <div class="rowbtns">
      <button class="primary" id="updateBtn" onclick="handleUpdate()">حدّث النسخة</button>
      <button id="quitBtn" onclick="quitApp()">إغلاق البرنامج</button>
    </div>
    <div class="upd-msg" id="updMsg"></div>
    <div class="upd-notes" id="updNotes"></div>
    <div class="bar" id="updBar" style="display:none"><i id="updBarFill"></i></div>
    <div class="state" id="updProgress"></div>
  </section>

  <footer>لأسرع نقل: وصّل كابل USB من خانة «النقل بالكابل»، أو خلي الجهازين على واي فاي 5GHz وقريبين من الراوتر.<br>النقل بيتم داخل شبكتك المحلية مباشرة ومشفّر بـ TLS — الملفات لا تمر على الإنترنت ولا على أي خادم خارجي.<br>واصل <span id="ver"></span></footer>
</div>
<script>
const $=id=>document.getElementById(id);
function eta(t){if(!t.speedBps||t.received>=t.total)return 'ثواني';const s=Math.ceil((t.total-t.received)/t.speedBps);if(s<60)return s+' ثانية';if(s<3600)return Math.floor(s/60)+' دقيقة و '+(s%60)+' ثانية';return Math.floor(s/3600)+' ساعة و '+Math.floor(s%3600/60)+' دقيقة'}
function fmt(n){const u=['B','KB','MB','GB','TB'];let i=0;while(n>=1024&&i<u.length-1){n/=1024;i++}return n.toFixed(i?1:0)+' '+u[i]}
function esc(s){return s.replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]))}
async function openFolder(){await fetch('/v1/open-folder',{method:'POST'})}
async function quitApp(){
  if(!confirm('تقفل برنامج واصل؟ الموبايل مش هيقدر ينقل ملفات لحد ما تفتحه تاني.'))return;
  document.body.innerHTML='<div style="display:grid;place-items:center;min-height:100vh;font-family:Segoe UI,Tahoma,sans-serif;color:#eef3ff;text-align:center;padding:24px"><div><h1>واصل اتقفل</h1><p>افتح البرنامج تاني وقت ما تحتاج تنقل ملفات.</p></div></div>';
  try{await fetch('/v1/quit',{method:'POST'})}catch(e){}
}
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

// Keyed list rendering (v1.6.0 flicker fix): rows are created once per
// transfer/file id and updated in place on every tick — never rebuilt —
// so a transferring file no longer disappears and reappears.
const transferEls=new Map(), fileEls=new Map();
let transfersEmptyShown=false, filesEmptyShown=false, lastSpeedText='';
function transferStateText(t,pct){
  if(t.state==='cancelled')return ['اتلغى النقل','err'];
  if(t.done||t.state==='done')return [t.kind==='group'?('وصل المجلد كامل ('+t.filesDone+' ملف) — هتلاقيه في مجلد الاستقبال'):'وصل بنجاح','ok'];
  if(t.state==='paused')return ['موقوف مؤقتًا — دوس «استئناف» وهيكمّل من حيث وقف','paused'];
  if(t.state==='preparing')return ['بنجهّز المجلد وبنعدّ ملفاته…',''];
  if(t.state==='failed'||t.failed)return [(t.failed||'حصلت مشكلة')+' — دوس «استئناف» وهيكمّل من حيث وقف','err'];
  let txt='بينقل دلوقتي… '+pct+'٪';
  if(t.kind==='group'&&t.filesTotal)txt+=' · '+t.filesDone+' من '+t.filesTotal+' ملف';
  if(t.speedBps)txt+=' بسرعة '+fmt(t.speedBps)+'/ث · فاضل '+eta(t);
  return [txt,''];
}
async function transferControl(id,action){
  if(action==='cancel'&&!confirm('تلغي النقل ده؟ الجزء اللي وصل هيتمسح.'))return;
  try{await fetch('/v1/transfer/control',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({id,action})})}catch(e){}
  tick();
}
function renderTransfers(s){
  const box=$('transfers');
  const act=s.transfers.filter(t=>!t.groupId&&(!t.done||(s.now-t.updatedAt)<30||t.state==='cancelled'&&(s.now-t.updatedAt)<30));
  if(!act.length){
    if(!transfersEmptyShown){
      transferEls.clear();
      box.innerHTML='<div class="empty"><div class="big" aria-hidden="true">◎</div>لسه ما فيش ملفات بتتنقل.<br>أول ما تدوس «إرسال» من الموبايل أو تختار ملفات من تحت هتشوف التقدم هنا.</div>';
      transfersEmptyShown=true;
    }
    return;
  }
  if(transfersEmptyShown){box.innerHTML='';transfersEmptyShown=false}
  const seen=new Set();
  for(const t of act){
    seen.add(t.id);
    let el=transferEls.get(t.id);
    if(!el){
      el=document.createElement('div');el.className='item';el.dataset.id=t.id;
      el.innerHTML='<div class="top"><span class="fname"></span><span class="fmeta"></span></div>'
        +'<div class="bar"><i></i></div><div class="state"></div>'
        +'<div class="tbtns"><button data-act="pause">إيقاف مؤقت</button>'
        +'<button data-act="resume">استئناف</button>'
        +'<button data-act="cancel">إلغاء النقل</button></div>';
      el.querySelectorAll('button').forEach(b=>b.onclick=()=>transferControl(t.id,b.dataset.act));
      transferEls.set(t.id,el);
    }
    const pct=t.total?Math.min(100,Math.round(t.received*100/t.total)):(t.done?100:0);
    el.querySelector('.fname').textContent=(t.kind==='group'?'📁 ':'')+(t.finalName||t.name);
    el.querySelector('.fmeta').textContent=fmt(t.received)+' / '+fmt(t.total);
    el.querySelector('.bar i').style.width=pct+'%';
    const [txt,cls]=transferStateText(t,pct);
    const st=el.querySelector('.state');
    if(st.textContent!==txt)st.textContent=txt;
    st.className='state'+(cls?' '+cls:'');
    const showPause=t.state==='active'||t.state==='preparing';
    const showResume=t.state==='paused'||t.state==='failed';
    const showCancel=!t.done&&t.state!=='cancelled';
    el.querySelector('[data-act="pause"]').style.display=showPause?'':'none';
    el.querySelector('[data-act="resume"]').style.display=showResume?'':'none';
    el.querySelector('[data-act="cancel"]').style.display=showCancel?'':'none';
    box.appendChild(el); // reorders without recreating the row
  }
  for(const [id,el] of transferEls){
    if(!seen.has(id)){el.remove();transferEls.delete(id)}
  }
}
function renderFiles(s){
  const box=$('files');
  if(!s.files.length){
    if(!filesEmptyShown){fileEls.clear();box.innerHTML='<div class="empty">المجلد فاضي لحد دلوقتي.</div>';filesEmptyShown=true}
    return;
  }
  if(filesEmptyShown){box.innerHTML='';filesEmptyShown=false}
  const seen=new Set();
  for(const f of s.files){
    const key=f.name+'|'+f.at+'|'+f.size;
    seen.add(key);
    let el=fileEls.get(key);
    if(!el){
      el=document.createElement('div');el.className='item';
      el.innerHTML='<div class="top"><span class="fname"></span><span class="fmeta"></span></div>';
      el.querySelector('.fname').textContent=f.name;
      el.querySelector('.fmeta').textContent=fmt(f.size)+' · '+new Date(f.at*1000).toLocaleString('ar-EG');
      fileEls.set(key,el);
    }
    box.appendChild(el);
  }
  for(const [key,el] of fileEls){
    if(!seen.has(key)){el.remove();fileEls.delete(key)}
  }
}
let lastCableText='';
function renderCable(s){
  const c=s.cable||{};
  let txt;
  if(c.phoneLink==='cable'&&s.phoneState==='connected'){
    txt='<b>متصل بالكابل ⚡</b> — النقل شغال على كابل USB بأعلى سرعة.'
      +(c.mobileDataOn?'<br><b>تنبيه:</b> بيانات الهاتف شغالة على الموبايل — اقفلها عشان الكمبيوتر ما يسحبش من باقتك في حاجة تانية.':'');
  }else if(c.present){
    txt='<b>الكابل متوصل بالكمبيوتر</b> — فعّل «ربط USB» على الموبايل واقفل بيانات الهاتف، وواصل هيحوّل لوحده.';
  }else{
    txt='الكابل مش متوصل دلوقتي — النقل شغال على الواي فاي. وصّل كابل USB وفعّل «ربط USB» على الموبايل لأسرع نقل.';
  }
  if(txt!==lastCableText){lastCableText=txt;$('cableState').innerHTML=txt}
}
function renderSpeedDiag(s){
  const d=s.speed||{};
  let txt='';
  if(d.band&&d.band!=='غير معروف'){
    txt='شبكة الموبايل: <b>'+esc(d.band)+'</b>'
      +(d.linkMbps?' · سرعة الرابط '+d.linkMbps+' Mbps':'')
      +(d.rssi?' · الإشارة '+d.rssi+' dBm':'')
      +(d.lastSpeedBps?' · آخر سرعة نقل '+fmt(d.lastSpeedBps)+'/ث':'')
      +'<br>'+esc(d.advice||'');
  }else if(d.advice){
    txt=esc(d.advice);
  }
  if(txt!==lastSpeedText){lastSpeedText=txt;$('speedDiag').innerHTML=txt}
}
async function openExplorer(){
  const m=$('explorerMsg');
  m.textContent='بنفتح ملفات الموبايل في مستكشف ويندوز…';
  try{
    const r=await (await fetch('/v1/explorer/open',{method:'POST'})).json();
    m.textContent=r.ok
      ?'اتفتح مستكشف ويندوز على ملفات موبايلك. انسخ أي ملف أو مجلد منه على الكمبيوتر وهيتنزّل من الموبايل على طول (لازم تصفح الملفات يكون مفعّل على الموبايل). الملفات أكبر من 50 ميجا نزّلها من قسم «ملفات الموبايل» هنا.'
      :(r.error||'تعذر فتح مستكشف ويندوز.');
  }catch(e){m.textContent='تعذر فتح مستكشف ويندوز. جرّب تاني.'}
}

async function tick(){
  try{
    const s=await (await fetch('/v1/status')).json();
    $('ver').textContent='v'+s.version;
    const pstate=s.phoneState||(s.phoneConnected?'connected':'disconnected');
    const fresh=pstate==='connected';
    $('liveDot').className='dotlive'+(fresh?' on':'');
    $('liveDot').parentElement.classList.toggle('live-on',fresh);
    if(window._wasState!==pstate){
      const prev=window._wasState;
      window._wasState=pstate;
      const banner=$('connBanner');
      banner.className='conn-banner show'+(fresh?' on':'');
      $('connBannerText').textContent=fresh
        ?('الموبايل متصل الآن'+(s.lastPhone?' ('+s.lastPhone+')':'')+((s.cable&&s.cable.phoneLink==='cable')?' — بالكابل ⚡ أسرع حاجة':' — بالواي فاي')+' · اتصال مشفّر وجاهز لاستقبال الملفات')
        :pstate==='waking'
          ?'التلفون نايم أو بيصحى (الشاشة مقفولة) — الاتصال بيرجع لوحده، دوس «تحديث» لو عايز تسرّعه'
          :(s.lastPhone?'الموبايل غير متصل دلوقتي — أول ما يرجع على نفس الشبكة هيتصل لوحده'
                       :'بانتظار اتصال الموبايل — امسح رمز QR من التطبيق مرة واحدة');
      // Automatic recovery: phone came back -> reload list + thumbs.
      if(fresh&&(prev==='waking'||prev==='disconnected')&&phoneAttempted&&!phoneBusy){
        loadPhone(phonePath,true);
      }
    }
    $('liveText').textContent=fresh?('متصل بالموبايل: '+(s.lastPhone||'الموبايل')+((s.cable&&s.cable.phoneLink==='cable')?' — بالكابل ⚡':' — بالواي فاي')+' · اتصال مشفّر وجاهز للنقل')
      :pstate==='waking'?('التلفون نايم/بيصحى ('+(s.lastPhone||'الموبايل')+'، آخر رد '+ago(Math.max(0,s.now-s.lastSeen))+') — هيرجع لوحده حتى والشاشة مقفولة')
      :(s.lastPhone?('الموبايل مش متصل دلوقتي ('+s.lastPhone+'، آخر اتصال '+ago(Math.max(0,s.now-s.lastSeen))+') — هيتصل لوحده أول ما يرجع على نفس الشبكة'):'بانتظار الموبايل — امسح QR مرة واحدة وهيتصل لوحده بعد كده');
    renderUpdate(s.update);
    $('meta').innerHTML='الكمبيوتر: <b>'+esc(s.pcName)+'</b><br>عناوين الشبكة: <b>'+s.hosts.join(' ، ')+'</b><br>بصمة التشفير: <b>'+esc((s.fingerprint||'').slice(0,16))+'…</b><br>مجلد الاستقبال: <b>'+esc(s.folder)+'</b>';
    renderTransfers(s);
    renderFiles(s);
    renderSpeedDiag(s);
    renderCable(s);
  }catch(e){}
}
let phonePath='root',phoneEntries=[],phoneLoaded=false,phoneBusy=false,phoneAttempted=false,phonePendingRefresh=false;
let phoneTotal=0,phoneQuery='',phoneSearchTimer=null;
const phoneSel=new Map();
const kindIcon={folder:'📁',image:'🖼️',video:'🎬',audio:'🎵',doc:'📄',file:'📦'};
const crumbNames={'root':'ملفات الموبايل','fs:':'كل مجلدات التلفون','media:images':'الصور','media:video':'الفيديو','media:audio':'الصوت','media:downloads':'التنزيلات','media:docs':'المستندات'};
let phoneStack=[];
const PAGE=120;
function renderCrumbs(){
  let html='<button onclick="goPhone(\'root\',true)">ملفات الموبايل</button>';
  phoneStack.forEach((c,i)=>{html+='<span>‹</span><button onclick="goCrumb('+i+')">'+esc(c.name)+'</button>'});
  if(phoneQuery)html+='<span>‹</span><span>نتائج البحث عن «'+esc(phoneQuery)+'»</span>';
  $('phoneCrumbs').innerHTML=phoneLoaded?html:'';
}
function goCrumb(i){const c=phoneStack[i];phoneStack=phoneStack.slice(0,i);phoneQuery='';$('phoneSearch').value='';loadPhone(c.path)}
function goPhone(path,reset){if(reset){phoneStack=[];phoneQuery='';$('phoneSearch').value=''}loadPhone(path)}
function phoneSkeleton(){
  $('phoneList').innerHTML='<div class="skel" aria-hidden="true">'+'<i></i>'.repeat(8)+'</div>';
}
async function fetchPhonePage(offset,refresh){
  const body={path:phonePath,offset:offset,limit:PAGE,refresh:!!refresh};
  if(phoneQuery)body.query=phoneQuery;
  return await (await fetch('/v1/phone/list',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)})).json();
}
async function loadPhone(path,refresh){
  phoneAttempted=true;
  if(phoneBusy){phonePendingRefresh=true;return}
  phoneBusy=true;
  phonePath=path;
  $('phoneState').textContent='بنجيب ملفات الموبايل…';
  phoneSkeleton();
  try{
    const r=await fetchPhonePage(0,refresh);
    if(!r.ok){
      phoneEntries=[];phoneLoaded=false;phoneTotal=0;
      $('phoneState').textContent=r.error||'تعذر تصفح ملفات الموبايل.';
      $('phoneStartRow').style.display='';
    }else{
      phoneEntries=r.entries||[];phoneTotal=r.total||phoneEntries.length;phoneLoaded=true;
      $('phoneState').textContent=phoneEntries.length
        ?('عرض '+phoneEntries.length+' من '+phoneTotal+' ملف'+(r.hint==='downloads_hint'?' — ولو في ملفات ناقصة في التنزيلات، اختار مجلد Download من تطبيق الموبايل مرة واحدة.':''))
        :(phoneQuery?'مفيش نتائج مطابقة لبحثك.':'المجلد ده فاضي.');
      $('phoneStartRow').style.display='none';
    }
  }catch(e){$('phoneState').textContent='تعذر الاتصال بالموبايل. جرّب «تحديث» فوق.'}
  phoneBusy=false;renderCrumbs();renderPhoneList();updateDownloadBtn();
  if(phonePendingRefresh){phonePendingRefresh=false;loadPhone(phonePath,true)}
}
async function loadMorePhone(){
  if(phoneBusy||phoneEntries.length>=phoneTotal)return;
  phoneBusy=true;
  const b=$('phoneMoreBtn');b.disabled=true;b.textContent='بنحمّل المزيد…';
  try{
    const r=await fetchPhonePage(phoneEntries.length,false);
    if(r.ok){
      phoneEntries=phoneEntries.concat(r.entries||[]);
      phoneTotal=r.total||phoneTotal;
      $('phoneState').textContent='عرض '+phoneEntries.length+' من '+phoneTotal+' ملف';
    }
  }catch(e){}
  phoneBusy=false;b.disabled=false;b.textContent='عرض المزيد';
  renderPhoneList();
}
function phoneSearchInput(){
  clearTimeout(phoneSearchTimer);
  phoneSearchTimer=setTimeout(()=>{
    phoneQuery=$('phoneSearch').value.trim();
    if(phoneLoaded||phoneQuery)loadPhone(phonePath);
  },350);
}
function openPhoneDir(id,name){phoneStack.push({path:id,name});phoneQuery='';$('phoneSearch').value='';loadPhone(id)}
function toggleSel(id,name,size,checked,isDir){
  if(checked)phoneSel.set(id,{id,name,size,isDir:!!isDir});else phoneSel.delete(id);
  updateDownloadBtn();
  const card=document.querySelector('[data-card="'+CSS.escape(id)+'"]');
  if(card)card.classList.toggle('sel',checked);
}
function updateDownloadBtn(){
  const b=$('phoneDownloadBtn');
  b.disabled=phoneSel.size===0;
  b.textContent=phoneSel.size?('تنزيل المحدد ('+phoneSel.size+')'):'تنزيل المحدد';
  $('phoneMoreBtn').style.display=(phoneLoaded&&phoneEntries.length<phoneTotal)?'':'none';
}
let thumbObserver=null;
function observeThumbs(){
  if(thumbObserver)thumbObserver.disconnect();
  thumbObserver=new IntersectionObserver(es=>{
    es.forEach(en=>{
      if(en.isIntersecting){
        const img=en.target;
        if(img.dataset.src){img.src=img.dataset.src}
        thumbObserver.unobserve(img);
      }
    });
  },{root:null,rootMargin:'400px'});
  document.querySelectorAll('img[data-src]').forEach(i=>thumbObserver.observe(i));
}
function thumbOk(img){img.classList.add('ok');img.dataset.failed=''}
function thumbError(img){
  // Screen-off/slow phone: never leave a permanently blank tile.
  // Retry with cache-busting, then keep a labeled placeholder that
  // the refresh button re-requests.
  const tries=+(img.dataset.tries||0);
  if(tries<8){
    img.dataset.tries=tries+1;
    setTimeout(()=>{img.src=img.dataset.src+'&r='+(tries+1)+'&t='+Date.now()},
      Math.min(1500*(tries+1),8000));
  }else{
    img.dataset.failed='1';
    const ph=img.parentElement.querySelector('.ph');
    if(ph)ph.innerHTML='🖼️<small>الصورة لسه ما وصلتش — دوس تحديث</small>';
  }
}
function retryFailedThumbs(){
  document.querySelectorAll('img.thumb[data-failed="1"]').forEach(img=>{
    img.dataset.tries=0;img.dataset.failed='';
    img.src=img.dataset.src+'&r=refresh&t='+Date.now();
  });
}
function renderPhoneList(){
  const list=phoneEntries;
  const grid=list.some(e=>e.thumb);
  $('phoneList').innerHTML=(grid?'<div class="phone-grid">':'')+list.map(e=>{
    const meta=e.isDir?'مجلد — علّم المربع عشان تنزّله كله بملفاته':(fmt(e.size)+(e.at?' · '+new Date(e.at*1000).toLocaleDateString('ar-EG'):''));
    const check='<input type="checkbox" '+(phoneSel.has(e.id)?'checked':'')
      +' onchange="toggleSel(this.dataset.id,this.dataset.name,+this.dataset.size,this.checked,this.dataset.isdir==\'1\')"'
      +' data-id="'+esc(e.id)+'" data-name="'+esc(e.name)+'" data-size="'+e.size+'" data-isdir="'+(e.isDir?1:0)+'" aria-label="اختيار '+esc(e.name)+(e.isDir?' (مجلد كامل)':'')+'">';
    if(e.thumb&&!e.isDir){
      const src='/v1/phone/thumb?id='+encodeURIComponent(e.id)+'&at='+e.at;
      return '<div class="phone-card'+(phoneSel.has(e.id)?' sel':'')+'" data-card="'+esc(e.id)+'">'+check
        +'<button style="border:0;background:none;padding:0;width:100%;min-height:0" onclick="openLightbox(this.dataset.id,this.dataset.name,+this.dataset.size,'+e.at+')" data-id="'+esc(e.id)+'" data-name="'+esc(e.name)+'" data-size="'+e.size+'" aria-label="معاينة '+esc(e.name)+'">'
        +'<span class="thumbwrap"><span class="ph">'+(kindIcon[e.kind]||kindIcon.file)+'<small>بنحمّل الصورة…</small></span><img class="thumb" data-src="'+src+'" alt="'+esc(e.name)+'" loading="lazy" onload="thumbOk(this)" onerror="thumbError(this)"></span>'
        +'<div class="cap"><div class="nm">'+esc(e.name)+'</div><div class="mt">'+meta+'</div></div></button></div>';
    }
    const nameBtn=e.isDir
      ?'<button class="grow" style="border:0;background:none;padding:0;min-height:40px" onclick="openPhoneDir(this.dataset.id,this.dataset.name)" data-id="'+esc(e.id)+'" data-name="'+esc(e.name)+'"><span class="nm">'+esc(e.name)+'</span><div class="mt">'+meta+'</div></button>'
      :'<div class="grow"><span class="nm">'+esc(e.name)+'</span><div class="mt">'+meta+'</div></div>';
    return '<div class="phone-item">'+check+'<span class="ic" aria-hidden="true">'+(kindIcon[e.kind]||kindIcon.file)+'</span>'+nameBtn+'</div>';
  }).join('')+(grid?'</div>':'')+(phoneLoaded&&!list.length?'<div class="phone-state">مفيش ملفات هنا.</div>':'');
  observeThumbs();
  updateDownloadBtn();
}
let lightItem=null;
function openLightbox(id,name,size,at){
  lightItem={id:id,name:name,size:size};
  const li=$('lightImg');li.dataset.tries=0;
  li.onerror=()=>{const t=+(li.dataset.tries||0);if(t<3){li.dataset.tries=t+1;setTimeout(()=>{li.src='/v1/phone/thumb?v=preview&id='+encodeURIComponent(id)+'&at='+at+'&r='+(t+1)+'&t='+Date.now()},1500*(t+1))}};
  li.src='/v1/phone/thumb?v=preview&id='+encodeURIComponent(id)+'&at='+at;
  $('lightCap').textContent=name+' · '+fmt(size);
  $('lightbox').classList.add('show');
  $('lightDownload').onclick=async()=>{if(!lightItem)return;phoneSel.set(lightItem.id,lightItem);closeLightbox();await downloadSelected()};
}
function closeLightbox(){$('lightbox').classList.remove('show');$('lightImg').removeAttribute('src')}
document.addEventListener('keydown',e=>{if(e.key==='Escape')closeLightbox()});
async function downloadSelected(){
  if(!phoneSel.size)return;
  const items=[...phoneSel.values()];
  $('phoneDownloadBtn').disabled=true;
  $('phoneDownloadBtn').textContent='بنطلب التنزيل من الموبايل…';
  try{
    const r=await (await fetch('/v1/phone/download',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({items})})).json();
    if(r.ok){
      phoneSel.clear();renderPhoneList();
      $('phoneState').textContent='بدأ تنزيل '+r.queued+' عنصر (ملفات ومجلدات) — هتشوف التقدم في «النقل الآن» فوق، وتقدر توقف مؤقتًا أو تلغي من هناك، والملفات هتوصل لمجلد الاستقبال بنفس ترتيب مجلداتها.';
    }else $('phoneState').textContent='تعذر طلب التنزيل. جرّب تاني.';
  }catch(e){$('phoneState').textContent='تعذر طلب التنزيل. جرّب تاني.'}
  updateDownloadBtn();tick();
}
async function refreshAll(){
  const b=$('refreshBtn');
  b.disabled=true;const old=b.textContent;b.textContent='⟳ بنحدّث…';
  window._wasState=undefined;
  await tick();
  retryFailedThumbs();
  if(phoneAttempted)await loadPhone(phonePath,true);
  b.disabled=false;b.textContent=old;
}
document.addEventListener('keydown',e=>{
  if(e.key==='F5'||((e.ctrlKey||e.metaKey)&&(e.key==='r'||e.key==='R'))){
    e.preventDefault();refreshAll();
  }
});
tick();setInterval(tick,800);
</script>
</body>
</html>`

// Favicon: same و connection-path mark as the dashboard header logo.
const faviconSVG = `<svg viewBox="0 0 512 512" xmlns="http://www.w3.org/2000/svg"><defs><linearGradient id="wbg" x1="0" y1="1" x2="1" y2="0"><stop offset="0" stop-color="#082f3f"/><stop offset="1" stop-color="#0e7490"/></linearGradient></defs><rect width="512" height="512" rx="115" fill="url(#wbg)"/><g fill="none" stroke="#eef3ff" stroke-linecap="round"><rect x="64" y="92" width="132" height="96" rx="18" stroke-width="22"/><path d="M130 196v28M96 228h68" stroke-width="18"/><circle cx="340" cy="178" r="66" stroke-width="44"/><path d="M374 224c30 108-44 184-140 184-46 0-74-14-82-36" stroke-width="44"/><rect x="76" y="322" width="68" height="114" rx="20" stroke-width="22"/></g><g fill="#a3e635"><circle cx="226" cy="128" r="11"/><circle cx="254" cy="142" r="11"/><circle cx="340" cy="178" r="20"/><circle cx="110" cy="409" r="7"/></g></svg>`
