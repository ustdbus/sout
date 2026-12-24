package main

import (
	"net/http"
	"strings"
)

var indexHTML string

func init() {
	indexHTML = strings.Replace(indexHTMLTemplate, "/* QRCODE_JS */", qrcodeMinJS, 1)
	for key, uri := range ozAssetData {
		indexHTML = strings.ReplaceAll(indexHTML, key, uri)
	}
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
	_, _ = w.Write([]byte(indexHTML))
}

const indexHTMLTemplate = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>sout - 节点与分流管理</title>
<script>try{var t=localStorage.getItem('sout.theme')||'forest';if(t!=='classic'){document.documentElement.setAttribute('data-theme',t);}}catch(e){}</script>
<style>
:root{
  color-scheme: dark;
  --bg:#0e1117; --panel:#161b22; --card:#1b212b; --line:#2d333b; --text:#e6edf3;
  --dim:#8b949e; --accent:#58a6ff; --accent-hover:#79b8ff; --ok:#3fb950; --warn:#d29922; --bad:#f85149;
  --on-accent:#0d1117; --on-ok:#ffffff; --badge-bg:#238636; --badge-fg:#ffffff;
  --btn-bg:#21262d; --surface-2:#161b22; --input-bg:#0d1117; --code-bg:#0e1117;
  --track:#30363d; --line-soft:#21262d; --toast-bg:#1f242c; --overlay:rgba(1,4,9,.75);
  --ok-solid:#238636; --ok-solid-hover:#2ea043;
  --accent-soft:rgba(88,166,255,.15); --accent-softer:rgba(88,166,255,.08);
  --accent-line:rgba(88,166,255,.3); --accent-glow:rgba(88,166,255,.25);
  --ok-soft:rgba(63,185,80,.15); --ok-line:rgba(63,185,80,.3);
  --warn-soft:rgba(210,153,34,.15); --warn-line:rgba(210,153,34,.3);
  --bad-soft:rgba(248,81,73,.1); --bad-line:rgba(248,81,73,.35);
  --hover:rgba(255,255,255,.02);
  --danger:var(--bad);
  --vine-tl-image:none; --vine-tr-image:none; --vine-bl-image:none; --vine-br-image:none; --vine-opacity:0;
  --art-filter:none; --deco-filter:none;
  --art-image:none; --art-size:auto; --art-pos:center; --art-opacity:0; --art-mask:none;
  --deco-image:none; --deco-size:auto; --deco-pos:center; --deco-opacity:0; --deco-mask:none;
  --extra-image:none; --extra-size:auto; --extra-pos:center; --extra-opacity:0; --extra-mask:none;
  --pattern-image:none; --pattern-size:auto; --pattern-position:0 0; --pattern-opacity:0;
  --glow-image:none; --glow-opacity:0; --glow-duration:26s;
  --bg-image:none; --header-accent:transparent; --font-display:inherit;
  --card-shadow:0 1px 3px rgba(0,0,0,.2);
}

/* ── 主题：绿野仙踪 · 魔法森林 ── */
html[data-theme="forest"]{
  color-scheme: dark;
  --bg:#0a0f14; --panel:#0f1a19; --card:#13221f; --line:#203c36; --text:#e7f4ef;
  --dim:#82a89c; --accent:#5eead4; --accent-hover:#9bf7e6; --ok:#8ee6a6; --warn:#f2c14e; --bad:#ff8f9a;
  --on-accent:#04120f; --on-ok:#05130e; --badge-bg:#2f9e7f; --badge-fg:#eafff8;
  --btn-bg:#122622; --surface-2:#0e1f1c; --input-bg:#081412; --code-bg:#071210;
  --track:#1e3f39; --line-soft:#122a26; --toast-bg:#102a25; --overlay:rgba(2,8,8,.8);
  --ok-solid:#2f9e7f; --ok-solid-hover:#3bb896;
  --accent-soft:rgba(94,234,212,.12); --accent-softer:rgba(94,234,212,.06);
  --accent-line:rgba(94,234,212,.32); --accent-glow:rgba(94,234,212,.24);
  --ok-soft:rgba(142,230,166,.12); --ok-line:rgba(142,230,166,.3);
  --warn-soft:rgba(242,193,78,.14); --warn-line:rgba(242,193,78,.32);
  --bad-soft:rgba(255,143,154,.1); --bad-line:rgba(255,143,154,.35);
  --hover:rgba(255,255,255,.035);
  --art-image:url("__OZ_FOREST_BG__"); --art-size:cover; --art-pos:center 34%; --art-opacity:.13; --art-blend:normal; --art-mask:linear-gradient(to bottom, transparent 0%, rgba(0,0,0,.3) 16%, #000 46%, #000 100%); --art-filter:blur(3px) saturate(1.2) brightness(.9);
  --deco-image:url("__OZ_FOREST_FG__"); --deco-size:min(700px, 62vw) auto; --deco-pos:left -6% bottom -10%; --deco-opacity:.2; --deco-mask:none;
  --extra-image:none;
  --vine-tl-image:url("__OZ_VINE_TL__"); --vine-tr-image:url("__OZ_VINE_TR__");
  --vine-bl-image:url("__OZ_VINE_BL__"); --vine-br-image:url("__OZ_VINE_BR__"); --vine-opacity:.42;
  --pattern-image:radial-gradient(circle at 18% 22%, rgba(94,234,212,.14) 0 1.2px, transparent 2px),radial-gradient(circle at 72% 64%, rgba(196,167,245,.12) 0 1px, transparent 1.8px),radial-gradient(circle at 41% 82%, rgba(240,166,202,.1) 0 1px, transparent 1.6px),repeating-linear-gradient(115deg, rgba(94,234,212,.025) 0 1px, transparent 1px 30px);
  --pattern-size:200px 200px,260px 260px,230px 230px,auto;
  --pattern-position:0 0,37px 53px,91px 17px,0 0;
  --pattern-opacity:.8;
  --glow-image:radial-gradient(700px 420px at 50% -6%, rgba(255,226,150,.13), transparent 66%),radial-gradient(560px 400px at 24% 32%, rgba(94,234,212,.16), transparent 70%),radial-gradient(520px 380px at 78% 26%, rgba(196,167,245,.12), transparent 72%),radial-gradient(420px 320px at 56% 86%, rgba(240,166,202,.06), transparent 72%);
  --glow-opacity:.9;
  --glow-duration:30s;
  --bg-image:radial-gradient(900px 520px at 10% -10%, rgba(94,234,212,.13), transparent 60%),radial-gradient(760px 460px at 92% 2%, rgba(196,167,245,.11), transparent 62%),radial-gradient(600px 400px at 50% 110%, rgba(240,166,202,.05), transparent 65%);
  --header-accent:linear-gradient(90deg,rgba(94,234,212,0),rgba(94,234,212,.55),rgba(196,167,245,.5),rgba(94,234,212,0));
  --card-shadow:0 1px 3px rgba(0,0,0,.4), 0 0 24px rgba(94,234,212,.03);
}
*{box-sizing:border-box}
html{background-color:var(--bg);background-image:var(--bg-image);background-attachment:fixed}
body{margin:0;background:transparent;color:var(--text);
  font:13px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif,ui-monospace}
/* 主题背景：静态花纹 + 缓慢漂移的光晕 */
html::before{content:"";position:fixed;inset:0;z-index:-1;pointer-events:none;
  background-image:var(--pattern-image);background-size:var(--pattern-size);background-position:var(--pattern-position);
  opacity:var(--pattern-opacity)}
html::after{content:"";position:fixed;inset:-12%;z-index:-1;pointer-events:none;
  background-image:var(--glow-image);background-repeat:no-repeat;
  opacity:var(--glow-opacity);
  animation:oz-drift var(--glow-duration,26s) ease-in-out infinite alternate,oz-breathe calc(var(--glow-duration,26s) / 3) ease-in-out infinite}
@keyframes oz-drift{from{transform:translate3d(-1.6%,-1.2%,0) scale(1.03)}to{transform:translate3d(1.6%,1.4%,0) scale(1.09)}}
@keyframes oz-breathe{0%,100%{opacity:var(--glow-opacity)}50%{opacity:calc(var(--glow-opacity) * .55)}}
@media (prefers-reduced-motion:reduce){html::after{animation:none}}
/* 主题插画与粒子层 */
.oz-scene{position:fixed;inset:0;z-index:-1;pointer-events:none;overflow:hidden}
.oz-scene .oz-layer{position:absolute;inset:0;background-repeat:no-repeat;-webkit-mask-repeat:no-repeat;mask-repeat:no-repeat;-webkit-mask-size:100% 100%;mask-size:100% 100%}
.oz-art{background-image:var(--art-image);background-size:var(--art-size);background-position:var(--art-pos);opacity:var(--art-opacity);mix-blend-mode:var(--art-blend,normal);filter:var(--art-filter,none);-webkit-mask-image:var(--art-mask);mask-image:var(--art-mask)}
.oz-deco{background-image:var(--deco-image);background-size:var(--deco-size);background-position:var(--deco-pos);opacity:var(--deco-opacity);mix-blend-mode:var(--deco-blend,screen);filter:var(--deco-filter,none);-webkit-mask-image:var(--deco-mask);mask-image:var(--deco-mask)}
.oz-extra{background-image:var(--extra-image);background-size:var(--extra-size);background-position:var(--extra-pos);opacity:var(--extra-opacity);mix-blend-mode:var(--extra-blend,screen);-webkit-mask-image:var(--extra-mask);mask-image:var(--extra-mask)}
#ozParticles{position:fixed;inset:0;z-index:-1;width:100%;height:100%;pointer-events:none}
/* 屏幕边缘伸入的藤蔓画框 */
.oz-vines{position:fixed;inset:0;z-index:-1;pointer-events:none;overflow:hidden}
.oz-vines .vine{position:absolute;width:min(400px,34vw);height:min(400px,34vw);background-repeat:no-repeat;background-size:contain;opacity:var(--vine-opacity);filter:drop-shadow(0 10px 22px rgba(0,0,0,.4));transform-origin:var(--vine-origin,center);animation:vine-sway var(--vine-dur,9s) ease-in-out infinite alternate;animation-delay:var(--vine-delay,0s)}
.vine-tl{left:-52px;top:54px;--vine-origin:left top;--vine-dur:9s;--vine-amp:2.2deg;background-image:var(--vine-tl-image)}
.vine-tr{right:-52px;top:62px;--vine-origin:right top;--vine-dur:11s;--vine-amp:1.8deg;--vine-delay:-3s;background-image:var(--vine-tr-image)}
.vine-bl{left:-52px;bottom:-52px;--vine-origin:left bottom;--vine-dur:8s;--vine-amp:2.6deg;--vine-delay:-5s;background-image:var(--vine-bl-image)}
.vine-br{right:-52px;bottom:-52px;--vine-origin:right bottom;--vine-dur:12s;--vine-amp:1.6deg;--vine-delay:-2s;background-image:var(--vine-br-image)}
@keyframes vine-sway{from{transform:rotate(calc(-1 * var(--vine-amp)))}to{transform:rotate(var(--vine-amp))}}
@media (prefers-reduced-motion:reduce){.oz-vines .vine{animation:none}}
@media (max-width:760px){.oz-vines .vine{width:230px;height:230px}}
header{position:relative;display:flex;align-items:center;gap:16px;padding:12px 20px;
  border-bottom:1px solid var(--line);background:var(--panel)}
header::after{content:"";position:absolute;left:0;right:0;bottom:-1px;height:1px;background:var(--header-accent);pointer-events:none}
h1{font-size:15px;font-weight:700;margin:0;display:flex;align-items:center;gap:8px}
.brand{font-family:var(--font-display);letter-spacing:.2px}

html[data-theme="forest"] .brand{background:linear-gradient(92deg,#5eead4,#c4a7f5);-webkit-background-clip:text;background-clip:text;-webkit-text-fill-color:transparent;color:transparent}
.badge{background:var(--badge-bg);color:var(--badge-fg);font-size:11px;padding:2px 8px;border-radius:12px;font-weight:600;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif}
.spacer{flex:1}
/* 品牌旁的主题切换器 */
.theme-picker{position:relative;display:inline-flex}
.theme-trigger{height:20px;padding:0 8px 0 7px;font-size:11px;line-height:18px;border-radius:11px;background:var(--btn-bg);border:1px solid var(--line);color:var(--dim);gap:6px}
.theme-trigger:hover:not(:disabled){border-color:var(--accent);color:var(--accent)}
.theme-dot{width:9px;height:9px;border-radius:50%;background:var(--accent);box-shadow:0 0 8px var(--accent-glow);flex:none}
.theme-menu{position:absolute;left:0;top:calc(100% + 8px);width:250px;padding:8px;background:var(--panel);border:1px solid var(--line);border-radius:10px;box-shadow:0 18px 44px rgba(0,0,0,.5);display:none;z-index:70}
.theme-menu.open{display:block}
.theme-menu-title{padding:6px 8px 8px;font-size:11px;letter-spacing:.04em;color:var(--dim);font-weight:600}
.theme-item{display:flex;align-items:center;gap:10px;width:100%;padding:8px;border:1px solid transparent;background:transparent;border-radius:8px;text-align:left;white-space:normal;line-height:1.35}
.theme-item:hover:not(:disabled){border-color:var(--line);background:var(--hover);color:var(--text)}
.theme-item.active{border-color:var(--accent);background:var(--accent-softer)}
.theme-swatches{display:flex;gap:3px;flex:none}
.theme-swatches i{display:block;width:11px;height:22px;border-radius:3px;border:1px solid rgba(0,0,0,.25)}
.theme-meta{display:flex;flex-direction:column;gap:1px;min-width:0}
.theme-meta b{font-size:12.5px;font-weight:600;color:var(--text)}
.theme-meta em{font-style:normal;font-size:11px;color:var(--dim)}
@media (max-width:700px){#themeName{display:none}.theme-trigger{padding:0 7px}.theme-menu{width:230px}}
button{font:inherit;color:var(--text);background:var(--btn-bg);border:1px solid var(--line);
  border-radius:6px;padding:6px 12px;cursor:pointer;display:inline-flex;
  align-items:center;gap:6px;white-space:nowrap;font-weight:500;transition:all .15s}
button:hover:not(:disabled){border-color:var(--accent);color:var(--accent)}
button:disabled{opacity:.45;cursor:default}
button.primary{background:var(--accent);border-color:var(--accent);color:var(--on-accent);font-weight:600}
button.primary:hover:not(:disabled){background:var(--accent-hover);border-color:var(--accent-hover);color:var(--on-accent)}
button.success{background:var(--ok-solid);border-color:var(--ok-solid);color:var(--on-ok);font-weight:600}
button.success:hover:not(:disabled){background:var(--ok-solid-hover);border-color:var(--ok-solid-hover);color:var(--on-ok)}
button.icon{padding:4px 8px;background:transparent;border-color:transparent;color:var(--dim)}
button.icon:hover:not(:disabled){color:var(--accent);border-color:var(--line);background:var(--panel)}
button.icon.danger:hover:not(:disabled){color:var(--bad);border-color:var(--bad-line);background:var(--bad-soft)}
button.icon.chain-btn.active{color:var(--accent);border-color:var(--accent);background:var(--accent-soft);box-shadow:0 0 8px var(--accent-glow)}
button.icon.chain-btn.active:hover:not(:disabled){background:var(--accent-glow);color:#fff}
button.chip-btn{padding:3px 9px;font-size:12px;background:var(--btn-bg);border-radius:4px}
svg{width:15px;height:15px;stroke:currentColor;fill:none;stroke-width:2;
  stroke-linecap:round;stroke-linejoin:round;flex:none}
main{padding:20px;max-width:1120px;margin:0 auto}

.section-head{display:flex;align-items:center;gap:12px;margin:28px 0 14px}
.section-head:first-child{margin-top:0}
.section-head h2{font-size:14px;font-weight:700;margin:0;color:var(--text);display:flex;align-items:center;gap:8px;font-family:var(--font-display)}
.section-head .desc{color:var(--dim);font-size:12px}

/* VPN 出口隧道池 */
.exits-box{background:var(--panel);border:1px solid var(--line);border-radius:8px;overflow:hidden;box-shadow:var(--card-shadow)}
.exit-row{display:grid;grid-template-columns:14px 140px auto 1fr auto;align-items:center;gap:12px;padding:11px 16px;border-bottom:1px solid var(--line-soft)}
.exit-row:last-child{border-bottom:none}
.exit-ip{font-weight:700;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;color:var(--text)}
.exit-meta{color:var(--dim);font-size:12px;display:flex;align-items:center;gap:8px;min-width:0;overflow:hidden}
.exit-place-text{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:320px;display:inline-block;vertical-align:middle}
.source-tag{font-size:10px;padding:2px 6px;border-radius:3px;font-weight:600;white-space:nowrap;max-width:100px;overflow:hidden;text-overflow:ellipsis;display:inline-block;vertical-align:middle}
.socks-tag{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;background:var(--input-bg);border:1px solid var(--line);padding:1px 6px;border-radius:4px;color:var(--dim);font-size:11px}
.metric-tag{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:11px;padding:2px 6px;border-radius:4px;font-weight:600}
.metric-tag.speed{color:var(--ok);border:1px solid var(--ok-line);background:var(--ok-soft)}
.metric-tag.ping{color:var(--accent);border:1px solid var(--accent-line);background:var(--accent-softer)}

/* s-ui 节点管理 */
.node-card{background:var(--panel);border:1px solid var(--line);border-radius:8px;margin-bottom:16px;overflow:hidden;box-shadow:var(--card-shadow)}
.node-header{display:flex;align-items:center;justify-content:space-between;padding:12px 16px;background:var(--card);border-bottom:1px solid var(--line)}
.node-title{display:flex;align-items:center;gap:10px}
.node-title h3{font-size:14px;font-weight:700;margin:0;font-family:ui-monospace,SFMono-Regular,Menlo,monospace}
.proto-tag{font-size:11px;font-weight:700;padding:2px 7px;border-radius:4px;text-transform:uppercase;background:var(--track);color:#fff}
.proto-tag.VLESS{background:rgba(163,113,247,.2);color:#d2a8ff;border:1px solid rgba(163,113,247,.4)}
.proto-tag.TUIC{background:rgba(240,136,62,.2);color:#ffa657;border:1px solid rgba(240,136,62,.4)}
.proto-tag.VMESS{background:rgba(31,111,235,.2);color:#79c0ff;border:1px solid rgba(31,111,235,.4)}
.proto-tag.TROJAN{background:rgba(86,211,100,.2);color:#7ee787;border:1px solid rgba(86,211,100,.4)}
.base-port{color:var(--dim);font-size:12px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace}

.branch-table{display:flex;flex-direction:column}
.branch-row{display:flex;align-items:center;justify-content:space-between;padding:10px 16px;border-bottom:1px solid var(--line-soft)}
.branch-row:last-child{border-bottom:none}
.branch-row:hover{background:var(--hover)}
.branch-info{display:flex;align-items:center;gap:12px;flex-wrap:wrap}
.branch-name{font-weight:600;font-size:13px;color:var(--text)}
.branch-tag{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px;color:var(--dim);background:var(--code-bg);padding:1px 6px;border-radius:3px;border:1px solid var(--line)}
.branch-port{color:var(--accent);font-weight:600;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px}
.branch-acts{display:flex;align-items:center;gap:8px}
.toggle-switch{position:relative;display:inline-block;width:32px;height:18px;flex-shrink:0;vertical-align:middle}
.toggle-switch input{opacity:0;width:0;height:0;position:absolute}
.toggle-slider{position:absolute;cursor:pointer;inset:0;background-color:var(--track);transition:.2s;border-radius:18px;border:1px solid var(--line)}
.toggle-slider:before{position:absolute;content:"";height:12px;width:12px;left:2px;bottom:2px;background-color:#8b949e;transition:.2s;border-radius:50%}
.toggle-switch input:checked + .toggle-slider{background-color:var(--ok-solid);border-color:var(--ok-line)}
.toggle-switch input:checked + .toggle-slider:before{transform:translateX(14px);background-color:#fff}
.branch-row.disabled{opacity:.6}
.branch-row.disabled .branch-name{color:var(--dim)}

.dot{width:8px;height:8px;border-radius:50%;background:var(--dim);flex-shrink:0}
.dot.up{background:var(--ok)}
.dot.starting{background:var(--warn);animation:pulse 1.2s ease-in-out infinite}
.dot.failed{background:var(--bad)}
@keyframes pulse{0%,100%{opacity:1}50%{opacity:.3}}

.empty{border:1px dashed var(--line);border-radius:8px;padding:32px 20px;text-align:center;color:var(--dim)}

.modal{position:fixed;inset:0;background:var(--overlay);display:none;align-items:center;justify-content:center;z-index:50;padding:20px;backdrop-filter:blur(6px);overscroll-behavior:contain;opacity:0;transition:opacity .18s ease-out}
.modal.open{display:flex;opacity:1}
@starting-style{.modal.open{opacity:0}}
.sheet{background:var(--panel);border:1px solid var(--line);border-radius:12px;width:min(640px,100%);max-height:86vh;display:flex;flex-direction:column;overscroll-behavior:contain;box-shadow:0 20px 50px rgba(0,0,0,.55),0 0 0 1px color-mix(in oklab,var(--line) 78%,white 8%);transition:transform .22s cubic-bezier(.16,1,.3,1),opacity .18s ease-out}
@media (prefers-reduced-motion:no-preference){
  .modal.open .sheet{transform:translateY(0) scale(1);opacity:1}
  @starting-style{.modal.open .sheet{transform:translateY(8px) scale(.98);opacity:0}}
}
@media (prefers-reduced-motion:reduce){
  .modal,.sheet{transition-duration:.08s}
}
.sheet .head{display:flex;align-items:center;gap:10px;padding:13px 18px;border-bottom:1px solid var(--line);background:var(--card);border-radius:12px 12px 0 0}
.sheet .head h2{font-size:14px;margin:0;font-weight:700}
.sheet .body{overflow:auto;padding:18px;overscroll-behavior:contain}
.sheet .foot{display:flex;align-items:center;gap:10px;padding:12px 18px;border-top:1px solid var(--line);background:var(--card);border-radius:0 0 12px 12px}

label.f{display:block;margin-bottom:16px}
label.f>span{display:block;color:var(--dim);font-size:12px;margin-bottom:6px;font-weight:500}
:root{accent-color:var(--accent)}
select,textarea,input[type=search],input[type=text],input[type=password],input[type=number]{font:inherit;background:var(--input-bg);border:1px solid var(--line);color:var(--text);border-radius:8px;padding:8px 11px;width:100%;color-scheme:dark;transition:border-color .15s,box-shadow .15s}
input:focus-visible,select:focus-visible,textarea:focus-visible,button:focus-visible,a:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
.tn-input-wrap input:focus-visible{outline:none}
option{background:var(--surface-2);color:var(--text);padding:8px}
.card-input-box:focus-within{border-color:var(--accent)!important}
.listen-opt-item:hover{background:var(--accent-soft)!important;color:var(--accent)!important}
.listen-opt-item.selected{background:var(--accent-softer);color:var(--accent)}
.regions{display:grid;grid-template-columns:repeat(auto-fill,minmax(145px,1fr));gap:8px;max-height:250px;overflow:auto;margin-top:8px}
.rg{border:1px solid var(--line);background:var(--input-bg);border-radius:6px;padding:8px 10px;cursor:pointer;text-align:left;display:block;width:100%}
.rg:hover{border-color:var(--accent)}
.rg.sel{border-color:var(--accent);background:var(--accent-soft)}
.rg b{font-weight:600;font-size:11.5px;display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.rg em{display:block;font-style:normal;color:var(--dim);font-size:11px;margin-top:2px}

.stepper{display:flex;align-items:center;width:fit-content;border:1px solid var(--line);border-radius:6px;overflow:hidden;background:var(--input-bg)}
.stepper button{border:0;border-radius:0;background:transparent;padding:7px 15px;cursor:pointer;color:var(--text);font-size:15px;font-weight:700}
.stepper button:hover{background:rgba(255,255,255,.06)}
.stepper input{width:60px;text-align:center;font:inherit;background:transparent;border:0;border-left:1px solid var(--line);border-right:1px solid var(--line);color:var(--text);padding:7px 0;font-variant-numeric:tabular-nums;border-radius:0}

.toast{position:fixed;left:50%;bottom:28px;transform:translateX(-50%);background:var(--toast-bg);border:1px solid var(--line);border-radius:6px;padding:9px 16px;font-size:13px;z-index:80;opacity:0;pointer-events:none;transition:opacity .18s;box-shadow:0 4px 12px rgba(0,0,0,.4)}
.toast.show{opacity:1}
.toast.bad{border-color:rgba(248,81,73,.5);color:var(--bad)}
.tab-pill{background:var(--surface-2);border:1px solid var(--line);color:var(--dim);font-size:12px;font-weight:600;padding:5px 12px;border-radius:6px;cursor:pointer;transition:all .15s}
.tab-pill:hover{border-color:var(--accent);color:var(--text)}
.tab-pill.active{background:var(--accent-soft);border-color:var(--accent);color:var(--accent)}
.pool-tag{font-size:10px;padding:2px 6px;border-radius:3px;font-weight:600;display:inline-flex;align-items:center;gap:3px}
.pool-tag.residential{background:var(--ok-soft);color:var(--ok);border:1px solid var(--ok-line)}
.pool-tag.datacenter{background:var(--accent-soft);color:var(--accent);border:1px solid var(--accent-line)}
.preset-tab-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(150px,1fr));gap:8px;margin-bottom:16px;width:100%;box-sizing:border-box}
.preset-port-chips{display:flex;flex-wrap:wrap;gap:6px;margin-top:6px;align-items:center}
.preset-port-chip{padding:2px 8px;font-size:11px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;border-radius:4px;background:var(--surface-2);border:1px solid var(--line);color:var(--dim);cursor:pointer;line-height:1.4}
.preset-port-chip:hover{border-color:var(--accent);color:var(--accent)}
.preset-port-chip.active{background:var(--accent-soft);border-color:var(--accent);color:var(--accent);font-weight:600}

/* ── Cloudflare 隧道面板专属样式 ── */
.tn-sheet{width:min(620px,100%);max-height:92vh}
.tn-head-icon{width:28px;height:28px;border-radius:8px;display:inline-flex;align-items:center;justify-content:center;background:color-mix(in oklab,#f6821f 16%,transparent);border:1px solid color-mix(in oklab,#f6821f 34%,transparent);color:#f6821f;flex:none}
.tn-head-sub{font-size:11.5px;color:var(--dim);font-weight:400;margin-top:1px}
.tn-loading{display:flex;flex-direction:column;align-items:center;justify-content:center;gap:10px;padding:42px 16px;color:var(--dim);font-size:12.5px}
.tn-spinner{width:22px;height:22px;border-radius:50%;border:2px solid var(--line);border-top-color:var(--accent);animation:tn-spin .8s linear infinite}
@keyframes tn-spin{to{transform:rotate(360deg)}}
@media (prefers-reduced-motion:reduce){.tn-spinner{animation:none;border-top-color:var(--accent);border-right-color:var(--accent)}}

.tn-hero{position:relative;border-radius:10px;padding:15px 16px;margin-bottom:14px;border:1px solid color-mix(in oklab,var(--line) 72%,#f6821f 28%);background:linear-gradient(135deg,color-mix(in oklab,var(--card) 88%,#f6821f 12%) 0%,var(--surface-2) 65%)}
.tn-hero-top{display:flex;align-items:flex-start;justify-content:space-between;gap:12px;flex-wrap:wrap;margin-bottom:12px}
.tn-hero-brand{display:flex;align-items:center;gap:10px;min-width:0}
.tn-cloud-emblem{width:36px;height:36px;border-radius:10px;display:grid;place-items:center;background:color-mix(in oklab,#f6821f 18%,var(--input-bg));border:1px solid color-mix(in oklab,#f6821f 40%,transparent);color:#f6821f;flex:none;box-shadow:0 4px 14px color-mix(in oklab,#f6821f 16%,transparent)}
.tn-hero-title{font-size:14.5px;font-weight:700;color:var(--text);line-height:1.3}
.tn-hero-sub{font-size:11.5px;color:var(--dim);margin-top:2px}
.tn-badges{display:flex;gap:6px;flex-wrap:wrap;align-items:center}
.tn-pill{display:inline-flex;align-items:center;gap:5px;padding:3px 9px;border-radius:999px;font-size:11px;font-weight:600;border:1px solid var(--line);background:var(--surface-2);color:var(--dim);line-height:1.4}
.tn-pill.ok{background:var(--ok-soft);color:var(--ok);border-color:var(--ok-line)}
.tn-pill.warn{background:var(--warn-soft);color:var(--warn);border-color:var(--warn-line)}
.tn-pill.idle{background:var(--accent-soft);color:var(--accent);border-color:var(--accent-line)}
.tn-pill-dot{width:6px;height:6px;border-radius:50%;background:currentColor;flex:none}
.tn-pill.ok .tn-pill-dot{box-shadow:0 0 6px currentColor}

.tn-domain-bar{display:flex;align-items:center;gap:8px;padding:9px 11px;border-radius:8px;background:color-mix(in oklab,var(--input-bg) 88%,transparent);border:1px solid var(--line)}
.tn-domain-label{font-size:11px;color:var(--dim);white-space:nowrap;flex:none}
.tn-domain-link{flex:1;min-width:0;color:var(--accent);font-weight:600;font-size:12.5px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;text-decoration:none;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.tn-domain-link:hover{color:var(--accent-hover);text-decoration:underline}
.tn-mini-btn{padding:4px 9px;font-size:11.5px;border-radius:6px;background:var(--btn-bg);border:1px solid var(--line);color:var(--text);display:inline-flex;align-items:center;gap:4px;flex:none}
.tn-mini-btn:hover:not(:disabled){border-color:var(--accent);color:var(--accent)}
.tn-mini-btn svg{width:12px;height:12px}

.tn-meta-strip{display:flex;align-items:center;flex-wrap:wrap;gap:6px 14px;margin-top:9px;padding-top:9px;border-top:1px solid color-mix(in oklab,var(--line) 75%,transparent);font-size:11.5px;color:var(--dim)}
.tn-meta-item{display:inline-flex;align-items:center;gap:5px;min-width:0}
.tn-meta-item svg{width:12px;height:12px;color:var(--accent);flex:none}
.tn-meta-item code{color:var(--text);font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:11.5px;background:transparent;padding:0}

.tn-slots-card{background:var(--surface-2);border:1px solid var(--line);border-radius:10px;overflow:hidden;margin-bottom:12px}
.tn-slots-head{display:flex;align-items:center;justify-content:space-between;gap:8px;padding:9px 13px;background:color-mix(in oklab,var(--card) 70%,var(--surface-2));border-bottom:1px solid var(--line);flex-wrap:wrap}
.tn-slots-title{font-size:12.5px;font-weight:700;color:var(--text);display:flex;align-items:center;gap:6px}
.tn-slots-title svg{width:14px;height:14px;color:var(--accent)}
.tn-slots-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px;padding:10px 12px}
.tn-slot{background:var(--input-bg);border:1px solid var(--line);border-radius:8px;padding:9px 11px;min-width:0;transition:border-color .15s,background .15s}
.tn-slot.primary{border-color:color-mix(in oklab,var(--accent) 55%,var(--line));background:color-mix(in oklab,var(--accent) 6%,var(--input-bg))}
.tn-slot-top{display:flex;align-items:center;justify-content:space-between;gap:6px;margin-bottom:5px}
.tn-slot-id{display:flex;align-items:center;gap:6px;min-width:0;font-size:12px;font-weight:700;color:var(--text)}
.tn-slot-dot{width:7px;height:7px;border-radius:50%;background:var(--warn);flex:none}
.tn-slot-dot.up{background:var(--ok);box-shadow:0 0 6px var(--ok-line)}
.tn-slot-pri-badge{font-size:10px;font-weight:700;padding:1px 6px;border-radius:999px;background:var(--accent-soft);color:var(--accent);border:1px solid var(--accent-line);white-space:nowrap}
.tn-slot-tags{display:flex;align-items:center;gap:4px;flex:none}
.tn-tag{font-size:10px;font-weight:700;padding:1px 6px;border-radius:4px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;border:1px solid var(--line);background:var(--surface-2);color:var(--text);white-space:nowrap}
.tn-tag.quic{background:var(--accent-softer);color:var(--accent);border-color:var(--accent-line)}
.tn-tag.http2{background:color-mix(in oklab,#c4a7f5 14%,transparent);color:#c4a7f5;border-color:color-mix(in oklab,#c4a7f5 34%,transparent)}
.tn-tag.ip4{background:var(--ok-soft);color:var(--ok);border-color:var(--ok-line)}
.tn-tag.ip6{background:var(--warn-soft);color:var(--warn);border-color:var(--warn-line)}
.tn-slot-edit-btn{padding:2px 5px;border-radius:5px;border:1px solid transparent;background:transparent;color:var(--dim);display:inline-flex;align-items:center;justify-content:center}
.tn-slot-edit-btn:hover:not(:disabled){color:var(--accent);border-color:var(--line);background:var(--surface-2)}
.tn-slot-edit-btn svg{width:12px;height:12px}
.tn-slot-sub{font-size:11px;color:var(--dim);font-family:ui-monospace,SFMono-Regular,Menlo,monospace;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;display:flex;align-items:center;justify-content:space-between;gap:6px}
.tn-slot-addr{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.tn-slot-streams{color:var(--dim);font-size:10.5px;flex:none}

.tn-slot-editor{display:flex;flex-direction:column;gap:7px}
.tn-seg-row{display:flex;align-items:center;gap:6px;flex-wrap:wrap}
.tn-seg{display:inline-flex;border:1px solid var(--line);border-radius:6px;overflow:hidden;background:var(--surface-2)}
.tn-seg button{border:0;border-radius:0;padding:2px 8px;font-size:10.5px;font-weight:600;background:transparent;color:var(--dim)}
.tn-seg button:not(:last-child){border-right:1px solid var(--line)}
.tn-seg button.active{background:var(--accent-soft);color:var(--accent)}
.tn-slot-foot{display:flex;align-items:center;justify-content:space-between;gap:6px;margin-top:1px}
.tn-pri-pick{padding:2px 8px;font-size:10.5px;border-radius:999px;border:1px solid var(--line);background:var(--surface-2);color:var(--dim)}
.tn-pri-pick.active{background:var(--accent-soft);color:var(--accent);border-color:var(--accent)}
.tn-slot-save-btn{padding:2px 10px;font-size:11px;border-radius:5px}
.tn-slots-actions{display:flex;align-items:center;gap:6px;flex-wrap:wrap}
.tn-sui-edit-trigger{padding:2px 9px;font-size:11px;font-weight:600;border-radius:999px;border:1px solid var(--line);background:var(--surface-2);color:var(--text);display:inline-flex;align-items:center;gap:4px}
.tn-sui-edit-trigger[hidden]{display:none}
.tn-sui-edit-trigger:hover:not(:disabled){border-color:var(--accent);color:var(--accent)}
.tn-sui-edit-trigger[aria-expanded="true"]{background:var(--accent-soft);color:var(--accent);border-color:var(--accent)}
.tn-sui-edit-trigger svg{width:11px;height:11px}
.tn-sui-bar{display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;padding:9px 12px;border-bottom:1px solid var(--line);background:color-mix(in oklab,var(--accent) 4%,var(--surface-2))}
.tn-sui-bar[hidden]{display:none}
.tn-sui-controls{display:flex;align-items:center;gap:6px;flex-wrap:wrap}
.tn-sui-note{font-size:11px;color:var(--dim)}

.tn-route-card{background:var(--input-bg);border:1px solid var(--line);border-radius:10px;overflow:hidden}
.tn-route-head{display:flex;align-items:center;justify-content:space-between;gap:8px;padding:10px 14px;background:color-mix(in oklab,var(--card) 70%,var(--input-bg));border-bottom:1px solid var(--line);flex-wrap:wrap}
.tn-route-title{font-size:12.5px;font-weight:700;color:var(--text);display:flex;align-items:center;gap:6px}
.tn-route-title svg{width:14px;height:14px;color:var(--accent)}
.tn-route-origin{font-size:11px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;color:var(--dim);background:var(--surface-2);border:1px solid var(--line);padding:2px 8px;border-radius:999px}
.tn-route-list{display:flex;flex-direction:column}
.tn-route-row{display:grid;grid-template-columns:minmax(0,1.1fr) auto minmax(0,.95fr);align-items:center;gap:10px;padding:10px 14px;border-top:1px solid var(--line-soft);transition:background .15s}
.tn-route-row:first-child{border-top:0}
.tn-route-row:hover{background:var(--hover)}
.tn-route-svc{display:flex;align-items:center;gap:9px;min-width:0}
.tn-route-ico{width:26px;height:26px;border-radius:7px;display:grid;place-items:center;background:var(--accent-softer);border:1px solid var(--accent-line);color:var(--accent);flex:none}
.tn-route-ico svg{width:13px;height:13px}
.tn-route-ico.ws{background:color-mix(in oklab,#c4a7f5 14%,transparent);border-color:color-mix(in oklab,#c4a7f5 32%,transparent);color:#c4a7f5}
.tn-route-ico.sub{background:var(--ok-soft);border-color:var(--ok-line);color:var(--ok)}
.tn-route-ico.sui{background:var(--warn-soft);border-color:var(--warn-line);color:var(--warn)}
.tn-route-name{font-size:12.5px;font-weight:600;color:var(--text);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.tn-route-note{font-size:11px;color:var(--dim)}
.tn-route-path{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:11.5px;color:var(--accent);background:var(--accent-softer);border:1px solid var(--accent-line);padding:3px 9px;border-radius:6px;white-space:nowrap;cursor:pointer;display:inline-flex;align-items:center;gap:5px;transition:border-color .15s,background .15s}
.tn-route-path:hover{border-color:var(--accent);background:var(--accent-soft)}
.tn-route-path svg{width:11px;height:11px;opacity:.78}
.tn-route-path.static{color:var(--dim);background:var(--surface-2);border-color:var(--line);cursor:default}
.tn-route-path.static:hover{border-color:var(--line);background:var(--surface-2)}
.tn-route-target{display:flex;align-items:center;justify-content:flex-end;gap:6px;min-width:0;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:11.5px;color:var(--dim)}
.tn-route-target-pill{padding:3px 8px;border-radius:6px;background:var(--surface-2);border:1px solid var(--line);color:var(--text);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}

/* 配置模式选择卡片 */
.tn-form-intro{display:flex;align-items:flex-start;gap:10px;padding:9px 12px;border-radius:9px;background:var(--accent-softer);border:1px solid var(--accent-line);margin-bottom:12px;font-size:12px;color:var(--text);line-height:1.45}
.tn-form-intro svg{width:16px;height:16px;color:var(--accent);flex:none;margin-top:2px}
.tn-fieldset{border:0;padding:0;margin:0 0 12px}
.tn-legend{font-size:12px;font-weight:600;color:var(--text);margin-bottom:6px;padding:0;display:block}
.tn-choice-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px}
.tn-choice-card{position:relative;display:flex;flex-direction:column;gap:3px;padding:9px 12px;border-radius:9px;border:1px solid var(--line);background:var(--surface-2);cursor:pointer;transition:border-color .15s,background .15s,box-shadow .15s;user-select:none}
.tn-choice-card:hover{border-color:color-mix(in oklab,var(--accent) 60%,var(--line))}
.tn-choice-card input[type=radio]{position:absolute;opacity:0;width:1px;height:1px;margin:0}
.tn-choice-card:has(input:checked){border-color:var(--accent);background:var(--accent-softer);box-shadow:0 0 0 1px color-mix(in oklab,var(--accent) 45%,transparent)}
.tn-choice-card:has(input:focus-visible){outline:2px solid var(--accent);outline-offset:2px}
.tn-choice-head{display:flex;align-items:center;justify-content:space-between;gap:8px}
.tn-choice-title{font-size:12.5px;font-weight:700;color:var(--text);display:flex;align-items:center;gap:6px}
.tn-choice-title svg{width:14px;height:14px;color:var(--accent)}
.tn-choice-radio{width:15px;height:15px;border-radius:50%;border:1.5px solid var(--dim);display:grid;place-items:center;flex:none;transition:border-color .15s}
.tn-choice-card:has(input:checked) .tn-choice-radio{border-color:var(--accent)}
.tn-choice-card:has(input:checked) .tn-choice-radio::after{content:"";width:7px;height:7px;border-radius:50%;background:var(--accent)}
.tn-choice-desc{font-size:11px;color:var(--dim);line-height:1.45}
.tn-choice-tag{display:inline-block;font-size:10px;padding:1px 6px;border-radius:999px;background:var(--ok-soft);color:var(--ok);border:1px solid var(--ok-line);font-weight:600}

.tn-quick-note{display:none;padding:11px 13px;border-radius:9px;background:var(--surface-2);border:1px dashed var(--accent-line);margin-bottom:12px;font-size:12px;color:var(--dim);line-height:1.5}
.tn-quick-note b{color:var(--text)}
.tn-field-group{display:flex;flex-direction:column;gap:11px;margin-bottom:12px}
.tn-field{display:flex;flex-direction:column;gap:5px}
.tn-label{font-size:12px;font-weight:600;color:var(--text);display:flex;align-items:center;justify-content:space-between;gap:8px}
.tn-label-hint{font-size:11px;font-weight:400;color:var(--dim)}
.tn-input-wrap{position:relative;display:flex;align-items:center;background:var(--input-bg);border:1px solid var(--line);border-radius:8px;transition:border-color .15s,box-shadow .15s}
.tn-input-wrap:focus-within{border-color:var(--accent);box-shadow:0 0 0 3px var(--accent-softer)}
.tn-input-wrap input{border:0;background:transparent;box-shadow:none;padding:8px 11px;min-width:0;flex:1}
.tn-input-wrap input:focus{outline:none}
.tn-eye-btn{border:0;background:transparent;color:var(--dim);padding:6px 10px;border-radius:0 7px 7px 0;height:100%}
.tn-eye-btn:hover:not(:disabled){color:var(--accent);background:var(--hover)}
.tn-help{font-size:11px;color:var(--dim);line-height:1.45}

.tn-msg{display:none;padding:9px 12px;margin-bottom:12px;border-radius:8px;font-size:12px;line-height:1.45;border:1px solid var(--line)}
.tn-msg.err{display:block;background:var(--bad-soft);border-color:var(--bad-line);color:var(--bad)}
.tn-msg.ok{display:block;background:var(--ok-soft);border-color:var(--ok-line);color:var(--ok)}

.tn-foot{justify-content:space-between;flex-wrap:wrap}
.tn-foot-group{display:flex;align-items:center;gap:8px;flex-wrap:wrap}
button.tn-danger-btn{color:var(--bad);border-color:var(--bad-line);background:var(--bad-soft)}
button.tn-danger-btn:hover:not(:disabled){background:color-mix(in oklab,var(--bad) 18%,transparent);border-color:var(--bad);color:var(--bad)}

/* 平滑迁移模态框 */
.tn-mig-banner{display:flex;align-items:flex-start;gap:12px;background:var(--accent-softer);border:1px solid var(--accent-line);border-radius:10px;padding:13px 14px;margin-bottom:14px}
.tn-mig-banner-ico{width:32px;height:32px;border-radius:8px;display:grid;place-items:center;background:var(--accent-soft);color:var(--accent);flex:none}
.tn-mig-banner-title{font-weight:700;font-size:13px;color:var(--text);margin-bottom:3px}
.tn-mig-banner-desc{font-size:12px;color:var(--dim);line-height:1.5}
.tn-mig-url-card{background:var(--card);border:1px solid var(--line);border-radius:10px;padding:13px 14px;margin-bottom:14px}
.tn-mig-url-box{display:flex;align-items:center;gap:8px;background:var(--input-bg);border:1px solid var(--line);border-radius:8px;padding:6px 8px 6px 11px;margin:6px 0 8px}
.tn-mig-url-box input{flex:1;background:transparent;border:none;color:var(--accent);font-weight:600;font-size:12.5px;outline:none;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;padding:2px 0}
.tn-mig-probe-card{background:var(--input-bg);border:1px solid var(--line);border-radius:10px;padding:12px 14px}
.tn-mig-probe-row{display:flex;align-items:center;gap:8px;font-size:12px}
.tn-mig-dot{width:9px;height:9px;border-radius:50%;background:var(--warn);flex:none}
.tn-mig-dot.pulsing{animation:pulse 1.2s ease-in-out infinite}
.tn-mig-progress{height:4px;border-radius:999px;background:var(--track);overflow:hidden;margin:10px 0 8px}
.tn-mig-progress-bar{height:100%;width:0%;background:linear-gradient(90deg,var(--accent),var(--ok));border-radius:999px;transition:width .35s ease}

@media (max-width:600px){
  .tn-slots-grid{grid-template-columns:1fr}
  .tn-choice-grid{grid-template-columns:1fr}
  .tn-route-row{grid-template-columns:1fr;gap:6px}
  .tn-route-target{justify-content:flex-start}
}
@media (forced-colors:active){
  .tn-hero,.tn-slots-card,.tn-slot,.tn-route-card,.tn-choice-card,.tn-domain-bar{border:1px solid CanvasText}
  .tn-choice-card:has(input:checked),.tn-slot.primary{outline:2px solid Highlight}
}

</style>
</head>
<body>
<div class="oz-scene" aria-hidden="true">
  <div class="oz-layer oz-art"></div>
  <div class="oz-layer oz-deco"></div>
  <div class="oz-layer oz-extra"></div>
  <canvas id="ozParticles"></canvas>
</div>
<div class="oz-vines" aria-hidden="true">
  <i class="vine vine-tl"></i><i class="vine vine-tr"></i><i class="vine vine-bl"></i><i class="vine vine-br"></i>
</div>
<header>
  <h1>
    <svg viewBox="0 0 24 24" style="color:var(--accent)"><path d="M12 2L2 7l10 5 10-5-10-5zM2 17l10 5 10-5M2 12l10 5 10-5"/></svg>
    <span class="brand">sout</span>
    <span class="badge" id="backendBadge">已连接</span>
    <div class="theme-picker">
      <button id="themeBtn" class="theme-trigger" title="切换界面主题" aria-haspopup="true" aria-expanded="false">
        <span class="theme-dot" id="themeDot"></span>
        <span id="themeName">魔法森林</span>
        <svg viewBox="0 0 24 24" style="width:10px;height:10px"><path d="m6 9 6 6 6-6"/></svg>
      </button>
      <div class="theme-menu" id="themeMenu" role="menu">
        <div class="theme-menu-title">绿野仙踪 · 界面主题</div>
        <button class="theme-item" role="menuitem" data-theme="classic">
          <span class="theme-swatches"><i style="background:#0e1117;border-color:#2d333b"></i><i style="background:#58a6ff"></i><i style="background:#3fb950"></i></span>
          <span class="theme-meta"><b>经典暗夜</b><em>原版 · GitHub 深色</em></span>
        </button>
        <button class="theme-item" role="menuitem" data-theme="forest">
          <span class="theme-swatches"><i style="background:#0a0f14"></i><i style="background:#5eead4"></i><i style="background:#c4a7f5"></i></span>
          <span class="theme-meta"><b>魔法森林</b><em>写实绘景 · 萤火藤蔓</em></span>
        </button>
      </div>
    </div>
  </h1>
  <span class="spacer"></span>

  <button id="settingsBtn" style="gap:6px">
    <svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/></svg>
    设置
  </button>
  <button id="tunnelBtn" style="gap:6px">
    <svg viewBox="0 0 24 24" style="color:#f6821f;fill:#f6821f" width="16" height="16">
      <path d="M19.35 10.04C18.67 6.59 15.64 4 12 4 9.11 4 6.6 5.64 5.35 8.04 2.34 8.36 0 10.91 0 14c0 3.31 2.69 6 6 6h13c2.76 0 5-2.24 5-5 0-2.64-2.05-4.78-4.65-4.96z"/>
    </svg>
    隧道
  </button>
  <button id="certBtn" style="gap:6px">
    <svg viewBox="0 0 24 24"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/><path d="m9 12 2 2 4-4"/></svg>
    证书
  </button>
  <button id="exportAll">
    <svg viewBox="0 0 24 24"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="M7 10l5 5 5-5"/><path d="M12 15V3"/></svg>
    导出订阅链接
  </button>
  <button id="viewLogsBtn" style="gap:6px">
    <svg viewBox="0 0 24 24"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><line x1="16" y1="13" x2="8" y2="13"/><line x1="16" y1="17" x2="8" y2="17"/><polyline points="10 9 9 9 8 9"/></svg>
    运行日志
  </button>
</header>

<main>
  <!-- 模块一：出口隧道池（专注管理出站隧道） -->
  <div class="section-head">
    <h2>
      <svg viewBox="0 0 24 24" style="color:var(--ok)"><circle cx="12" cy="12" r="10"/><path d="M2 12h20"/><path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z"/></svg>
      出口隧道池 (VPN Gate / 自定义出站)
    </h2>
    <span class="desc">在此拉取并运行各公共家宽与自定义出口隧道</span>
    <span class="spacer"></span>
    <button class="primary" id="openNewExitModalBtn" style="box-shadow:0 2px 6px var(--accent-glow)">
      <svg viewBox="0 0 24 24"><path d="M12 5v14"/><path d="M5 12h14"/></svg>
      新建国家/地区出口
    </button>
    <button id="openCustomExitModalBtn">
      <svg viewBox="0 0 24 24"><path d="M12 5v14"/><path d="M5 12h14"/></svg>
      添加自定义出口
    </button>
    <button id="openCustomSourceModalBtn">
      <svg viewBox="0 0 24 24"><path d="M4 19.5v-15A2.5 2.5 0 0 1 6.5 2H20v20H6.5a2.5 2.5 0 0 1-2.5-2.5Z"/><path d="M6 6h10"/><path d="M6 10h10"/></svg>
      订阅源
    </button>
    <button id="stopAllExitsBtn">全部删除</button>
  </div>

  <div id="exitsContainer"></div>

  <!-- 模块二：节点与分流管理（专注从已存在的出站中添加绑定） -->
  <div class="section-head" style="margin-top:36px">
    <h2>
      <svg viewBox="0 0 24 24" style="color:var(--accent)"><rect x="2" y="2" width="20" height="8" rx="2" ry="2"/><rect x="2" y="14" width="20" height="8" rx="2" ry="2"/><line x1="6" y1="6" x2="6.01" y2="6"/><line x1="6" y1="18" x2="6.01" y2="18"/></svg>
      <span id="nodesTitle">节点与分流管理</span>
    </h2>
    <span class="desc" id="nodesDesc">点击每个节点的「+」从上方隧道池中选择出口绑定</span>
    <span class="spacer"></span>
    <button class="primary" id="addNodeBtnSection" style="gap:6px">
      <svg viewBox="0 0 24 24"><path d="M12 5v14"/><path d="M5 12h14"/></svg>
      添加节点
    </button>
    <button id="refreshNodesBtn">
      <svg viewBox="0 0 24 24"><path d="M21 12a9 9 0 1 1-3-6.7L21 8"/><path d="M21 3v5h-5"/></svg>
      刷新节点
    </button>
  </div>

  <div id="nodesContainer"></div>
</main>

<!-- Modal 1: 在隧道池中「新建国家/地区出口」 -->
<div class="modal" id="newExitModal">
  <div class="sheet">
    <div class="head">
      <h2>新建国家/地区出口</h2>
      <span class="spacer"></span>
      <button class="icon" data-close="newExitModal"><svg viewBox="0 0 24 24"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg></button>
    </div>
    <div class="body">
      <div style="display:flex;gap:6px;margin-bottom:14px" id="poolTabs">
        <button type="button" class="tab-pill active" data-pool="all">全部节点</button>
        <button type="button" class="tab-pill" data-pool="residential">🏠 家宽池</button>
        <button type="button" class="tab-pill" data-pool="datacenter">🏢 机房池</button>
      </div>
      <div style="display:flex;gap:6px;margin-bottom:12px;overflow-x:auto;padding-bottom:2px" id="sourceTabs">
        <button type="button" class="tab-pill active" data-src="vpngate">VPN Gate</button>
        <button type="button" class="tab-pill" data-src="warp">WARP</button>
        <button type="button" class="tab-pill" data-src="windscribe">Windscribe</button>
        <button type="button" class="tab-pill" data-src="opera">Opera</button>
        <button type="button" class="tab-pill" data-src="proton">Proton</button>
      </div>
      <label class="f">
        <span>选择目标国家/地区</span>
        <input type="search" id="rgFilter" placeholder="搜索地区，如 JP、美国、日本、韩国...">
        <div class="regions" id="rgList"></div>
      </label>
      <label class="f" style="margin-top:14px">
        <span>同时建立出口数量</span>
        <div class="stepper">
          <button type="button" id="stepDecBtn">−</button>
          <input id="exitCountInput" type="text" value="1" readonly>
          <button type="button" id="stepIncBtn">+</button>
        </div>
      </label>
      <div style="color:var(--dim);font-size:12px" id="newExitSummary">拉取成功后，将在上方出口隧道池中生成对应的 SOCKS5 出口，供下方各节点选择绑定。</div>
    </div>
    <div class="foot">
      <span class="spacer"></span>
      <button data-close="newExitModal">取消</button>
      <button class="primary" id="startProvisionBtn">拉取并建立出口</button>
    </div>
  </div>
</div>

<!-- Modal 2: 在节点上「添加分流出口」（仅从已有出站中选择） -->
<div class="modal" id="chooseExitModal">
  <div class="sheet">
    <div class="head">
      <h2 id="ceTitle">为节点添加分流出口</h2>
      <span class="spacer"></span>
      <button class="icon" data-close="chooseExitModal"><svg viewBox="0 0 24 24"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg></button>
    </div>
    <div class="body">
      <div id="hasExitsBox">
        <label class="f">
          <span>从已有出口隧道中选择</span>
          <select id="existExitSelect"></select>
        </label>
        <div style="color:var(--dim);font-size:12px">
          选择后将为此节点克隆一个独立端口，并将流量分流到该出口，原直连节点继续保留可用。
        </div>
      </div>
      <div id="noExitsBox" style="display:none" class="empty">
        <div style="color:var(--text);font-weight:600;margin-bottom:6px">当前隧道池中暂无可用出口</div>
        <div style="margin-bottom:14px">请先在上方「VPN Gate 出口隧道池」中拉取出口隧道。</div>
        <button class="primary" id="goToNewExitBtn">
          <svg viewBox="0 0 24 24"><path d="M12 5v14"/><path d="M5 12h14"/></svg>
          去新建出口
        </button>
      </div>
    </div>
    <div class="foot">
      <span class="spacer"></span>
      <button data-close="chooseExitModal">取消</button>
      <button class="primary" id="confirmChooseExitBtn">确定添加</button>
    </div>
  </div>
</div>

<!-- Modal 2.5: 修改节点配置 -->
<div class="modal" id="editNodeModal">
  <div class="sheet" style="max-width:580px;overflow:visible">
    <div class="head">
      <h2 id="editNodeTitle">修改节点配置</h2>
      <span class="spacer"></span>
      <button class="icon" data-close="editNodeModal"><svg viewBox="0 0 24 24"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg></button>
    </div>
    <div class="body" style="padding:14px 18px 20px;overflow:visible">
      <!-- 上半部分：客户端 -->
      <div style="margin-bottom:14px">
        <div style="text-align:center;font-weight:600;font-size:13px;color:var(--text);margin-bottom:10px;position:relative">
          <span style="background:var(--panel);padding:0 12px;position:relative;z-index:1">客户端</span>
          <div style="position:absolute;top:50%;left:0;right:0;height:1px;background:var(--line)"></div>
        </div>
        <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:6px">
          <span style="font-size:11px;color:var(--dim)">若该节点为CDN/argo节点，此处可填写优选域名/ip。</span>
          <span style="font-size:12px;color:var(--dim);font-weight:500">连接</span>
        </div>

        <div class="card-input-box" style="background:var(--input-bg);border:1px solid var(--line);border-radius:6px;padding:8px 12px;transition:border-color .15s">
          <textarea id="nodeClientAddrsText" rows="4" spellcheck="false"
            placeholder="66.66.55.44:443&#10;example.com:443#HK1-线路 246 Mbps&#10;88.88.77.66:443&#10;99.99.88.77"
            style="width:100%;border:none;background:transparent;color:var(--text);font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px;line-height:1.6;resize:vertical;min-height:90px;padding:0;outline:none"></textarea>
        </div>
        <div style="color:var(--dim);font-size:11px;line-height:1.4;margin-top:6px">
          <div style="margin-bottom:2px">连接地址与端口 (一行一个，支持批量直接粘贴)</div>
          格式示例：<code style="color:var(--accent);font-family:ui-monospace,SFMono-Regular,Menlo,monospace">66.66.55.44:443</code>、<code style="color:var(--accent);font-family:ui-monospace,SFMono-Regular,Menlo,monospace">[2401:b60::2]:443#HK1</code> 或纯 IP/域名（IPv6 请带方括号加端口，未写端口将使用下方监听端口）
        </div>

        <!-- 模式 A：普通客户端 TLS 开关与 SNI -->
        <div id="normalClientTlsCard" style="background:var(--input-bg);border:1px solid var(--line);border-radius:6px;padding:9px 12px;margin-top:10px">
          <div style="display:flex;align-items:center;justify-content:space-between">
            <label style="display:flex;align-items:center;gap:8px;cursor:pointer;margin:0;user-select:none" id="clientTlsLabel">
              <input type="checkbox" id="clientTlsToggle" style="width:16px;height:16px;accent-color:var(--accent);cursor:pointer;margin:0">
              <span id="clientTlsText" style="font-size:12px;font-weight:600;color:var(--text)">启用客户端 TLS（适用于隧道代理节点，开启后需填入隧道域名）</span>
            </label>
            <span id="clientTlsBadge" style="font-size:11px;color:var(--dim)">TLS</span>
          </div>

          <div id="clientTlsServerHint" style="display:none;margin-top:6px;font-size:11px;color:var(--ok);line-height:1.4">
            🔒 服务端已配置 TLS 证书模板，客户端自动继承加密连接（无需手动设置）
          </div>

          <div id="clientTlsBox" style="display:none;margin-top:8px;padding-top:8px;border-top:1px dashed var(--line)">
            <div style="display:grid;grid-template-columns:1fr 120px;gap:10px">
              <div>
                <span style="display:block;color:var(--dim);font-size:11px;margin-bottom:4px">SNI (Server Name)</span>
                <input type="text" id="clientSniInput" placeholder="如 example.com" style="border:none;background:transparent;padding:0;font-weight:600;font-size:13px;width:100%;color:var(--text)">
              </div>
              <div>
                <span style="display:block;color:var(--dim);font-size:11px;margin-bottom:4px">Fingerprint</span>
                <span style="display:block;font-weight:600;font-size:13px;color:var(--text);padding:0">Chrome</span>
              </div>
            </div>
          </div>
        </div>

        <!-- 模式 B：服务端 TLS 证书管理与换绑 (TUIC / Hysteria2) -->
        <div id="serverCertCard" style="display:none;background:var(--input-bg);border:1px solid var(--line);border-radius:6px;padding:10px 12px;margin-top:10px">
          <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:8px">
            <div style="display:flex;align-items:center;gap:6px;font-size:12px;font-weight:600;color:var(--text)">
              <svg viewBox="0 0 24 24" style="width:15px;height:15px;color:var(--accent)"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/><path d="m9 12 2 2 4-4"/></svg>
              <span>服务端 TLS 证书</span>
            </div>
            <span id="serverCertTypeBadge" style="font-size:11px;padding:1px 6px;border-radius:4px;background:rgba(31,111,235,0.15);color:var(--accent);font-weight:600">证书托管</span>
          </div>
          <div style="margin-bottom:8px">
            <select id="editNodeCertSelect" style="width:100%;font-size:12px;padding:6px 8px;border-radius:4px;border:1px solid var(--line);background:var(--surface-2);color:var(--text)">
            </select>
          </div>
          <div id="serverCertSniBox" style="display:none;margin-bottom:8px;padding-top:8px;border-top:1px dashed var(--line)">
            <span style="display:block;color:var(--dim);font-size:11px;margin-bottom:4px">CDN 域名 (Host / SNI)</span>
            <input type="text" id="serverCertSniInput" placeholder="如 cdn.example.com" style="width:100%;font-size:12px;padding:6px 8px;border-radius:4px;border:1px solid var(--line);background:var(--surface-2);color:var(--text)">
          </div>
          <div id="serverCertPairHint" style="font-size:11px;color:var(--dim);line-height:1.4">
            💡 切换证书后仅更新当前节点的服务端 TLS 证书与客户端配置
          </div>
        </div>
      </div>

      <div style="border-top:1px solid var(--line);margin-bottom:14px"></div>

      <!-- 下半部分：服务端（参考图二） -->
      <div>
        <div style="text-align:center;font-weight:600;font-size:13px;color:var(--text);margin-bottom:10px;position:relative">
          <span style="background:var(--panel);padding:0 12px;position:relative;z-index:1">服务端</span>
          <div style="position:absolute;top:50%;left:0;right:0;height:1px;background:var(--line)"></div>
        </div>
        <div style="text-align:right;font-size:12px;color:var(--dim);margin-bottom:6px;font-weight:500">监听</div>
        <div id="nodeFixedListenGrid" style="display:grid;grid-template-columns:1fr 1fr;gap:12px">
          <div class="card-input-box" id="nodeListenAddrBox" style="position:relative;background:var(--input-bg);border:1px solid var(--line);border-radius:6px;padding:8px 12px;cursor:pointer;user-select:none;transition:border-color .15s">
            <span style="display:block;color:var(--dim);font-size:11px;margin-bottom:4px">地址</span>
            <div style="display:flex;align-items:center;justify-content:space-between">
              <span id="nodeListenAddrDisplay" style="font-weight:600;font-size:13px;color:var(--text)">::</span>
              <svg id="nodeListenAddrArrow" viewBox="0 0 24 24" style="width:14px;height:14px;color:var(--dim);transition:transform .2s"><path d="m6 9 6 6 6-6"/></svg>
            </div>
            <input type="hidden" id="nodeListenAddr" value="::">
            
            <div id="nodeListenAddrMenu" style="display:none;position:absolute;left:-1px;right:-1px;top:calc(100% + 4px);background:var(--surface-2);border:1px solid var(--line);border-radius:6px;box-shadow:0 12px 28px rgba(0,0,0,.85);z-index:999;overflow:hidden">
              <div class="listen-opt-item" data-val="::" style="padding:9px 12px;font-size:13px;cursor:pointer;display:flex;align-items:center;justify-content:space-between;color:var(--text);transition:background .15s">
                <span style="font-weight:600">::</span>
                <span style="color:var(--dim);font-size:11px">（ipv4/6外网通信）</span>
              </div>
              <div class="listen-opt-item" data-val="127.0.0.1" style="padding:9px 12px;font-size:13px;cursor:pointer;display:flex;align-items:center;justify-content:space-between;color:var(--text);border-top:1px solid var(--line);transition:background .15s">
                <span style="font-weight:600">127.0.0.1</span>
                <span style="color:var(--dim);font-size:11px">（隧道内网反代）</span>
              </div>
            </div>
          </div>
          <div class="card-input-box" style="background:var(--input-bg);border:1px solid var(--line);border-radius:6px;padding:8px 12px;transition:border-color .15s">
            <span style="display:block;color:var(--dim);font-size:11px;margin-bottom:4px">端口</span>
            <input type="text" id="nodeListenPort" inputmode="numeric" style="border:none;background:transparent;padding:0;font-weight:600;font-size:13px;width:100%" placeholder="26060">
          </div>
        </div>
        <div id="nodeDynamicLoopbackCard" style="display:none;background:var(--input-bg);border:1px solid var(--line);border-radius:6px;padding:10px 12px">
          <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap">
            <span style="font-size:12px;color:var(--text);font-weight:600">127.0.0.1:0 <span style="color:var(--accent);font-weight:500" id="nodeDynamicRuntimePortText">（内核自动分配）</span></span>
            <span style="font-size:11px;color:var(--dim)">由右上角「设置 → 动态回环端口配置」统一管理</span>
          </div>
        </div>
      </div>
    </div>
    <div class="foot">
      <span class="spacer"></span>
      <button data-close="editNodeModal">取消</button>
      <button class="primary" id="saveEditNodeBtn">保存修改</button>
    </div>
  </div>
</div>

<!-- Modal 3: SOCKS5 凭据与端口设置 -->
<div class="modal" id="credModal">
  <div class="sheet">
    <div class="head">
      <h2>内部桥接 SOCKS5 凭据与端口</h2>
      <span class="spacer"></span>
      <button class="icon" data-close="credModal"><svg viewBox="0 0 24 24"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg></button>
    </div>
    <div class="body">
      <div style="color:var(--dim);font-size:12px;margin-bottom:12px;line-height:1.5">
        ℹ️ 此端口是 sout 在 VPS 本地（127.0.0.1）监听的内部 SOCKS5 桥接隧道，供 s-ui / sing-box 入站节点做分流路由对接。流量在 VPS 出口处将以对应的真实协议（WireGuard、HTTPS、HTTP 或 OpenVPN）发送到远端。
      </div>
      <div style="font-family:ui-monospace,SFMono-Regular,Menlo,monospace;background:var(--input-bg);padding:10px;border-radius:6px;border:1px solid var(--line);word-break:break-all;margin-bottom:12px" id="credURL"></div>
      <label class="f"><span>用户名</span><input id="crUser" type="text" placeholder="输入用户名"></label>
      <label class="f"><span>密码</span><input id="crPass" type="text" placeholder="输入密码"></label>
      <label class="f"><span>内部桥接端口</span><input id="crPort" type="text" inputmode="numeric" placeholder="如 43440"></label>
    </div>
    <div class="foot">
      <button id="copyCredBtn">复制内部连接串</button>
      <span class="spacer"></span>
      <button data-close="credModal">取消</button>
      <button class="primary" id="saveCredBtn">保存修改</button>
    </div>
  </div>
</div>

<!-- Modal 4: 导出订阅链接 -->
<div class="modal" id="exportModal">
  <div class="sheet" style="max-width:440px">
    <div class="head">
      <h2>导出订阅</h2>
      <span class="spacer"></span>
      <button class="icon" data-close="exportModal"><svg viewBox="0 0 24 24"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg></button>
    </div>
    <div style="display:flex;border-bottom:1px solid var(--line);background:var(--card)">
      <button class="sub-tab-btn active" id="tabSubQrBtn" style="flex:1;padding:11px;background:transparent;border:0;border-bottom:2px solid var(--accent);color:var(--text);font-weight:600;font-size:13px;cursor:pointer;display:flex;align-items:center;justify-content:center;gap:6px">
        <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2"><rect x="3" y="3" width="7" height="7"/><rect x="14" y="3" width="7" height="7"/><rect x="14" y="14" width="7" height="7"/><rect x="3" y="14" width="7" height="7"/></svg>
        二维码
      </button>
      <button class="sub-tab-btn" id="tabSubUrlBtn" style="flex:1;padding:11px;background:transparent;border:0;border-bottom:2px solid transparent;color:var(--dim);font-weight:600;font-size:13px;cursor:pointer;display:flex;align-items:center;justify-content:center;gap:6px">
        <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2"><path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/></svg>
        链接
      </button>
    </div>
    <div class="body" style="padding:22px 20px;text-align:center">
      <!-- 左边：二维码视图 -->
      <div id="subQrSection" style="display:flex;flex-direction:column;align-items:center">
        <div style="display:inline-block;background:var(--track);color:var(--text);font-size:11px;padding:3px 12px;border-radius:12px;margin-bottom:16px;font-weight:500">订阅</div>
        <div style="background:#fff;padding:14px;border-radius:8px;box-shadow:0 4px 16px rgba(0,0,0,.4);display:inline-flex;align-items:center;justify-content:center">
          <div id="subQrBox" style="width:200px;height:200px;display:flex;align-items:center;justify-content:center"></div>
        </div>
        <div style="margin-top:14px;color:var(--dim);font-size:12px">支持小火箭 / Clash / v2rayN 等客户端直接扫码导入</div>
      </div>

      <!-- 右边：链接视图 -->
      <div id="subUrlSection" style="display:none;text-align:left">
        <label class="f" style="margin-bottom:12px">
          <span>当前订阅链接 (包含母机直连与分流全部节点)</span>
          <textarea id="subUrlInput" readonly spellcheck="false" rows="3" style="font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px;resize:none;word-break:break-all;margin-top:6px"></textarea>
        </label>
        <div style="display:flex;gap:10px;margin-top:14px">
          <button class="primary" id="copySubUrlBtn" style="flex:1;display:flex;align-items:center;justify-content:center;gap:6px">
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2"><rect x="9" y="9" width="13" height="13" rx="2" ry="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>
            复制订阅链接
          </button>
          <button id="openSubTabBtn" style="flex:1;display:flex;align-items:center;justify-content:center;gap:6px">
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2"><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/><polyline points="15 3 21 3 21 9"/><line x1="10" y1="14" x2="21" y2="3"/></svg>
            新窗口打开
          </button>
        </div>
      </div>
    </div>
  </div>
</div>

<!-- Modal 5: 设置 -->
<div class="modal" id="settingsModal">
  <div class="sheet">
    <div class="head">
      <h2>设置</h2>
      <span class="spacer"></span>
      <button class="icon" data-close="settingsModal"><svg viewBox="0 0 24 24"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg></button>
    </div>
    <div class="body">
      <!-- 隐藏 dummy input 阻止浏览器密码管理器自动将用户名填入后续文本框 -->
      <input type="text" style="display:none" autocomplete="username">
      <label class="f"><span>访问口令</span>
        <input id="setPw" type="password" placeholder="留空则不修改" autocomplete="new-password"></label>
      <label class="f"><span>访问路径 (URL 前缀)</span>
        <input id="setPath" type="text" placeholder="如 soute1e47086 (留空则无前缀)" autocomplete="off">
        <span style="font-size:11px;color:var(--dim);margin-top:2px">⚠️ 提示：若使用反向代理（域名/隧道）访问，请勿随意修改此项，否则将导致反代失效出现 404</span></label>
      <div id="setDynamicLoopbackBox" style="background:var(--surface-2);border:1px solid var(--line);border-radius:6px;padding:10px 12px;margin:10px 0">
        <label id="setDynamicLoopbackLabel" style="display:flex;align-items:center;gap:8px;cursor:pointer;font-weight:600;font-size:13px;user-select:none">
          <input type="checkbox" id="setDynamicLoopback" style="width:16px;height:16px;accent-color:var(--accent);cursor:pointer">
          <span>动态回环端口配置 <span style="font-weight:400;font-size:11px;color:var(--dim)">(127.0.0.1:0)</span></span>
        </label>
        <div id="setDynamicLoopbackDesc" style="font-size:11px;color:var(--dim);margin-top:6px;line-height:1.5">
          💡 内部端口紧张的机器（如 serv00）建议开启。开启后将统一接管隧道/反代模式下的 Web 面板端口与内嵌 sing-box 隧道回源节点 (vless-argo) 端口。
        </div>
        <div id="setDynamicLoopbackRuntimeHint" style="display:none;font-size:11px;color:var(--accent);margin-top:6px"></div>
      </div>

      <div id="setFixedPortGroup">
        <label class="f"><span>管理端口</span>
          <input id="setPort" type="text" inputmode="numeric"></label>
        <label class="f"><span>监听地址</span>
          <select id="setListen">
            <option value="0.0.0.0">0.0.0.0 (公网直接访问)</option>
            <option value="127.0.0.1">127.0.0.1 (仅内网，用于反代)</option>
          </select>
        </label>
      </div>
      <label class="f"><span>面板 URL (如 https://example.com 或 https://example.com/，不带路径)</span>
        <input id="setPanelUrl" type="text" placeholder="如 https://example.com 或 https://example.com/"></label>

      <div style="border-top:1px solid var(--line);margin-top:14px;padding-top:14px">
        <label style="display:flex;align-items:center;gap:8px;cursor:pointer;font-weight:600;font-size:13px;user-select:none">
          <input type="checkbox" id="setSSLEnabled" style="width:16px;height:16px;cursor:pointer">
          <span>开启 SSL (HTTPS 安全连接)</span>
        </label>
        <div id="sslConfigBox" style="display:none;margin-top:10px">
          <label class="f"><span>域名</span>
            <input id="setSSLDomain" type="text" placeholder="如 sout.example.com"></label>
          <label class="f"><span>SSL 密钥 (Key) 路径</span>
            <input id="setSSLKey" type="text" placeholder="如 /etc/s-ui/cert/private.key 或 /root/cert/key.pem"></label>
          <label class="f"><span>SSL 证书 (cert) 路径</span>
            <input id="setSSLCert" type="text" placeholder="如 /etc/s-ui/cert/fullchain.pem 或 /root/cert/cert.crt"></label>
        </div>
      </div>

      <div style="border-top:1px solid var(--line);margin-top:14px;padding-top:14px">
        <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:8px">
          <div>
            <div style="font-weight:600;font-size:13px">版本与系统更新</div>
            <div id="updateCurVer" style="font-size:12px;color:var(--dim)">当前版本: 点击右侧按钮检查</div>
          </div>
          <button type="button" id="checkUpdateBtn" style="font-size:12px;padding:5px 10px">检查更新</button>
        </div>
        <div id="updateInfoBox" style="display:none;background:var(--surface-2);border:1px solid var(--line);border-radius:4px;padding:10px;margin-top:8px;font-size:12px"></div>
      </div>
    </div>
    <div class="foot">
      <span class="spacer"></span>
      <button data-close="settingsModal">取消</button>
      <button class="primary" id="saveSettingsBtn">保存设置</button>
    </div>
  </div>
</div>

<!-- Modal: Cloudflare 隧道与轻量网关分流配置 -->
<div class="modal" id="tunnelModal" role="dialog" aria-modal="true" aria-labelledby="tnModalTitle">
  <div class="sheet tn-sheet">
    <div class="head">
      <div class="tn-head-icon" aria-hidden="true">
        <svg viewBox="0 0 24 24" width="16" height="16" style="fill:currentColor;stroke:none">
          <path d="M19.35 10.04C18.67 6.59 15.64 4 12 4 9.11 4 6.6 5.64 5.35 8.04 2.34 8.36 0 10.91 0 14c0 3.31 2.69 6 6 6h13c2.76 0 5-2.24 5-5 0-2.64-2.05-4.78-4.65-4.96z"/>
        </svg>
      </div>
      <div>
        <h2 id="tnModalTitle">Cloudflare 隧道与分流网关</h2>
        <div class="tn-head-sub">内嵌轻量反代分流 · 隐藏源站 IP 与管理端口</div>
      </div>
      <span class="spacer"></span>
      <button type="button" class="icon" data-close="tunnelModal" aria-label="关闭隧道配置面板"><svg viewBox="0 0 24 24"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg></button>
    </div>

    <div class="body">
      <!-- 1. 加载中 -->
      <div id="tnLoading" class="tn-loading" role="status" aria-live="polite">
        <span class="tn-spinner" aria-hidden="true"></span>
        <span>正在获取隧道与分流网关状态...</span>
      </div>

      <!-- 2. 当前已配置状态卡片 -->
      <div id="tnStatusCard" style="display:none">
        <!-- 概览横幅 -->
        <div class="tn-hero">
          <div class="tn-hero-top">
            <div class="tn-hero-brand">
              <div class="tn-cloud-emblem" aria-hidden="true">
                <svg viewBox="0 0 24 24" width="20" height="20" style="fill:currentColor;stroke:none">
                  <path d="M19.35 10.04C18.67 6.59 15.64 4 12 4 9.11 4 6.6 5.64 5.35 8.04 2.34 8.36 0 10.91 0 14c0 3.31 2.69 6 6 6h13c2.76 0 5-2.24 5-5 0-2.64-2.05-4.78-4.65-4.96z"/>
                </svg>
              </div>
              <div style="min-width:0">
                <div id="tnModeTitle" class="tn-hero-title">Cloudflare 隧道</div>
                <div class="tn-hero-sub" id="tnModeSub">边缘流量经本地轻量网关自动分发</div>
              </div>
            </div>
            <div class="tn-badges">
              <span id="tnStatusBadge" class="tn-pill ok"><span class="tn-pill-dot" aria-hidden="true"></span><span class="tn-pill-text">隧道运行中</span></span>
              <span id="tnGatewayBadge" class="tn-pill ok"><span class="tn-pill-dot" aria-hidden="true"></span><span class="tn-pill-text">网关就绪</span></span>
            </div>
          </div>

          <div class="tn-domain-bar">
            <span class="tn-domain-label">托管域名</span>
            <a id="tnDomainLink" class="tn-domain-link" href="#" target="_blank" rel="noopener noreferrer">-</a>
            <button type="button" id="tnCopyDomainBtn" class="tn-mini-btn" title="复制完整面板访问 URL">
              <svg viewBox="0 0 24 24"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>
              复制面板地址
            </button>
          </div>

          <div class="tn-meta-strip">
            <span class="tn-meta-item">
              <svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="11" width="18" height="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/></svg>
              凭据 <code id="tnTokenMasked">已配置</code>
            </span>
            <span class="tn-meta-item">
              <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 2v4M12 18v4M2 12h4M18 12h4"/></svg>
              回源 <code id="tnTunnelPort">127.0.0.1:8081</code>
            </span>
            <span class="tn-meta-item">
              <svg viewBox="0 0 24 24" aria-hidden="true"><polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/></svg>
              默认 <code id="tnProtocolBadge">QUIC</code>
            </span>
          </div>
        </div>

        <!-- 4 路边缘隧道池 -->
        <div class="tn-slots-card">
          <div class="tn-slots-head">
            <div class="tn-slots-title">
              <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2L2 7l10 5 10-5-10-5z"/><path d="M2 12l10 5 10-5"/><path d="M2 17l10 5 10-5"/></svg>
              边缘隧道池 (4 路并发)
            </div>
            <div class="tn-slots-actions">
              <span id="tnPrimarySummary" class="tn-route-origin">主用: 隧道 #1</span>
              <button type="button" id="tnSuiEditBtn" class="tn-sui-edit-trigger" aria-expanded="false" hidden>
                <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/></svg>
                <span>全局配置</span>
              </button>
            </div>
          </div>
          <div id="tnSuiGlobalEditor" class="tn-sui-bar" hidden></div>
          <div id="tnSlotsGrid" class="tn-slots-grid"></div>
        </div>

        <!-- 路由映射拓扑 -->
        <div class="tn-route-card">
          <div class="tn-route-head">
            <div class="tn-route-title">
              <svg viewBox="0 0 24 24"><circle cx="6" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><path d="M20 4v16"/><path d="M9 6h6a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H9"/></svg>
              内置轻量反代网关路由映射
            </div>
            <span id="tnBackPortHint" class="tn-route-origin">回源 127.0.0.1:8081</span>
          </div>
          <div class="tn-route-list">
            <div class="tn-route-row">
              <div class="tn-route-svc">
                <span class="tn-route-ico" aria-hidden="true">
                  <svg viewBox="0 0 24 24"><rect x="3" y="3" width="18" height="18" rx="2"/><path d="M3 9h18"/><path d="M9 21V9"/></svg>
                </span>
                <div style="min-width:0">
                  <div class="tn-route-name">sout 管理面板</div>
                  <div class="tn-route-note">隔离路径反代</div>
                </div>
              </div>
              <button type="button" class="tn-route-path" data-tn-copy-path="sout" title="点击复制完整管理面板 URL">
                <span id="tnSoutPath">/sout/</span>
                <svg viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>
              </button>
              <div class="tn-route-target">
                <span aria-hidden="true">→</span>
                <span id="tnSoutPort" class="tn-route-target-pill">127.0.0.1:43322</span>
              </div>
            </div>

            <div class="tn-route-row">
              <div class="tn-route-svc">
                <span class="tn-route-ico ws" aria-hidden="true">
                  <svg viewBox="0 0 24 24"><path d="M5 12h14"/><path d="m12 5 7 7-7 7"/></svg>
                </span>
                <div style="min-width:0">
                  <div class="tn-route-name">节点 WebSocket 透传</div>
                  <div class="tn-route-note">零缓冲流式转发</div>
                </div>
              </div>
              <code class="tn-route-path static" id="tnWsPath">/wsargo*</code>
              <div class="tn-route-target">
                <span aria-hidden="true">→</span>
                <span id="tnNodePort" class="tn-route-target-pill">127.0.0.1:26060</span>
              </div>
            </div>

            <div class="tn-route-row">
              <div class="tn-route-svc">
                <span class="tn-route-ico sub" aria-hidden="true">
                  <svg viewBox="0 0 24 24"><path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/></svg>
                </span>
                <div style="min-width:0">
                  <div class="tn-route-name">免密独立订阅入口</div>
                  <div class="tn-route-note">客户端导入链接</div>
                </div>
              </div>
              <button type="button" class="tn-route-path" data-tn-copy-path="sub" title="点击复制完整免密订阅 URL">
                <span id="tnSubPath">/sub*</span>
                <svg viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>
              </button>
              <div class="tn-route-target">
                <span aria-hidden="true">→</span>
                <span class="tn-route-target-pill" style="color:var(--ok);border-color:var(--ok-line);background:var(--ok-soft)">自动重写直达</span>
              </div>
            </div>

            <div id="tnSuiRow" class="tn-route-row" style="display:none">
              <div class="tn-route-svc">
                <span class="tn-route-ico sui" aria-hidden="true">
                  <svg viewBox="0 0 24 24"><rect x="2" y="2" width="20" height="8" rx="2"/><rect x="2" y="14" width="20" height="8" rx="2"/><line x1="6" y1="6" x2="6.01" y2="6"/><line x1="6" y1="18" x2="6.01" y2="18"/></svg>
                </span>
                <div style="min-width:0">
                  <div class="tn-route-name">s-ui 节点管理面板</div>
                  <div class="tn-route-note">共存面板分流</div>
                </div>
              </div>
              <button type="button" class="tn-route-path" data-tn-copy-path="sui" title="点击复制完整 s-ui 面板 URL">
                <span id="tnSuiPath">/sui/</span>
                <svg viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>
              </button>
              <div class="tn-route-target">
                <span aria-hidden="true">→</span>
                <span id="tnSuiPort" class="tn-route-target-pill">127.0.0.1:2096</span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- 3. 配置 / 更换隧道表单卡片 -->
      <div id="tnConfigCard" style="display:none">
        <form id="tnConfigForm" novalidate>
          <div class="tn-form-intro">
            <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="10"/><line x1="12" y1="16" x2="12" y2="12"/><line x1="12" y1="8" x2="12.01" y2="8"/></svg>
            <div>支持绑定自有域名的 <b>命名固定隧道</b>，或一键申请免域名的 <b>免费临时隧道</b>；保存后服务将自动切入本地网关保护。</div>
          </div>

          <!-- 接入模式单选卡片 -->
          <fieldset class="tn-fieldset">
            <legend class="tn-legend">接入模式</legend>
            <div class="tn-choice-grid">
              <label class="tn-choice-card" for="tnModeNamed">
                <input type="radio" id="tnModeNamed" name="tnMode" value="named" checked>
                <div class="tn-choice-head">
                  <span class="tn-choice-title">
                    <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="10"/><path d="M2 12h20"/><path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z"/></svg>
                    命名固定隧道
                  </span>
                  <span class="tn-choice-radio" aria-hidden="true"></span>
                </div>
                <span class="tn-choice-desc">绑定自有域名与 Zero Trust Token，域名永久不变</span>
              </label>

              <label class="tn-choice-card" for="tnModeQuick">
                <input type="radio" id="tnModeQuick" name="tnMode" value="quick">
                <div class="tn-choice-head">
                  <span class="tn-choice-title">
                    <svg viewBox="0 0 24 24" aria-hidden="true"><polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/></svg>
                    免费临时隧道
                  </span>
                  <span class="tn-choice-radio" aria-hidden="true"></span>
                </div>
                <span class="tn-choice-desc">免域名免 Token，自动分配 trycloudflare.com 地址</span>
              </label>
            </div>
          </fieldset>

          <!-- 临时隧道提示 -->
          <div id="tnQuickModeNote" class="tn-quick-note">
            <b>已选择免费临时隧道模式</b>：无需提前准备域名与 Token，点击下方「保存并应用隧道」后，系统将自动向 Cloudflare 申请临时隧道并配置路由映射。
          </div>

          <!-- 命名隧道字段 -->
          <div id="tnNamedFieldsBox" class="tn-field-group">
            <div class="tn-field">
              <label class="tn-label" for="tnInputDomain">
                <span>隧道域名 (Domain)</span>
                <span class="tn-label-hint">已在 Cloudflare 托管的域名</span>
              </label>
              <input id="tnInputDomain" name="domain" type="text" placeholder="例如 node.example.com" autocomplete="off" autocorrect="off" autocapitalize="none" spellcheck="false" aria-describedby="tnDomainHelp">
              <span id="tnDomainHelp" class="tn-help">请在 Cloudflare Zero Trust 中将此域名的 Public Hostname 指向本机回源端口。</span>
            </div>

            <div class="tn-field">
              <label class="tn-label" for="tnInputToken">
                <span>隧道 Token (Tunnel Token)</span>
                <span class="tn-label-hint">已有隧道保持掩码即沿用原凭据</span>
              </label>
              <div class="tn-input-wrap">
                <input id="tnInputToken" name="token" type="password" placeholder="粘贴 eyJhIjoi... 开头的隧道 Token" autocomplete="off" autocorrect="off" autocapitalize="none" spellcheck="false">
                <button type="button" id="tnToggleTokenBtn" class="tn-eye-btn" aria-pressed="false" aria-label="显示或隐藏隧道 Token" title="显示/隐藏 Token">
                  <svg id="tnEyeIconOpen" viewBox="0 0 24 24" width="15" height="15"><path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z"/><circle cx="12" cy="12" r="3"/></svg>
                  <svg id="tnEyeIconClosed" viewBox="0 0 24 24" width="15" height="15" style="display:none"><path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19m-6.72-1.07a3 3 0 1 1-4.24-4.24"/><line x1="1" y1="1" x2="23" y2="23"/></svg>
                </button>
              </div>
            </div>
          </div>

          <!-- 端口与传输协议 -->
          <div class="tn-field-group" style="margin-bottom:4px">
            <div class="tn-field">
              <label class="tn-label" for="tnInputPort">
                <span>本地回源端口 (Port)</span>
                <span class="tn-label-hint">默认 8081</span>
              </label>
              <input id="tnInputPort" name="port" type="text" value="8081" inputmode="numeric" pattern="\d+" placeholder="8081" autocomplete="off">
            </div>

            <fieldset class="tn-fieldset" style="margin-bottom:0">
              <legend class="tn-legend">隧道传输协议 (Protocol)</legend>
              <input type="hidden" id="tnInputProtocol" value="quic">
              <div class="tn-choice-grid">
                <label class="tn-choice-card" for="tnProtoQuic">
                  <input type="radio" id="tnProtoQuic" name="tnProtocolRadio" value="quic" checked>
                  <div class="tn-choice-head">
                    <span class="tn-choice-title">QUIC <span class="tn-choice-tag">推荐</span></span>
                    <span class="tn-choice-radio" aria-hidden="true"></span>
                  </div>
                  <span class="tn-choice-desc">基于 UDP 传输，握手更快、抗丢包与延迟表现更优</span>
                </label>

                <label class="tn-choice-card" for="tnProtoHttp2">
                  <input type="radio" id="tnProtoHttp2" name="tnProtocolRadio" value="http2">
                  <div class="tn-choice-head">
                    <span class="tn-choice-title">HTTP/2</span>
                    <span class="tn-choice-radio" aria-hidden="true"></span>
                  </div>
                  <span class="tn-choice-desc">基于 TCP 传输，适合屏蔽或限速 UDP 的网络环境</span>
                </label>
              </div>
            </fieldset>
          </div>

          <div id="tnActionMsg" class="tn-msg" role="status" aria-live="polite"></div>
        </form>
      </div>
    </div>

    <div class="foot tn-foot">
      <!-- 状态视图底部工具栏 -->
      <div id="tnStatusFoot" class="tn-foot-group" style="display:none;width:100%;justify-content:space-between">
        <button type="button" id="tnDeleteBtn" class="tn-danger-btn">
          <svg viewBox="0 0 24 24"><path d="M3 6h18"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/></svg>
          关闭隧道
        </button>
        <div class="tn-foot-group">
          <button type="button" id="tnRestartBtn">
            <svg viewBox="0 0 24 24"><path d="M21 12a9 9 0 1 1-3-6.7L21 8"/><path d="M21 3v5h-5"/></svg>
            重启隧道
          </button>
          <button type="button" id="tnSwitchToConfigBtn" class="primary">
            <svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/></svg>
            更换/配置隧道
          </button>
          <button type="button" data-close="tunnelModal">关闭</button>
        </div>
      </div>

      <!-- 配置视图底部工具栏 -->
      <div id="tnConfigFoot" class="tn-foot-group" style="display:none;width:100%;justify-content:flex-end">
        <button type="button" id="tnCancelConfigBtn" style="display:none">返回状态</button>
        <button type="button" data-close="tunnelModal">取消</button>
        <button type="submit" form="tnConfigForm" id="tnSaveConfigBtn" class="primary">
          <svg viewBox="0 0 24 24"><path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2z"/><polyline points="17 21 17 13 7 13 7 21"/><polyline points="7 3 7 8 15 8"/></svg>
          保存并应用隧道
        </button>
      </div>

      <!-- 加载状态底部 -->
      <div id="tnLoadingFoot" class="tn-foot-group" style="width:100%;justify-content:flex-end">
        <button type="button" data-close="tunnelModal">关闭</button>
      </div>
    </div>
  </div>
</div>

<!-- Modal: 隧道平滑切换迁移指引 (绝不强跳，杜绝503丢失页面) -->
<div class="modal" id="tnMigrationModal" data-static="true" role="dialog" aria-modal="true" aria-labelledby="tnMigTitle">
  <div class="sheet tn-sheet" style="border-color:var(--accent)">
    <div class="head">
      <div class="tn-head-icon" style="color:var(--accent);background:var(--accent-soft);border-color:var(--accent-line)" aria-hidden="true">
        <svg viewBox="0 0 24 24" width="16" height="16"><path d="M21 12a9 9 0 1 1-6.219-8.56"/></svg>
      </div>
      <div>
        <h2 id="tnMigTitle">Cloudflare 边缘隧道正在平滑接入</h2>
        <div class="tn-head-sub">保留当前会话引导迁移 · 自动探测边缘路由就绪状态</div>
      </div>
    </div>
    <div class="body">
      <div class="tn-mig-banner">
        <div class="tn-mig-banner-ico" aria-hidden="true">
          <svg viewBox="0 0 24 24" width="17" height="17"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/><path d="m9 12 2 2 4-4"/></svg>
        </div>
        <div>
          <div class="tn-mig-banner-title">隧道配置已应用，后端已切入本地反代保护</div>
          <div class="tn-mig-banner-desc">Cloudflare 边缘节点正在完成路由分发与 TLS 握手（通常需 10–30 秒），请保存下方新访问地址：</div>
        </div>
      </div>

      <!-- 新地址常驻卡片 -->
      <div class="tn-mig-url-card">
        <label for="tnMigrateUrlInput" style="font-size:12px;font-weight:600;color:var(--text);display:block">新的 Web 管理面板访问地址</label>
        <div class="tn-mig-url-box">
          <input id="tnMigrateUrlInput" type="text" readonly spellcheck="false">
          <button type="button" id="tnMigrateCopyBtn" class="primary" style="padding:5px 11px;font-size:12px">
            <svg viewBox="0 0 24 24" width="13" height="13"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>
            复制地址
          </button>
        </div>
        <div style="display:flex;gap:8px;align-items:center;justify-content:space-between;flex-wrap:wrap">
          <span style="font-size:11px;color:var(--dim)">访问口令保持不变，原公网端口已收敛安全保护</span>
          <a id="tnMigrateNewTabLink" href="#" target="_blank" rel="noopener noreferrer" style="font-size:12px;color:var(--accent);text-decoration:none;font-weight:600">在新标签页打开 ↗</a>
        </div>
      </div>

      <!-- 实时探测状态 -->
      <div class="tn-mig-probe-card" role="status" aria-live="polite">
        <div class="tn-mig-probe-row">
          <span id="tnMigrateDot" class="tn-mig-dot pulsing" aria-hidden="true"></span>
          <span id="tnMigrateStatusText" style="color:var(--text);font-weight:600">正在等待 Cloudflare 边缘网络建立路由... (探测中 0/25)</span>
        </div>
        <div class="tn-mig-progress" aria-hidden="true">
          <div id="tnMigrateProgressBar" class="tn-mig-progress-bar"></div>
        </div>
        <div id="tnMigrateTip" style="font-size:11px;color:var(--dim);line-height:1.45">
          若遇 Cloudflare 503/521/522 报错无需慌张，这仅表示边缘节点尚在握手同步中，稍候刷新即可就绪。
        </div>
      </div>
    </div>
    <div class="foot tn-foot" style="justify-content:flex-end">
      <button type="button" id="tnMigrateStayBtn">留在当前页</button>
      <button type="button" id="tnMigrateGoBtn" class="primary" disabled>等待边缘网络就绪…</button>
    </div>
  </div>
</div>

<!-- Modal: 添加节点 -->
<div class="modal" id="addNodePresetModal">
  <div class="sheet" style="max-width:640px">
    <div class="head">
      <h2 style="display:flex;align-items:center;gap:8px">
        <svg viewBox="0 0 24 24" style="color:var(--accent)"><path d="M12 5v14"/><path d="M5 12h14"/></svg>
        添加节点
      </h2>
      <span class="spacer"></span>
      <button class="icon" data-close="addNodePresetModal"><svg viewBox="0 0 24 24"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg></button>
    </div>
    <div class="body" style="padding-top:14px">
      <!-- 模式提示横幅 -->
      <div style="background:var(--surface-2);border:1px solid var(--line);border-radius:6px;padding:8px 12px;margin-bottom:14px;font-size:12px">
        当前模式: <b id="presetBackendMode" style="color:var(--accent)">检测中...</b>
      </div>

      <!-- 预设选项卡切换按钮 (自适应网格，保证标题与“已存在”徽章不挤压) -->
      <div class="preset-tab-grid">
        <button class="preset-tab-btn active" id="tabBtnVlessReality" style="padding:10px 6px;text-align:center;border-radius:6px;border:1px solid var(--accent);background:var(--card);cursor:pointer;min-width:0;width:100%;box-sizing:border-box">
          <div id="tabTitleVlessReality" style="font-weight:600;font-size:13px;color:var(--text);display:flex;align-items:center;justify-content:center;gap:4px;flex-wrap:wrap">VLESS-Reality</div>
        </button>
        <button class="preset-tab-btn" id="tabBtnVlessArgo" style="padding:10px 6px;text-align:center;border-radius:6px;border:1px solid var(--line);background:var(--card);cursor:pointer;min-width:0;width:100%;box-sizing:border-box">
          <div id="tabTitleVlessArgo" style="font-weight:600;font-size:13px;color:var(--text);display:flex;align-items:center;justify-content:center;gap:4px;flex-wrap:wrap">VLESS-Argo</div>
        </button>
        <button class="preset-tab-btn" id="tabBtnTuic" style="padding:10px 6px;text-align:center;border-radius:6px;border:1px solid var(--line);background:var(--card);cursor:pointer;min-width:0;width:100%;box-sizing:border-box">
          <div id="tabTitleTuic" style="font-weight:600;font-size:13px;color:var(--text);display:flex;align-items:center;justify-content:center;gap:4px;flex-wrap:wrap">TUIC</div>
        </button>
        <button class="preset-tab-btn" id="tabBtnHy2" style="padding:10px 6px;text-align:center;border-radius:6px;border:1px solid var(--line);background:var(--card);cursor:pointer;min-width:0;width:100%;box-sizing:border-box">
          <div id="tabTitleHy2" style="font-weight:600;font-size:13px;color:var(--text);display:flex;align-items:center;justify-content:center;gap:4px;flex-wrap:wrap">Hysteria2</div>
        </button>
        <button class="preset-tab-btn" id="tabBtnVlessCdnTls" style="padding:10px 6px;text-align:center;border-radius:6px;border:1px solid var(--line);background:var(--card);cursor:pointer;min-width:0;width:100%;box-sizing:border-box">
          <div id="tabTitleVlessCdnTls" style="font-weight:600;font-size:13px;color:var(--text);display:flex;align-items:center;justify-content:center;gap:4px;flex-wrap:wrap">vless-cdn-tls</div>
        </button>
      </div>

      <!-- 内容卡片 1: VLESS-Reality (默认) -->
      <div id="tabContentVlessReality" class="preset-tab-content" style="display:block">
        <div style="background:var(--card);border:1px solid var(--line);border-radius:8px;padding:14px;margin-bottom:14px;font-size:12px;line-height:1.6">
          <div style="font-weight:600;font-size:13px;color:var(--accent);margin-bottom:6px">VLESS-Reality</div>
          <div style="color:var(--dim);margin-bottom:10px">
            直连节点，无需自备域名与 SSL 证书。
          </div>
          <div id="presetRealityExistAlert" style="display:none;background:rgba(210,153,34,0.15);border:1px solid var(--warn);color:var(--warn);border-radius:6px;padding:8px 12px;margin-bottom:10px;font-size:12px;line-height:1.5"></div>
          <div style="display:flex;flex-direction:column;gap:10px">
            <div>
              <label style="display:block;font-weight:600;margin-bottom:4px">伪装域名 (SNI):</label>
              <input id="presetRealitySNI" type="text" value="apple.com" placeholder="例如 apple.com 或 www.microsoft.com" style="width:100%;box-sizing:border-box">
            </div>
            <div>
              <label style="display:block;font-weight:600;margin-bottom:4px">监听端口 (留空自动分配):</label>
              <input id="presetRealityPort" type="number" placeholder="默认 2083" style="width:100%;box-sizing:border-box">
            </div>
          </div>
        </div>
        <div style="display:flex;justify-content:flex-end">
          <button id="createPresetRealityBtn" class="primary" style="padding:8px 20px">创建节点</button>
        </div>
      </div>

      <!-- 内容卡片 2: VLESS-Argo -->
      <div id="tabContentVlessArgo" class="preset-tab-content" style="display:none">
        <div style="background:var(--card);border:1px solid var(--line);border-radius:8px;padding:14px;margin-bottom:14px;font-size:12px;line-height:1.6">
          <div style="font-weight:600;font-size:13px;color:var(--accent);margin-bottom:6px">VLESS-Argo</div>
          <div style="color:var(--dim);margin-bottom:10px">
            通过 Cloudflare 隧道 443 端口接入与回源。
          </div>
          <div id="presetArgoExistAlert" style="display:none;background:rgba(210,153,34,0.15);border:1px solid var(--warn);color:var(--warn);border-radius:6px;padding:8px 12px;margin-bottom:10px;font-size:12px;line-height:1.5"></div>
          <div id="presetArgoWarn" style="display:none;background:rgba(210,153,34,0.15);border:1px solid var(--warn);color:var(--warn);border-radius:6px;padding:8px 12px;margin-bottom:10px">
            ⚠️ 未检测到运行中的隧道，请先配置隧道或手动填入域名。
          </div>
          <div style="display:flex;flex-direction:column;gap:10px">
            <div>
              <label style="display:block;font-weight:600;margin-bottom:4px">域名:</label>
              <input id="presetArgoDomain" type="text" placeholder="例如 node.example.com" style="width:100%;box-sizing:border-box">
            </div>
            <div style="display:grid;grid-template-columns:1fr 1fr;gap:10px">
              <div>
                <label style="display:block;font-weight:600;margin-bottom:4px">回源端口:</label>
                <input id="presetArgoPort" type="number" value="2082" placeholder="默认 2082" style="width:100%;box-sizing:border-box">
              </div>
              <div>
                <label style="display:block;font-weight:600;margin-bottom:4px">WebSocket 路径:</label>
                <input id="presetArgoPath" type="text" value="/wsargo" placeholder="例如 /wsargo" style="width:100%;box-sizing:border-box">
              </div>
            </div>
          </div>
        </div>
        <div style="display:flex;justify-content:flex-end">
          <button id="createPresetArgoBtn" class="primary" style="padding:8px 20px">创建节点</button>
        </div>
      </div>

      <!-- 内容卡片 3: TUIC -->
      <div id="tabContentTuic" class="preset-tab-content" style="display:none">
        <div style="background:var(--card);border:1px solid var(--line);border-radius:8px;padding:14px;margin-bottom:14px;font-size:12px;line-height:1.6">
          <div style="font-weight:600;font-size:13px;color:var(--accent);margin-bottom:6px">TUIC</div>
          <div style="color:var(--dim);margin-bottom:10px">
            基于 QUIC (UDP) 协议的独立 TUIC v5 节点，与 Hysteria2 互不干扰。
          </div>
          <div id="presetTuicExistAlert" style="display:none;background:rgba(210,153,34,0.15);border:1px solid var(--warn);color:var(--warn);border-radius:6px;padding:8px 12px;margin-bottom:10px;font-size:12px;line-height:1.5"></div>
          <div style="display:flex;flex-direction:column;gap:10px">
            <div>
              <label style="display:block;font-weight:600;margin-bottom:4px">监听端口 (UDP，留空自动分配):</label>
              <input id="presetTuicPort" type="number" min="1" max="65535" placeholder="留空自动分配随机高位端口" style="width:100%;box-sizing:border-box">
            </div>
            <div>
              <label style="display:block;font-weight:600;margin-bottom:6px">证书配置:</label>
              <div style="display:flex;flex-direction:column;gap:8px">
                <label style="display:flex;align-items:center;gap:6px;cursor:pointer">
                  <input type="radio" name="tuicCertType" value="self_signed" checked>
                  <span>自签证书 (客户端需开启跳过证书校验)</span>
                </label>
                <label id="tuicLocalCertRow" style="display:none;align-items:center;gap:6px;cursor:pointer">
                  <input type="radio" name="tuicCertType" value="local_acme">
                  <span>使用本地证书 (/home/acme/)</span>
                </label>
                <label style="display:flex;align-items:center;gap:6px;cursor:pointer">
                  <input type="radio" name="tuicCertType" value="custom">
                  <span>指定证书路径</span>
                </label>
              </div>
            </div>

            <div id="tuicLocalCertSelectBox" style="display:none;margin-top:6px">
              <label style="display:block;font-weight:600;margin-bottom:4px">选择本地证书:</label>
              <select id="tuicLocalCertSelect" style="width:100%;box-sizing:border-box;background:var(--input-bg);color:var(--text);border:1px solid var(--line);padding:8px;border-radius:6px"></select>
            </div>

            <div id="tuicCustomCertBox" style="display:none;margin-top:6px;flex-direction:column;gap:8px">
              <div>
                <label style="display:block;font-weight:600;margin-bottom:4px">域名:</label>
                <input id="tuicCustomDomain" type="text" placeholder="例如 example.com" style="width:100%;box-sizing:border-box">
              </div>
              <div>
                <label style="display:block;font-weight:600;margin-bottom:4px">证书文件路径 (fullchain.pem):</label>
                <input id="tuicCustomCertFile" type="text" placeholder="/etc/ssl/fullchain.pem" style="width:100%;box-sizing:border-box">
              </div>
              <div>
                <label style="display:block;font-weight:600;margin-bottom:4px">私钥文件路径 (privkey.pem):</label>
                <input id="tuicCustomKeyFile" type="text" placeholder="/etc/ssl/privkey.pem" style="width:100%;box-sizing:border-box">
              </div>
            </div>
          </div>
        </div>
        <div style="display:flex;justify-content:flex-end">
          <button id="createPresetTuicBtn" class="primary" style="padding:8px 20px">创建节点</button>
        </div>
      </div>

      <!-- 内容卡片 4: Hysteria2 -->
      <div id="tabContentHy2" class="preset-tab-content" style="display:none">
        <div style="background:var(--card);border:1px solid var(--line);border-radius:8px;padding:14px;margin-bottom:14px;font-size:12px;line-height:1.6">
          <div style="font-weight:600;font-size:13px;color:var(--accent);margin-bottom:6px">Hysteria2</div>
          <div style="color:var(--dim);margin-bottom:10px">
            基于 QUIC (UDP) 协议的独立 Hysteria2 节点，与 TUIC 互不干扰。
          </div>
          <div id="presetHy2ExistAlert" style="display:none;background:rgba(210,153,34,0.15);border:1px solid var(--warn);color:var(--warn);border-radius:6px;padding:8px 12px;margin-bottom:10px;font-size:12px;line-height:1.5"></div>
          <div style="display:flex;flex-direction:column;gap:10px">
            <div>
              <label style="display:block;font-weight:600;margin-bottom:4px">监听端口 (UDP，留空自动分配):</label>
              <input id="presetHy2Port" type="number" min="1" max="65535" placeholder="留空自动分配随机高位端口" style="width:100%;box-sizing:border-box">
            </div>
            <div>
              <label style="display:block;font-weight:600;margin-bottom:6px">证书配置:</label>
              <div style="display:flex;flex-direction:column;gap:8px">
                <label style="display:flex;align-items:center;gap:6px;cursor:pointer">
                  <input type="radio" name="hy2CertType" value="self_signed" checked>
                  <span>自签证书 (客户端需开启跳过证书校验)</span>
                </label>
                <label id="hy2LocalCertRow" style="display:none;align-items:center;gap:6px;cursor:pointer">
                  <input type="radio" name="hy2CertType" value="local_acme">
                  <span>使用本地证书 (/home/acme/)</span>
                </label>
                <label style="display:flex;align-items:center;gap:6px;cursor:pointer">
                  <input type="radio" name="hy2CertType" value="custom">
                  <span>指定证书路径</span>
                </label>
              </div>
            </div>

            <div id="hy2LocalCertSelectBox" style="display:none;margin-top:6px">
              <label style="display:block;font-weight:600;margin-bottom:4px">选择本地证书:</label>
              <select id="hy2LocalCertSelect" style="width:100%;box-sizing:border-box;background:var(--input-bg);color:var(--text);border:1px solid var(--line);padding:8px;border-radius:6px"></select>
            </div>

            <div id="hy2CustomCertBox" style="display:none;margin-top:6px;flex-direction:column;gap:8px">
              <div>
                <label style="display:block;font-weight:600;margin-bottom:4px">域名:</label>
                <input id="hy2CustomDomain" type="text" placeholder="例如 example.com" style="width:100%;box-sizing:border-box">
              </div>
              <div>
                <label style="display:block;font-weight:600;margin-bottom:4px">证书文件路径 (fullchain.pem):</label>
                <input id="hy2CustomCertFile" type="text" placeholder="/etc/ssl/fullchain.pem" style="width:100%;box-sizing:border-box">
              </div>
              <div>
                <label style="display:block;font-weight:600;margin-bottom:4px">私钥文件路径 (privkey.pem):</label>
                <input id="hy2CustomKeyFile" type="text" placeholder="/etc/ssl/privkey.pem" style="width:100%;box-sizing:border-box">
              </div>
            </div>
          </div>
        </div>
        <div style="display:flex;justify-content:flex-end">
          <button id="createPresetHy2Btn" class="primary" style="padding:8px 20px">创建节点</button>
        </div>
      </div>

      <!-- 内容卡片 4: vless-cdn-tls -->
      <div id="tabContentVlessCdnTls" class="preset-tab-content" style="display:none">
        <div style="background:var(--card);border:1px solid var(--line);border-radius:8px;padding:14px;margin-bottom:14px;font-size:12px;line-height:1.6">
          <div style="font-weight:600;font-size:13px;color:var(--accent);margin-bottom:6px">vless-cdn-tls</div>
          <div style="color:var(--dim);margin-bottom:10px">
            VLESS + WebSocket + TLS 套 CDN 节点（适配 Cloudflare 等 CDN 代理回源，不随安装预设）。
          </div>
          <div id="presetCdnTlsExistAlert" style="display:none;background:var(--accent-softer);border:1px solid var(--accent-line);color:var(--text);border-radius:6px;padding:8px 12px;margin-bottom:10px;font-size:12px;line-height:1.5"></div>
          <div style="display:flex;flex-direction:column;gap:10px">
            <div>
              <label style="display:block;font-weight:600;margin-bottom:4px">CDN 域名 (Host / SNI) <span style="color:var(--bad)">*</span>:</label>
              <input id="presetCdnTlsDomain" type="text" placeholder="例如 cdn.example.com" style="width:100%;box-sizing:border-box">
            </div>
            <div>
              <label style="display:block;font-weight:600;margin-bottom:4px">监听端口 (留空自动分配):</label>
              <input id="presetCdnTlsPort" type="number" min="1" max="65535" placeholder="默认 2053" style="width:100%;box-sizing:border-box">
              <div class="preset-port-chips" id="cdnTlsPortChips">
                <span style="font-size:11px;color:var(--dim)">Cloudflare HTTPS 端口:</span>
                <button type="button" class="preset-port-chip" data-cdn-port="443">443</button>
                <button type="button" class="preset-port-chip" data-cdn-port="2053">2053</button>
                <button type="button" class="preset-port-chip" data-cdn-port="2083">2083</button>
                <button type="button" class="preset-port-chip" data-cdn-port="2087">2087</button>
                <button type="button" class="preset-port-chip" data-cdn-port="2096">2096</button>
                <button type="button" class="preset-port-chip" data-cdn-port="8443">8443</button>
              </div>
            </div>
            <div>
              <label style="display:block;font-weight:600;margin-bottom:4px">WebSocket 路径 (留空随机生成):</label>
              <input id="presetCdnTlsPath" type="text" placeholder="留空自动随机，例如 /ws8a1b2c3d" style="width:100%;box-sizing:border-box">
            </div>
            <div>
              <label style="display:block;font-weight:600;margin-bottom:6px">TLS 证书配置:</label>
              <div style="display:flex;flex-direction:column;gap:8px">
                <label id="cdnTlsLocalCertRow" style="display:none;align-items:center;gap:6px;cursor:pointer">
                  <input type="radio" name="cdnTlsCertType" value="local_acme">
                  <span>使用本地证书 (/home/acme/)</span>
                </label>
                <label style="display:flex;align-items:center;gap:6px;cursor:pointer">
                  <input type="radio" name="cdnTlsCertType" value="self_signed" checked>
                  <span>自动自签证书 (/home/ssc/)</span>
                </label>
                <label style="display:flex;align-items:center;gap:6px;cursor:pointer">
                  <input type="radio" name="cdnTlsCertType" value="custom">
                  <span>自定义证书路径 (如 Cloudflare Origin 证书)</span>
                </label>
              </div>
            </div>

            <div id="cdnTlsLocalCertSelectBox" style="display:none;margin-top:2px">
              <label style="display:block;font-weight:600;margin-bottom:4px">选择本地证书:</label>
              <select id="cdnTlsLocalCertSelect" style="width:100%;box-sizing:border-box;background:var(--input-bg);color:var(--text);border:1px solid var(--line);padding:8px;border-radius:6px"></select>
            </div>

            <div id="cdnTlsCustomCertBox" style="display:none;margin-top:2px;flex-direction:column;gap:8px">
              <div>
                <label style="display:block;font-weight:600;margin-bottom:4px">证书文件路径 (fullchain.pem / origin.pem):</label>
                <input id="cdnTlsCustomCertFile" type="text" placeholder="/etc/ssl/fullchain.pem" style="width:100%;box-sizing:border-box">
              </div>
              <div>
                <label style="display:block;font-weight:600;margin-bottom:4px">私钥文件路径 (privkey.pem / origin.key):</label>
                <input id="cdnTlsCustomKeyFile" type="text" placeholder="/etc/ssl/privkey.pem" style="width:100%;box-sizing:border-box">
              </div>
            </div>

            <div style="background:var(--surface-2);border:1px solid var(--line);border-radius:6px;padding:8px 10px;font-size:11px;color:var(--dim);line-height:1.55">
              <div>• 本地受信任证书 / 自定义 Cloudflare Origin 证书 → Cloudflare SSL/TLS 模式选 <b style="color:var(--text)">Full (Strict)</b></div>
              <div>• 自动自签证书 → Cloudflare SSL/TLS 模式选 <b style="color:var(--text)">Full</b>（非 Strict）；客户端校验 CDN 边缘证书，无需开启不安全跳过。</div>
            </div>
          </div>
        </div>
        <div style="display:flex;justify-content:flex-end">
          <button id="createPresetCdnTlsBtn" class="primary" style="padding:8px 20px">创建节点</button>
        </div>
      </div>
    </div>
    <div class="foot">
      <span class="spacer"></span>
      <button data-close="addNodePresetModal">关闭</button>
    </div>
  </div>
</div>

<!-- Modal: SSL 证书管理 -->
<div class="modal" id="certModal">
  <div class="sheet" style="max-width:680px">
    <div class="head">
      <h2 style="display:flex;align-items:center;gap:8px">
        <svg viewBox="0 0 24 24" style="color:var(--accent)"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/><path d="m9 12 2 2 4-4"/></svg>
        SSL 证书管理
      </h2>
      <span class="spacer"></span>
      <button class="icon" data-close="certModal"><svg viewBox="0 0 24 24"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg></button>
    </div>
    <div class="body" style="padding-top:14px">
      <!-- 选项卡切换: 查看证书 vs 申请证书 -->
      <div style="display:grid;grid-template-columns:1fr 1fr;gap:8px;margin-bottom:16px">
        <button class="preset-tab-btn active" id="tabBtnCertList" style="padding:10px 4px;text-align:center;border-radius:6px;border:1px solid var(--accent);background:var(--card);cursor:pointer">
          <div style="font-weight:600;font-size:13px;color:var(--text)">已存在证书 (<span id="certCountBadge">0</span>)</div>
        </button>
        <button class="preset-tab-btn" id="tabBtnCertApply" style="padding:10px 4px;text-align:center;border-radius:6px;border:1px solid var(--line);background:var(--card);cursor:pointer">
          <div style="font-weight:600;font-size:13px;color:var(--text)">申请证书</div>
        </button>
      </div>

      <!-- Tab 1: 查看已有证书 -->
      <div id="tabContentCertList" style="display:block">
        <div id="certListContainer" style="display:flex;flex-direction:column;gap:10px;min-height:100px">
          <div style="text-align:center;color:var(--dim);padding:24px 0">正在加载证书...</div>
        </div>
      </div>

      <!-- Tab 2: 申请证书 -->
      <div id="tabContentCertApply" style="display:none">
        <div style="background:var(--card);border:1px solid var(--line);border-radius:8px;padding:14px;margin-bottom:14px;font-size:12px">
          <div style="margin-bottom:12px">
            <label style="display:block;font-weight:600;margin-bottom:6px">申请模式:</label>
            <div style="display:flex;gap:16px">
              <label style="display:flex;align-items:center;gap:6px;cursor:pointer">
                <input type="radio" name="applyCertMode" value="cloudflare" checked>
                <span>Cloudflare DNS-01 验证 (自动续期)</span>
              </label>
              <label style="display:flex;align-items:center;gap:6px;cursor:pointer">
                <input type="radio" name="applyCertMode" value="self_signed">
                <span>自签证书 (无需域名)</span>
              </label>
            </div>
          </div>

          <!-- Cloudflare 表单 -->
          <div id="applyCFBox" style="display:flex;flex-direction:column;gap:10px">
            <div>
              <label style="display:block;font-weight:600;margin-bottom:4px">域名:</label>
              <input id="inputCertDomain" type="text" placeholder="例如 node.example.com" style="width:100%;box-sizing:border-box">
            </div>
            <div>
              <label style="display:block;font-weight:600;margin-bottom:4px">Cloudflare API Token:</label>
              <input id="inputCertToken" type="password" placeholder="需包含 Zone.DNS:Edit 权限" style="width:100%;box-sizing:border-box">
            </div>
            <div style="display:flex;align-items:center;gap:6px">
              <input type="checkbox" id="inputCertForce">
              <label for="inputCertForce" style="cursor:pointer;color:var(--dim)">若本地已有有效证书，仍强制重新申请并覆盖</label>
            </div>
          </div>

          <!-- 自签证书表单 -->
          <div id="applySelfBox" style="display:none;flex-direction:column;gap:10px">
            <div>
              <label style="display:block;font-weight:600;margin-bottom:4px">伪装域名 (默认 apple.com):</label>
              <input id="inputSelfDomain" type="text" value="apple.com" placeholder="例如 apple.com" style="width:100%;box-sizing:border-box">
            </div>
          </div>
        </div>

        <div style="display:flex;justify-content:flex-end">
          <button id="submitApplyCertBtn" class="primary" style="padding:8px 20px">申请证书</button>
        </div>
      </div>
    </div>
    <div class="foot">
      <span class="spacer"></span>
      <button data-close="certModal">关闭</button>
    </div>
  </div>
</div>

<!-- Modal 6: 添加自定义出口 -->
<div class="modal" id="customExitModal">
  <div class="sheet" style="max-width:580px">
    <div class="head">
      <h2>添加自定义出口</h2>
      <span class="spacer"></span>
      <button class="icon" data-close="customExitModal"><svg viewBox="0 0 24 24"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg></button>
    </div>
    <div class="body">
      <label class="f" style="margin-bottom:12px">
        <span style="font-weight:600;margin-bottom:6px">直接粘贴 sing-box 支持的协议节点配置</span>
        <textarea id="csNodeText" rows="6" spellcheck="false" placeholder="直接粘贴 sing-box 支持的各类节点协议链接或 Outbound 配置 JSON：&#10;• 协议链接：tuic://..., hysteria2://... (hy2), vless://..., vmess://..., trojan://..., ss://..., wireguard://..., socks5://...&#10;• sing-box Outbound JSON：&#10;  {&quot;type&quot;: &quot;tuic&quot;, &quot;server&quot;: &quot;1.2.3.4&quot;, &quot;server_port&quot;: 443, ...}&#10;  {&quot;type&quot;: &quot;vless&quot;, &quot;server&quot;: &quot;1.2.3.4&quot;, &quot;server_port&quot;: 443, ...}&#10;  {&quot;type&quot;: &quot;hysteria2&quot;, &quot;server&quot;: &quot;1.2.3.4&quot;, &quot;server_port&quot;: 443, ...}&#10;  {&quot;type&quot;: &quot;wireguard&quot;, &quot;server&quot;: &quot;...&quot;, &quot;server_port&quot;: 2408, ...}" style="width:100%;border:1px solid var(--line);background:var(--input-bg);color:var(--text);font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px;line-height:1.5;padding:10px;border-radius:6px;resize:vertical;min-height:130px"></textarea>
      </label>

      <!-- 智能解析预览条目 -->
      <div id="csNodePreview" style="display:none;background:var(--surface-2);border:1px solid var(--line);border-radius:6px;padding:10px 12px;margin-bottom:12px;font-size:12px">
        <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:6px">
          <span style="font-weight:600;color:var(--text)">识别到的节点信息</span>
          <span id="csParsedProtoBadge" class="source-tag" style="background:#1f6feb;color:#fff;font-weight:600">SOCKS5</span>
        </div>
        <div style="display:grid;grid-template-columns:1fr 1fr;gap:6px;color:var(--dim);font-size:11px">
          <div>地址: <span id="csParsedHost" style="color:var(--text);font-family:ui-monospace,SFMono-Regular,Menlo,monospace">-</span></div>
          <div>端口: <span id="csParsedPort" style="color:var(--text);font-family:ui-monospace,SFMono-Regular,Menlo,monospace">-</span></div>
          <div>备注: <span id="csParsedRemark" style="color:var(--text)">-</span></div>
          <div>认证: <span id="csParsedAuth" style="color:var(--text)">无</span></div>
        </div>
      </div>

      <div id="csTestResult" style="min-height:20px;font-size:12px;margin-bottom:6px"></div>
    </div>
    <div class="foot">
      <button id="csTestBtn">测试连通性</button>
      <span class="spacer"></span>
      <button data-close="customExitModal">取消</button>
      <button class="primary" id="saveCustomExitBtn">添加并启用</button>
    </div>
  </div>
</div>

<!-- Modal 7: 订阅源管理 (支持在线 URL 订阅与批量节点/订阅文本导入) -->
<div class="modal" id="customSourceModal">
  <div class="sheet" style="max-width:620px">
    <div class="head">
      <h2>订阅源管理</h2>
      <span class="spacer"></span>
      <button class="icon" data-close="customSourceModal"><svg viewBox="0 0 24 24"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg></button>
    </div>
    <div class="body">
      <div style="background:var(--surface-2);border:1px solid var(--line);border-radius:6px;padding:12px;margin-bottom:16px">
        <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:10px">
          <div style="display:flex;gap:6px">
            <button type="button" class="tab-pill active" id="tabSrcUrlBtn" style="padding:4px 10px;font-size:12px">在线订阅源</button>
            <button type="button" class="tab-pill" id="tabSrcBatchBtn" style="padding:4px 10px;font-size:12px">批量导入 / 订阅解析</button>
          </div>
          <span style="font-size:11px;color:var(--dim)">导入后节点自动加入候选池</span>
        </div>

        <!-- 模式 1: 在线订阅链接 -->
        <div id="srcUrlView">
          <div style="display:grid;grid-template-columns:1fr 2fr auto;gap:8px">
            <input type="text" id="srcName" placeholder="源名称 (如 我的代理池)">
            <input type="text" id="srcURL" placeholder="订阅/API 链接 (http/https)">
            <button class="primary" id="addSourceBtn">添加源</button>
          </div>
        </div>

        <!-- 模式 2: 批量节点 / 订阅文本导入 -->
        <div id="srcBatchView" style="display:none">
          <div style="margin-bottom:8px">
            <input type="text" id="srcBatchName" placeholder="源名称 (如 悉尼节点导入 / WARP合集，可选)" style="width:100%">
          </div>
          <textarea id="srcBatchContent" rows="5" spellcheck="false" placeholder="直接粘贴批量节点内容：&#10;• 多行节点链接 (每行一个 wireguard://, socks5://, https:// 等)&#10;• Clash / Mihomo 配置文件 YAML 内容&#10;• sing-box outbound JSON 片段或配置&#10;• Base64 编码的订阅文本" style="width:100%;border:1px solid var(--line);background:var(--input-bg);color:var(--text);font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px;padding:8px;border-radius:6px;resize:vertical"></textarea>
          <div style="display:flex;justify-content:flex-end;margin-top:8px">
            <button class="primary" id="addBatchSourceBtn">批量解析并导入为源</button>
          </div>
        </div>
      </div>

      <div style="font-weight:600;font-size:13px;margin-bottom:8px">已启用的订阅源列表</div>
      <div id="sourcesContainer" style="display:flex;flex-direction:column;gap:8px;max-height:360px;overflow-y:auto"></div>
    </div>
    <div class="foot">
      <span class="spacer"></span>
      <button data-close="customSourceModal">关闭</button>
    </div>
  </div>
</div>

<!-- Modal 8: 系统运行日志查看 -->
<div class="modal" id="systemLogsModal">
  <div class="sheet" style="max-width:850px;width:95%">
    <div class="head">
      <h2>
        <svg viewBox="0 0 24 24" style="color:var(--accent)"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><line x1="16" y1="13" x2="8" y2="13"/><line x1="16" y1="17" x2="8" y2="17"/><polyline points="10 9 9 9 8 9"/></svg>
        系统与服务运行日志
      </h2>
      <span class="spacer"></span>
      <button class="icon" data-close="systemLogsModal"><svg viewBox="0 0 24 24"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg></button>
    </div>
    <div class="body" style="padding-top:10px">
      <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:10px;flex-wrap:wrap;gap:8px">
        <div style="display:flex;gap:6px" id="logSourceTabs">
          <button type="button" class="tab-pill active" data-src="sout">sout 服务日志</button>
          <button type="button" class="tab-pill" data-src="sing-box" id="coreLogTabBtn">sing-box 内核日志</button>
          <button type="button" class="tab-pill" data-src="tunnel" id="tunnelLogTabBtn">Cloudflare 隧道日志</button>
        </div>
        <div style="display:flex;align-items:center;gap:10px">
          <label style="display:inline-flex;align-items:center;gap:4px;font-size:12px;color:var(--dim);cursor:pointer;user-select:none">
            <input type="checkbox" id="logAutoScroll" checked style="cursor:pointer"> 自动滚底
          </label>
          <button type="button" id="copyLogsBtn" style="padding:4px 8px;font-size:12px">复制日志</button>
          <button type="button" class="primary" id="refreshLogsBtn" style="padding:4px 10px;font-size:12px">
            <svg viewBox="0 0 24 24"><path d="M21 12a9 9 0 1 1-3-6.7L21 8"/><path d="M21 3v5h-5"/></svg>
            刷新
          </button>
        </div>
      </div>
      <pre id="logContentBox" style="background:var(--code-bg);border:1px solid var(--line);border-radius:6px;padding:12px;color:var(--text);font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:11.5px;line-height:1.45;height:420px;overflow-y:auto;white-space:pre-wrap;word-break:break-all;margin:0">正在加载日志...</pre>
    </div>
    <div class="foot">
      <span style="font-size:12px;color:var(--dim)" id="logStatusText">显示最近 200 行日志</span>
      <span class="spacer"></span>
      <button data-close="systemLogsModal">关闭</button>
    </div>
  </div>
</div>

<div class="toast" id="toast"></div>

<script>/* QRCODE_JS */</script>
<script>
const $ = s => document.querySelector(s);
const ICON = {
  link:'<svg viewBox="0 0 24 24"><path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/></svg>',
  copy:'<svg viewBox="0 0 24 24"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>',
  plus:'<svg viewBox="0 0 24 24"><path d="M12 5v14"/><path d="M5 12h14"/></svg>',
  trash:'<svg viewBox="0 0 24 24"><path d="M3 6h18"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/></svg>',
  redo:'<svg viewBox="0 0 24 24"><path d="M21 12a9 9 0 1 1-3-6.7L21 8"/><path d="M21 3v5h-5"/></svg>',
  lock:'<svg viewBox="0 0 24 24"><rect x="3" y="11" width="18" height="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/></svg>',
  edit:'<svg viewBox="0 0 24 24"><path d="M17 3a2.85 2.83 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z"/><path d="m15 5 4 4"/></svg>'
};

async function api(path, opts){
  const r = await fetch(path.replace(/^\//, ''), opts);
  const d = await r.json().catch(()=>({}));
  if(!r.ok) throw new Error(d.error || ('HTTP '+r.status));
  return d;
}
function esc(s){ return String(s == null ? '' : s).replace(/[&<>"']/g, c =>
  ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c])); }

let toastTimer;
function toast(msg, bad){
  const el = $('#toast');
  el.textContent = msg;
  el.className = 'toast show' + (bad ? ' bad' : '');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.className = 'toast'; }, 2400);
}

async function copy(text, label){
  if(navigator.clipboard && window.isSecureContext){
    try{ await navigator.clipboard.writeText(text); toast(label || '已复制链接'); return; }
    catch(e){}
  }
  const ta = document.createElement('textarea');
  ta.value = text;
  ta.setAttribute('readonly', '');
  ta.style.cssText = 'position:fixed;top:0;left:0;width:1px;height:1px;opacity:0;padding:0;border:0';
  document.body.appendChild(ta);
  ta.focus();
  ta.select();
  let ok = false;
  try{ ok = document.execCommand('copy'); }catch(e){}
  ta.remove();
  toast(ok ? (label || '已复制链接') : '复制失败，请手动选中', !ok);
}

let modalLastFocus = null;
function openModal(id){
  const m = $('#' + id);
  if(!m) return;
  if(!m.classList.contains('open')) modalLastFocus = document.activeElement;
  m.classList.add('open');
}
function closeModal(id){
  const m = $('#' + id);
  if(!m) return;
  m.classList.remove('open');
  if(modalLastFocus && typeof modalLastFocus.focus === 'function' && !document.querySelector('.modal.open')){
    try{ modalLastFocus.focus(); }catch(e){}
    modalLastFocus = null;
  }
}
document.addEventListener('click', e => {
  const c = e.target.closest('[data-close]');
  if(c) closeModal(c.dataset.close);
});
// 仅当指针按下与抬起均位于 .sheet 外部时触发 light-dismiss，避免拖拽选字误关闭
let modalPressedOutside = null;
document.addEventListener('pointerdown', e => {
  const m = e.target.closest('.modal.open');
  if(!m || m.dataset.static === 'true'){ modalPressedOutside = null; return; }
  const sheet = m.querySelector('.sheet');
  if(sheet){
    const r = sheet.getBoundingClientRect();
    const outside = e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    modalPressedOutside = outside ? m : null;
  }
});
document.addEventListener('pointerup', e => {
  const m = modalPressedOutside;
  modalPressedOutside = null;
  if(!m || !m.classList.contains('open') || m.dataset.static === 'true') return;
  const sheet = m.querySelector('.sheet');
  if(sheet){
    const r = sheet.getBoundingClientRect();
    const outside = e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    if(outside) closeModal(m.id);
  }
});
document.addEventListener('keydown', e => {
  if(e.key !== 'Escape') return;
  const openModals = Array.from(document.querySelectorAll('.modal.open'));
  if(!openModals.length) return;
  const topModal = openModals[openModals.length - 1];
  if(topModal.dataset.static !== 'true') closeModal(topModal.id);
});

let viewData = {nodes:[], exits:[], public_ip:''};
let targetNodeID = 0;
let targetNodeName = '';
let selectedRegion = 'JP';
let regionList = [];
let curCred = null;

// ---- 渲染出口隧道池 ----
function renderExits(){
  const box = $('#exitsContainer');
  const exits = viewData.exits || [];
  if(!exits.length){
    box.innerHTML = '<div class="empty">出口隧道池中暂无运行的隧道，请点击右上角「+ 新建国家/地区出口」拉取</div>';
    return;
  }

  box.innerHTML = '<div class="exits-box">' + exits.map(e => {
    const label = e.exit_ip || (e.status === 'starting' ? '连接中…' : '—');
    const place = (e.country && e.country.toUpperCase() !== (e.region||'').toUpperCase())
      ? (e.region + ' ' + e.country) : (e.region || '—');
    const srcName = e.source_name || (e.kind === 'custom' ? '自定义' : 'VPN Gate');
    const kindBadge = e.kind === 'custom'
      ? '<span class="source-tag" style="background:#1f6feb;color:#fff" title="' + esc(srcName) + '">' + esc(srcName) + '</span>'
      : '<span class="source-tag" style="background:var(--ok-solid);color:#fff">VPN Gate</span>';

    // 真实远端出站协议徽标
    let protoBadge = '';
    const p = (e.protocol || (e.kind === 'custom' ? 'socks5' : 'openvpn')).toLowerCase();
    if(p === 'tuic'){
      protoBadge = '<span class="source-tag" style="background:#8a63d2;color:#fff;font-weight:600" title="出站协议: TUIC v5 QUIC 隧道">⚡ TUIC</span>';
    } else if(p === 'hysteria2' || p === 'hy2'){
      protoBadge = '<span class="source-tag" style="background:#ea4aaa;color:#fff;font-weight:600" title="出站协议: Hysteria 2 UDP 隧道">🚀 Hy2</span>';
    } else if(p === 'vless'){
      protoBadge = '<span class="source-tag" style="background:#00bcd4;color:#0d1117;font-weight:600" title="出站协议: VLESS">🛡️ VLESS</span>';
    } else if(p === 'vmess'){
      protoBadge = '<span class="source-tag" style="background:#ff9800;color:#0d1117;font-weight:600" title="出站协议: VMess">📦 VMess</span>';
    } else if(p === 'trojan'){
      protoBadge = '<span class="source-tag" style="background:#f85149;color:#fff;font-weight:600" title="出站协议: Trojan">🔒 Trojan</span>';
    } else if(p === 'shadowsocks' || p === 'ss'){
      protoBadge = '<span class="source-tag" style="background:#6e7681;color:#fff;font-weight:600" title="出站协议: Shadowsocks">👥 SS</span>';
    } else if(p === 'wireguard'){
      protoBadge = '<span class="source-tag" style="background:#0969da;color:#fff;font-weight:600" title="公网出站协议: WireGuard UDP 隧道">⚡ WireGuard</span>';
    } else if(p === 'https'){
      protoBadge = '<span class="source-tag" style="background:#2ea043;color:#fff;font-weight:600" title="公网出站协议: HTTPS CONNECT 安全代理">🔒 HTTPS</span>';
    } else if(p === 'http'){
      protoBadge = '<span class="source-tag" style="background:#d29922;color:#0d1117;font-weight:600" title="公网出站协议: HTTP 代理">🌐 HTTP</span>';
    } else if(p === 'openvpn'){
      protoBadge = '<span class="source-tag" style="background:#8957e5;color:#fff;font-weight:600" title="公网出站协议: OpenVPN 隧道">🛡️ OpenVPN</span>';
    } else {
      protoBadge = '<span class="source-tag" style="background:#388bfd;color:#fff;font-weight:600" title="公网出站协议: SOCKS5 代理">🧦 SOCKS5</span>';
    }

    const poolBadge = e.ip_type === 'datacenter'
      ? '<span class="pool-tag datacenter">🏢 机房</span>'
      : '<span class="pool-tag residential">🏠 家宽</span>';
    const pingBadge = e.ping > 0 ? ('<span class="metric-tag ping" title="延迟">' + e.ping + ' ms</span>') : '';
    const speedBadge = e.speed_mbps > 0 ? ('<span class="metric-tag speed" title="带宽">' + e.speed_mbps.toFixed(0) + ' Mbps</span>') : '';
    const chainTitle = e.is_chain_upstream
      ? '已设为全局前置链式出站（点击取消）'
      : '将该出站设为全局前置链式出站';
    const chainBtn = '<button class="icon chain-btn' + (e.is_chain_upstream ? ' active' : '') + '" data-chain="' + e.slot + '" title="' + chainTitle + '">' + ICON.link + '</button>';
    const swapBtn = '<button class="icon" data-swap="' + e.slot + '" title="换一个同地区/同源节点">' + ICON.redo + '</button>';
    const hostClean = (e.host || '').replace(/^(custom-|cs-)/, '');
    const fullMeta = place + (e.isp ? ' (' + e.isp + ')' : '') + ' · ' + (e.host || '');
    return '<div class="exit-row">'
      + '<span class="dot ' + e.status + '" title="' + e.status + '"></span>'
      + '<span class="exit-ip">' + esc(label) + '</span>'
      + '<div style="display:flex;gap:4px;align-items:center;flex-shrink:0">' + kindBadge + protoBadge + poolBadge + '</div>'
      + '<div class="exit-meta">'
      +   '<span class="exit-place-text" title="' + esc(fullMeta) + '">' + esc(place) + ' · ' + esc(hostClean) + '</span>'
      +   pingBadge
      +   speedBadge
      +   '<button class="chip-btn" data-cred="' + e.slot + '" title="VPS 本地 127.0.0.1 的 SOCKS5 内部桥接端口 :' + e.port + ' (用于对接 s-ui/sing-box 分流)。点击查看/修改认证凭据">' + ICON.lock + ' 内部桥接 :' + e.port + '</button>'
      + '</div>'
      + '<div class="branch-acts">'
      +   chainBtn
      +   swapBtn
      +   '<button class="icon danger" data-stop="' + e.slot + '" title="停止此出口">' + ICON.trash + '</button>'
      + '</div>'
      + '</div>';
  }).join('') + '</div>';
}

// ---- 判断节点是否处于已开启状态（基础直连或任意出口分流分支开启）----
function isNodeEnabled(n){
  if(!n) return false;
  const branches = n.branches || [];
  if(branches.length > 0){
    return branches.some(b => b.enabled !== false);
  }
  return !!n.enabled;
}

// ---- 渲染节点列表 ----
function renderNodes(){
  const box = $('#nodesContainer');
  const rawNodes = viewData.nodes || [];
  const nodes = rawNodes
    .filter(n => (n.protocol || '').toUpperCase() !== 'CLOUDFLARED' && n.name !== 'cf-tunnel-in' && !n.name.startsWith('cf-tunnel'))
    .map((n, idx) => ({ n, idx, enabled: isNodeEnabled(n) }))
    .sort((a, b) => (b.enabled ? 1 : 0) - (a.enabled ? 1 : 0) || a.idx - b.idx)
    .map(item => item.n);
  if(!nodes.length){
    const bName = (viewData && viewData.backend === 'sing-box') ? 'sing-box 内核' : 's-ui 面板';
    box.innerHTML = '<div class="empty">' + bName + '中暂无入站节点，请先创建基础入站后刷新</div>';
    return;
  }

  box.innerHTML = nodes.map(n => {
    const branches = n.branches || [];
    const canDelete = !!(n.deletable || n.is_cdn_tls);
    const extraBranchCount = branches.filter(b => !b.is_base).length;
    const portLabel = n.port > 0
      ? ('默认端口 :' + n.port)
      : (n.display_port > 0 ? ('动态回环 :' + n.display_port) : '动态端口');
    return '<div class="node-card">'
      + '<div class="node-header">'
      +   '<div class="node-title">'
      +     '<span class="proto-tag ' + esc(n.protocol) + '">' + esc(n.protocol) + '</span>'
      +     '<h3>' + esc(n.name) + '</h3>'
      +     '<span class="base-port">' + portLabel + '</span>'
      +   '</div>'
      +   '<div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;justify-content:flex-end">'
      +     '<button class="primary" data-add-node="' + n.base_id + '" data-node-name="' + esc(n.name) + '" style="box-shadow:0 2px 6px var(--accent-glow)">'
      +       ICON.plus + ' 添加出口分流'
      +     '</button>'
      +     '<button data-edit-node="' + n.base_id + '" data-node-name="' + esc(n.name) + '" title="修改节点配置">'
      +       ICON.edit + ' 修改节点'
      +     '</button>'
      +     (canDelete
              ? '<button class="tn-danger-btn" data-delete-cdn-node="' + n.base_id + '" data-node-name="' + esc(n.name) + '" data-branch-count="' + extraBranchCount + '" title="删除此 vless-cdn-tls 节点">'
                + ICON.trash + ' 删除节点'
                + '</button>'
              : '')
      +   '</div>'
      + '</div>'
      + '<div class="branch-table">'
      +   branches.map(b => {
            const isEn = b.enabled !== false;
            const hasLink = isEn && b.links && b.links.length;
            const firstLink = hasLink ? b.links[0] : '';
            const bDispPort = b.port > 0 ? b.port : (b.display_port || 0);
            const bPortText = bDispPort > 0 ? (':' + bDispPort) : '动态';
            return '<div class="branch-row' + (isEn ? '' : ' disabled') + '">'
              + '<div class="branch-info">'
              +   '<span class="dot ' + (isEn ? 'up' : '') + '" title="' + (isEn ? '已就绪' : '已停用') + '"></span>'
              +   '<span class="branch-name">' + esc(b.bound_label) + '</span>'
              +   '<span class="branch-tag">' + esc(b.tag) + '</span>'
              +   '<span class="branch-port">' + bPortText + '</span>'
              + '</div>'
              + '<div class="branch-acts">'
              +   '<label class="toggle-switch" title="' + (isEn ? '已启用 - 点击停用此节点链接生成' : '已停用 - 点击启用此节点链接生成') + '">'
              +     '<input type="checkbox" class="branch-toggle" data-tag="' + esc(b.tag) + '" data-port="' + b.port + '"' + (isEn ? ' checked' : '') + '>'
              +     '<span class="toggle-slider"></span>'
              +   '</label>'
              +   (hasLink ? '<button class="chip-btn" data-copy="' + esc(firstLink) + '">' + ICON.copy + ' 复制链接</button>' : '')
              +   (!b.is_base ? '<button class="icon danger" data-delone="' + b.id + '" data-name="' + esc(b.tag) + '" title="删除此出口分流">' + ICON.trash + '</button>' : '<span style="font-size:11px;color:var(--dim);margin-right:6px">基础直连</span>')
            + '</div>'
            + '</div>';
          }).join('')
      + '</div>'
      + '</div>';
  }).join('');
}

async function poll(){
  try{
    viewData = await api('/api/exits');
    const backend = (viewData.backend || 's-ui').toLowerCase();
    const bBadge = $('#backendBadge');
    if(bBadge){
      if(backend === 'sing-box'){
        bBadge.textContent = 'sing-box 已就绪';
        bBadge.style.background = 'var(--ok)';
      } else {
        bBadge.textContent = 's-ui 已连接';
        bBadge.style.background = 'var(--ok)';
      }
    }
    const nTitle = $('#nodesTitle');
    if(nTitle){
      nTitle.textContent = (backend === 'sing-box' ? 'sing-box' : 's-ui') + ' 节点与分流管理';
    }
    const nDesc = $('#nodesDesc');
    if(nDesc){
      nDesc.textContent = (backend === 'sing-box')
        ? '直接接管本机 sing-box 原生内核节点，点击每个节点的「+」从上方隧道池中选择出口绑定'
        : '直接读取 s-ui 面板中的已有节点，点击每个节点的「+」从上方隧道池中选择出口绑定';
    }
    // 引擎日志标签随后端切换：sing-box 模式看内核日志，s-ui 模式看 s-ui 日志
    const coreTab = $('#coreLogTabBtn');
    if(coreTab){
      coreTab.textContent = (backend === 'sing-box') ? 'sing-box 内核日志' : 's-ui 日志';
      coreTab.dataset.src = (backend === 'sing-box') ? 'sing-box' : 'sui';
    }
    renderExits();
    renderNodes();
  }catch(e){}
}

let editNodeTargetID = 0;
let editNodeIsCdnTls = false;
let editNodeRuntimePort = 0;
let editNodeIsDynamicLoopback = false;

function applyDynamicLoopbackUI(enabled, runtimePort){
  const isDyn = !!enabled;
  editNodeIsDynamicLoopback = isDyn;
  const fixedGrid = $('#nodeFixedListenGrid');
  const dynCard = $('#nodeDynamicLoopbackCard');
  if(fixedGrid) fixedGrid.style.display = isDyn ? 'none' : 'grid';
  if(dynCard) dynCard.style.display = isDyn ? 'block' : 'none';
  const rp = (typeof runtimePort === 'number' && runtimePort > 0) ? runtimePort : editNodeRuntimePort;
  const rpText = $('#nodeDynamicRuntimePortText');
  if(rpText){
    rpText.textContent = rp > 0 ? ('（当前动态端口 :' + rp + '）') : '（内核自动分配）';
  }
  if(isDyn){
    setListenAddr('127.0.0.1');
  }
}

function setListenAddr(val){
  const realVal = (val === '127.0.0.1') ? '127.0.0.1' : '::';
  $('#nodeListenAddr').value = realVal;
  $('#nodeListenAddrDisplay').textContent = realVal;
  document.querySelectorAll('.listen-opt-item').forEach(el => {
    el.classList.toggle('selected', el.dataset.val === realVal);
  });
  $('#nodeListenAddrMenu').style.display = 'none';
  $('#nodeListenAddrArrow').style.transform = 'rotate(0deg)';
}

$('#nodeListenAddrBox').onclick = e => {
  const opt = e.target.closest('.listen-opt-item');
  if(opt){
    setListenAddr(opt.dataset.val);
    return;
  }
  const menu = $('#nodeListenAddrMenu');
  const arrow = $('#nodeListenAddrArrow');
  const open = menu.style.display === 'block';
  menu.style.display = open ? 'none' : 'block';
  arrow.style.transform = open ? 'rotate(0deg)' : 'rotate(180deg)';
};

document.addEventListener('click', e => {
  if(!e.target.closest('#nodeListenAddrBox')){
    const m = $('#nodeListenAddrMenu');
    if(m) m.style.display = 'none';
    const a = $('#nodeListenAddrArrow');
    if(a) a.style.transform = 'rotate(0deg)';
  }
});

// ---- 事件绑定 ----
document.addEventListener('click', async e => {
  // 点击节点的「修改节点」
  const editBtn = e.target.closest('[data-edit-node]');
  if(editBtn){
    const id = Number(editBtn.dataset.editNode);
    const name = editBtn.dataset.nodeName || '';
    editNodeTargetID = id;
    editNodeIsCdnTls = false;
    editNodeRuntimePort = 0;
    $('#editNodeTitle').textContent = '修改节点 - ' + name;
    $('#nodeClientAddrsText').value = '';
    $('#clientTlsToggle').checked = false;
    $('#clientTlsToggle').disabled = false;
    $('#clientTlsLabel').style.cursor = 'pointer';
    $('#clientTlsText').textContent = '启用客户端 TLS（适用于隧道代理节点，开启后需填入隧道域名）';
    $('#clientTlsBadge').textContent = 'TLS';
    $('#clientTlsBadge').style.color = 'var(--dim)';
    $('#clientTlsServerHint').style.display = 'none';
    $('#clientTlsBox').style.display = 'none';
    $('#clientSniInput').value = '';
    $('#serverCertSniBox').style.display = 'none';
    $('#serverCertSniInput').value = '';
    setListenAddr('::');
    applyDynamicLoopbackUI(false, 0);
    openModal('editNodeModal');

    try {
      const detail = await api('/api/node/detail?id=' + id);
      if(detail){
        setListenAddr(detail.listen);
        $('#nodeListenPort').value = detail.listen_port || '';
        editNodeRuntimePort = detail.runtime_port || 0;
        const isDynLoopback = !!(detail.dynamic_loopback || (detail.listen === '127.0.0.1' && !detail.listen_port));
        applyDynamicLoopbackUI(isDynLoopback, editNodeRuntimePort);
        
        const protoUpper = (detail.protocol || '').toUpperCase();
        const tagLower = (detail.name || '').toLowerCase();
        const isCdnTls = (typeof detail.is_cdn_tls === 'boolean')
          ? detail.is_cdn_tls
          : (tagLower.includes('cdn') && !!detail.server_has_tls);
        const isReality = (typeof detail.is_reality === 'boolean')
          ? detail.is_reality
          : (tagLower.includes('reality') && !tagLower.includes('cdn'));
        const isServerCertNode = !!(detail.is_tuic_hy2 || isCdnTls || (!isReality && detail.server_has_tls && protoUpper !== 'VLESS'));
        editNodeIsCdnTls = isCdnTls;

        if (isServerCertNode) {
          // 服务端证书托管 (TUIC / Hysteria2 / vless-cdn-tls 等挂载证书的节点) -> 显示证书换绑卡片
          $('#normalClientTlsCard').style.display = 'none';
          $('#serverCertCard').style.display = 'block';

          const certSelect = $('#editNodeCertSelect');
          certSelect.innerHTML = '';

          const certs = detail.available_certs || [];
          const hasDetailCertFile = !!(detail.cert_file && detail.cert_file.trim());
          let curCertMatched = false;

          certs.forEach(c => {
            const isSelf = c.type === 'self_signed';
            const opt = document.createElement('option');
            const cCertPath = c.cert_file || c.cert_path || '';
            const cKeyPath = c.key_file || c.key_path || '';
            const cVal = JSON.stringify({
              domain: c.domain,
              cert_file: cCertPath,
              key_file: cKeyPath,
              cert_type: c.type
            });
            opt.value = cVal;
            const typeLabel = isSelf ? '自签证书' : "Let's Encrypt / CF";
            const daysLabel = c.days_left ? (' · 剩 ' + c.days_left + ' 天') : '';
            opt.textContent = typeLabel + ': ' + c.domain + daysLabel;

            const matchByFile = hasDetailCertFile && cCertPath && cCertPath === detail.cert_file;
            const matchByDomain = !hasDetailCertFile && detail.cert_domain && (c.domain === detail.cert_domain || (detail.sni && c.domain === detail.sni));
            if (!curCertMatched && (matchByFile || matchByDomain)) {
              opt.selected = true;
              curCertMatched = true;
            }
            certSelect.appendChild(opt);
          });

          if (!curCertMatched && (detail.cert_domain || detail.cert_file)) {
            const opt = document.createElement('option');
            const curLabelDomain = detail.cert_domain || detail.sni || detail.cert_file;
            opt.value = JSON.stringify({
              domain: detail.cert_domain || detail.sni || '',
              cert_file: detail.cert_file || '',
              key_file: detail.key_file || '',
              cert_type: detail.cert_type || 'self_signed'
            });
            const curTypeSuffix = detail.cert_type === 'self_signed' ? ' (自签)' : (detail.cert_type === 'custom' ? ' (自定义)' : '');
            opt.textContent = '当前正在使用: ' + curLabelDomain + curTypeSuffix;
            opt.selected = true;
            certSelect.insertBefore(opt, certSelect.firstChild);
          } else if (certs.length === 0 && !detail.cert_domain && !detail.cert_file) {
            const opt = document.createElement('option');
            opt.value = '';
            opt.textContent = '暂无可用的 TLS 证书 (请先在证书面板申请)';
            opt.disabled = true;
            opt.selected = true;
            certSelect.appendChild(opt);
          }

          if (isCdnTls) {
            $('#clientTlsToggle').checked = true;
            $('#serverCertSniBox').style.display = 'block';
            $('#serverCertSniInput').value = (detail.sni || (detail.cert_domain || '').replace(/^\*\./, '')).trim();
            $('#serverCertPairHint').textContent = '💡 切换证书后将更新该 CDN 节点的服务端 TLS 证书；上方“连接”栏可填写 Cloudflare 优选 IP/域名。';
          } else {
            $('#serverCertSniBox').style.display = 'none';
            $('#serverCertSniInput').value = '';
            $('#serverCertPairHint').textContent = '💡 切换证书后仅更新当前节点的服务端 TLS 证书与客户端配置';
          }

          function updateBadge() {
            try {
              if (!certSelect.value) {
                $('#serverCertTypeBadge').textContent = '未绑定';
                $('#serverCertTypeBadge').style.color = 'var(--dim)';
                return;
              }
              const obj = JSON.parse(certSelect.value);
              if (obj.cert_type === 'self_signed') {
                $('#serverCertTypeBadge').textContent = '自签 ECC';
                $('#serverCertTypeBadge').style.color = 'var(--dim)';
              } else if (obj.cert_type === 'custom') {
                $('#serverCertTypeBadge').textContent = '自定义证书';
                $('#serverCertTypeBadge').style.color = 'var(--accent)';
              } else {
                $('#serverCertTypeBadge').textContent = 'CF 自动续期';
                $('#serverCertTypeBadge').style.color = 'var(--ok)';
              }
            } catch(e) {}
          }
          certSelect.onchange = () => {
            updateBadge();
            if (editNodeIsCdnTls && !$('#serverCertSniInput').value.trim()) {
              try {
                const obj = JSON.parse(certSelect.value || '{}');
                if (obj.domain) {
                  $('#serverCertSniInput').value = obj.domain.replace(/^\*\./, '');
                }
              } catch(e) {}
            }
          };
          updateBadge();

        } else {
          $('#serverCertCard').style.display = 'none';
          $('#normalClientTlsCard').style.display = 'block';

          if (isReality) {
            $('#clientTlsToggle').checked = true;
            $('#clientTlsToggle').disabled = true;
            $('#clientTlsLabel').style.cursor = 'not-allowed';
            $('#clientTlsText').textContent = '客户端 TLS（Reality 伪装握手）';
            $('#clientTlsBadge').textContent = 'Reality 免证书';
            $('#clientTlsBadge').style.color = 'var(--accent)';
            $('#clientTlsServerHint').style.display = 'block';
            $('#clientTlsServerHint').textContent = '🔒 服务端已启用 Reality 伪装（' + (detail.sni || 'apple.com') + '），客户端自动继承免证书安全握手';
            $('#clientTlsBox').style.display = 'none';
          } else if (detail.server_has_tls) {
            $('#clientTlsToggle').checked = true;
            $('#clientTlsToggle').disabled = true;
            $('#clientTlsLabel').style.cursor = 'not-allowed';
            $('#clientTlsText').textContent = '客户端 TLS（服务端已启用 TLS）';
            $('#clientTlsBadge').textContent = '服务端 TLS';
            $('#clientTlsBadge').style.color = 'var(--accent)';
            $('#clientTlsServerHint').style.display = 'block';
            $('#clientTlsServerHint').textContent = '🔒 服务端已配置 TLS 证书模板，客户端自动继承加密连接（无需手动设置）';
            $('#clientTlsBox').style.display = 'none';
          } else {
            $('#clientTlsToggle').disabled = false;
            $('#clientTlsLabel').style.cursor = 'pointer';
            $('#clientTlsText').textContent = '启用客户端 TLS（适用于隧道代理节点，开启后需填入隧道域名）';
            $('#clientTlsBadge').textContent = 'TLS';
            $('#clientTlsBadge').style.color = 'var(--dim)';
            $('#clientTlsServerHint').style.display = 'none';
            
            const isTls = !!detail.tls_enabled;
            $('#clientTlsToggle').checked = isTls;
            $('#clientTlsBox').style.display = isTls ? 'block' : 'none';
            $('#clientSniInput').value = detail.sni || '';
          }
        }

        if(detail.addrs && detail.addrs.length){
          const lines = detail.addrs.map(a => {
            let s = (a.server || '').trim();
            if(s.startsWith('[') && s.endsWith(']')){
              s = s.slice(1, -1).trim();
            }
            if(a.server_port){
              const portSuffix = ':' + a.server_port;
              while(s.endsWith(portSuffix) && s.includes(':')){
                s = s.slice(0, -portSuffix.length).trim();
              }
            }
            if(s.includes(':')){
              s = '[' + s + ']';
            }
            if(a.server_port) {
              s += ':' + a.server_port;
            }
            if(a.remark) s += '#' + a.remark;
            return s;
          }).filter(Boolean);
          $('#nodeClientAddrsText').value = lines.join('\n');
        } else {
          $('#nodeClientAddrsText').value = '';
        }

        // 双向联动保障：若未锁定服务端证书且当前未勾选 TLS，但地址含 443/8443，自动联动开启并填入 SNI
        if(!detail.server_has_tls && !$('#clientTlsToggle').checked){
          const val = $('#nodeClientAddrsText').value;
          if(val.includes(':443') || val.includes(':8443')){
            $('#clientTlsToggle').checked = true;
            $('#clientTlsBox').style.display = 'block';
            if(!$('#clientSniInput').value.trim()){
              const match = val.match(/([a-zA-Z0-9][-a-zA-Z0-9]*(\.[a-zA-Z0-9][-a-zA-Z0-9]*)+)/);
              if(match && match[0]) $('#clientSniInput').value = match[0];
            }
          }
        }
      }
    } catch(err) {
      toast(err.message, true);
    }
  }

  // 点击节点的「+ 添加出口分流」-> 仅从已有出站中选择
  const addBtn = e.target.closest('[data-add-node]');
  if(addBtn){
    targetNodeID = Number(addBtn.dataset.addNode);
    targetNodeName = addBtn.dataset.nodeName;
    $('#ceTitle').textContent = '为「' + targetNodeName + '」选择分流出口';

    const upExits = (viewData.exits || []).filter(x => x.status === 'up');
    const sel = $('#existExitSelect');
    if(!upExits.length){
      $('#hasExitsBox').style.display = 'none';
      $('#noExitsBox').style.display = 'block';
      $('#confirmChooseExitBtn').disabled = true;
    } else {
      $('#hasExitsBox').style.display = 'block';
      $('#noExitsBox').style.display = 'none';
      $('#confirmChooseExitBtn').disabled = false;
      sel.innerHTML = upExits.map(x => {
        let src = x.source_name || '';
        const hostLower = (x.host || '').toLowerCase();
        const countryLower = (x.country || '').toLowerCase();
        const regLower = (x.region || '').toLowerCase();
        const rmkLower = (x.remark || '').toLowerCase();

        if(!src || src === '自定义订阅' || src === '自定义'){
          if(hostLower.includes('cloudflareclient.com') || hostLower.includes('warp') || countryLower.includes('warp') || regLower.includes('warp')){
            src = 'WARP';
          } else if(hostLower.includes('windscribe') || hostLower.includes('totallyacdn.com') || rmkLower.includes('windscribe')){
            src = 'Windscribe';
          } else if(hostLower.includes('proton') || rmkLower.includes('proton')){
            src = 'Proton';
          } else if(hostLower.includes('opera') || rmkLower.includes('opera')){
            src = 'Opera';
          } else if(x.kind === 'vpngate'){
            src = 'VPN Gate';
          } else {
            src = x.kind === 'custom' ? '自定义' : 'VPN Gate';
          }
        }

        // 解析地址 (如 local, Hongkong, Japan 等)
        let addr = '';
        if(src.toUpperCase() === 'WARP' || countryLower.includes('warp') || regLower === 'cf' || regLower === 'all'){
          addr = 'local';
        } else {
          const rawLoc = x.country || x.region || '';
          const locLower = rawLoc.toLowerCase();
          if(locLower.includes('香港') || locLower.includes('hk') || locLower.includes('hongkong') || locLower.includes('hong kong')){
            addr = 'Hongkong';
          } else if(locLower.includes('日本') || locLower.includes('jp') || locLower.includes('japan')){
            addr = 'Japan';
          } else if(locLower.includes('美国') || locLower.includes('us') || locLower.includes('united states')){
            addr = 'US';
          } else if(locLower.includes('新加坡') || locLower.includes('sg') || locLower.includes('singapore')){
            addr = 'Singapore';
          } else if(locLower.includes('英国') || locLower.includes('gb') || locLower.includes('uk') || locLower.includes('united kingdom')){
            addr = 'UK';
          } else if(locLower.includes('德国') || locLower.includes('de') || locLower.includes('germany')){
            addr = 'Germany';
          } else if(locLower.includes('荷兰') || locLower.includes('nl') || locLower.includes('netherlands')){
            addr = 'Netherlands';
          } else if(locLower.includes('加拿大') || locLower.includes('ca') || locLower.includes('canada')){
            addr = 'Canada';
          } else if(locLower.includes('韩国') || locLower.includes('kr') || locLower.includes('korea')){
            addr = 'Korea';
          } else if(locLower.includes('台湾') || locLower.includes('tw') || locLower.includes('taiwan')){
            addr = 'Taiwan';
          } else if(locLower.includes('法国') || locLower.includes('fr') || locLower.includes('france')){
            addr = 'France';
          } else if(locLower.includes('澳大利亚') || locLower.includes('au') || locLower.includes('australia')){
            addr = 'Australia';
          } else {
            addr = rawLoc.replace(/^SRC:[^:]+:/i, '').replace(/[\(\)\[\]]/g, '').trim() || 'local';
          }
        }

        const label = src + '[' + addr + '] (' + (x.exit_ip || x.host) + ' · 内部端口:' + x.port + ')';
        return '<option value="' + esc(x.host) + '">' + esc(label) + '</option>';
      }).join('');
    }
    openModal('chooseExitModal');
  }

  // 复制链接
  const cp = e.target.closest('[data-copy]');
  if(cp) copy(cp.dataset.copy);
});

// 分支启用/停用开关
document.addEventListener('change', async e => {
  const toggle = e.target.closest('.branch-toggle');
  if(toggle){
    const tag = toggle.dataset.tag;
    const port = parseInt(toggle.dataset.port, 10);
    const enabled = toggle.checked;
    toggle.disabled = true;
    try {
      await api('/api/branch/toggle', {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({ tag, port, enabled })
      });
      (viewData.nodes || []).forEach(n => {
        let anyEnabled = false;
        (n.branches || []).forEach(b => {
          if(b.tag === tag && b.port === port){
            b.enabled = enabled;
          }
          if(b.enabled !== false) anyEnabled = true;
        });
        n.enabled = anyEnabled;
      });
      renderNodes();
      toast(enabled ? '已启用该节点链接' : '已停用该节点链接');
      poll();
    } catch(err) {
      toast(err.message, true);
      toggle.checked = !enabled;
      toggle.disabled = false;
    }
  }
});

document.addEventListener('click', async e => {

  // 删除分流节点
  const del = e.target.closest('[data-delone]');
  if(del){
    if(!confirm('删除分流节点「' + del.dataset.name + '」？')) return;
    del.disabled = true;
    try{
      await api('/api/xui/delete?ids=' + del.dataset.delone, {method:'POST'});
      toast('已删除');
      poll();
    }catch(err){ toast(err.message, true); }
  }

  // 删除 vless-cdn-tls 节点卡片
  const delCdnNode = e.target.closest('[data-delete-cdn-node]');
  if(delCdnNode){
    const id = Number(delCdnNode.dataset.deleteCdnNode);
    const name = delCdnNode.dataset.nodeName || ('#' + id);
    const branchCount = parseInt(delCdnNode.dataset.branchCount || '0', 10) || 0;
    const confirmMsg = branchCount > 0
      ? '确定删除 vless-cdn-tls 节点「' + name + '」？\n该节点下的 ' + branchCount + ' 个出口分流分支及相关路由也将一并删除且无法恢复。'
      : '确定删除 vless-cdn-tls 节点「' + name + '」？删除后无法恢复。';
    if(!confirm(confirmMsg)) return;
    delCdnNode.disabled = true;
    try{
      const res = await api('/api/node/delete', {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({ id })
      });
      toast((res && res.message) || ('已删除节点「' + name + '」'));
      await poll();
    }catch(err){
      toast('删除失败: ' + err.message, true);
      delCdnNode.disabled = false;
    }
  }

  // 切换全局前置链式出站
  const chain = e.target.closest('[data-chain]');
  if(chain){
    chain.disabled = true;
    try{
      const res = await api('/api/exit/chain_toggle?slot=' + chain.dataset.chain, {method:'POST'});
      toast(res.active ? '已设为全局前置链式出站' : '已取消前置链式出站');
      poll();
    }catch(err){ toast(err.message, true); }
    finally{ chain.disabled = false; }
  }

  // 停止出口
  const stop = e.target.closest('[data-stop]');
  if(stop){
    stop.disabled = true;
    try{ await api('/api/stop?slot=' + stop.dataset.stop, {method:'POST'}); toast('已停止出口'); poll(); }
    catch(err){ toast(err.message, true); }
  }

  // 换出口节点
  const swap = e.target.closest('[data-swap]');
  if(swap){
    swap.disabled = true;
    try{ await api('/api/swap?slot=' + swap.dataset.swap, {method:'POST'}); toast('正在换节点'); poll(); }
    catch(err){ toast(err.message, true); }
  }

  // 查看 SOCKS5 凭据
  const cred = e.target.closest('[data-cred]');
  if(cred){
    const slot = Number(cred.dataset.cred);
    const ex = (viewData.exits || []).find(x => x.slot === slot);
    if(ex){
      curCred = ex;
      const host = viewData.public_ip || location.hostname;
      const u = ex.socks_user ? (ex.socks_user + ':' + ex.socks_pass + '@') : '';
      const url = 'socks5://' + u + host + ':' + ex.port;
      $('#credURL').textContent = url;
      $('#crUser').value = ex.socks_user || '';
      $('#crPass').value = ex.socks_pass || '';
      $('#crPort').value = ex.port || '';
      openModal('credModal');
    }
  }

  // 地区选择
  const rg = e.target.closest('[data-rgcode]');
  if(rg){
    selectedRegion = rg.dataset.rgcode;
    renderRegionList();
  }
});

// 确认从已有出口添加分流
$('#confirmChooseExitBtn').onclick = async e => {
  const host = $('#existExitSelect').value;
  if(!host){ toast('请选择一个出口', true); return; }
  e.target.disabled = true;
  try{
    await api('/api/node/add_branch?template_id=' + targetNodeID + '&host=' + encodeURIComponent(host), {method:'POST'});
    toast('已成功为「' + targetNodeName + '」添加分流出口');
    closeModal('chooseExitModal');
    poll();
  }catch(err){ toast(err.message, true); }
  e.target.disabled = false;
};

// 保存修改节点配置
$('#saveEditNodeBtn').onclick = async () => {
  if(!editNodeTargetID) return;
  const rawText = $('#nodeClientAddrsText').value.trim();
  const isDynamicLoopback = !!editNodeIsDynamicLoopback;
  const listenAddr = isDynamicLoopback ? '127.0.0.1' : $('#nodeListenAddr').value;
  const listenPortStr = $('#nodeListenPort').value.trim();

  let listenPort = 0;
  if(!isDynamicLoopback){
    listenPort = parseInt(listenPortStr, 10);
    if(!listenPort || listenPort < 1 || listenPort > 65535){
      toast('请输入有效的新服务端监听端口 (1-65535)', true);
      return;
    }
  }

  const defaultClientPort = isDynamicLoopback
    ? ($('#clientTlsToggle').checked ? 443 : 80)
    : listenPort;

  const rawLines = rawText ? rawText.split('\n').map(l => l.trim()).filter(Boolean) : [];
  const parsedAddrs = [];

  for(let i = 0; i < rawLines.length; i++){
    const line = rawLines[i];
    let remark = '';
    let hostPort = line;
    const hashIdx = line.indexOf('#');
    if(hashIdx !== -1){
      hostPort = line.substring(0, hashIdx).trim();
      remark = line.substring(hashIdx + 1).trim();
    }

    let server = hostPort;
    let port = defaultClientPort;

    if(hostPort.startsWith('[') && hostPort.includes(']')){
      const endBracket = hostPort.indexOf(']');
      server = hostPort.substring(1, endBracket).trim();
      const colon = hostPort.indexOf(':', endBracket);
      if(colon !== -1){
        const pStr = hostPort.substring(colon + 1).trim();
        const p = parseInt(pStr, 10);
        if(!isNaN(p) && p > 0 && p <= 65535) port = p;
      }
    } else if(hostPort.includes(':') && hostPort.split(':').length > 2){
      let clean = hostPort;
      if(defaultClientPort > 0){
        const portSuffix = ':' + defaultClientPort;
        while(clean.endsWith(portSuffix) && clean.split(':').length > 2){
          clean = clean.slice(0, -portSuffix.length).trim();
        }
      }
      server = clean;
      port = defaultClientPort;
    } else {
      const colonIdx = hostPort.lastIndexOf(':');
      if(colonIdx !== -1 && colonIdx === hostPort.indexOf(':')){
        const pStr = hostPort.substring(colonIdx + 1).trim();
        const p = parseInt(pStr, 10);
        if(!isNaN(p) && p > 0 && p <= 65535){
          server = hostPort.substring(0, colonIdx).trim();
          port = p;
        }
      }
    }

    if(server.startsWith('[') && server.endsWith(']')){
      server = server.slice(1, -1).trim();
    }

    if(!server){
      toast('第 ' + (i + 1) + ' 行地址为空', true);
      return;
    }
    parsedAddrs.push({ server, server_port: port, remark });
  }

  let tlsEnabled = $('#clientTlsToggle').checked;
  let sni = $('#clientSniInput').value.trim();
  let certDomain = '';
  let certFile = '';
  let keyFile = '';
  let certType = '';

  if ($('#serverCertCard').style.display !== 'none') {
    const selVal = $('#editNodeCertSelect').value;
    if (selVal && selVal !== '__new_self_cert__') {
      try {
        const cObj = JSON.parse(selVal);
        certDomain = cObj.domain || '';
        certFile = cObj.cert_file || '';
        keyFile = cObj.key_file || '';
        certType = cObj.cert_type || '';
      } catch(e) {}
    }
    if (editNodeIsCdnTls) {
      tlsEnabled = true;
      const inputSni = $('#serverCertSniInput').value.trim();
      if (inputSni && (inputSni.includes('*') || /\s/.test(inputSni))) {
        toast('请填写具体 CDN 子域名（如 cdn.example.com），不能包含通配符 *', true);
        return;
      }
      sni = inputSni || certDomain.replace(/^\*\./, '').trim();
      if (sni && (sni.includes('*') || /\s/.test(sni))) {
        toast('请填写具体 CDN 子域名（如 cdn.example.com），不能包含通配符 *', true);
        return;
      }
    } else if (certDomain && !sni) {
      sni = certDomain;
    }
  }

  const btn = $('#saveEditNodeBtn');
  btn.disabled = true;
  btn.textContent = '保存中…';

  try {
    await api('/api/node/update', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({
        id: editNodeTargetID,
        listen: listenAddr,
        listen_port: listenPort,
        dynamic_loopback: isDynamicLoopback,
        tls_enabled: tlsEnabled,
        sni: sni,
        cert_domain: certDomain,
        cert_file: certFile,
        key_file: keyFile,
        cert_type: certType,
        addrs: parsedAddrs
      })
    });
    toast('节点配置与证书已保存并生效');
    closeModal('editNodeModal');
    poll();
  } catch(err) {
    toast(err.message, true);
  } finally {
    btn.disabled = false;
    btn.textContent = '保存修改';
  }
};

$('#clientTlsToggle').onchange = e => {
  $('#clientTlsBox').style.display = e.target.checked ? 'block' : 'none';
  if(e.target.checked && !$('#clientSniInput').value.trim()){
    const val = $('#nodeClientAddrsText').value;
    const match = val.match(/([a-zA-Z0-9][-a-zA-Z0-9]*(\.[a-zA-Z0-9][-a-zA-Z0-9]*)+)/);
    if(match && match[0]) $('#clientSniInput').value = match[0];
  }
};

$('#nodeClientAddrsText').oninput = e => {
  if($('#clientTlsToggle').disabled) return;
  const val = e.target.value;
  if(val.includes(':443') || val.includes(':8443')){
    if(!$('#clientTlsToggle').checked){
      $('#clientTlsToggle').checked = true;
      $('#clientTlsBox').style.display = 'block';
    }
    if(!$('#clientSniInput').value.trim()){
      const match = val.match(/([a-zA-Z0-9][-a-zA-Z0-9]*(\.[a-zA-Z0-9][-a-zA-Z0-9]*)+)/);
      if(match && match[0]) $('#clientSniInput').value = match[0];
    }
  }
};

// 从无出口提示跳转到新建出口
$('#goToNewExitBtn').onclick = () => {
  closeModal('chooseExitModal');
  $('#openNewExitModalBtn').click();
};

// ---- 新建国家/地区出口相关 ----
let exitCount = 1;
$('#stepDecBtn').onclick = () => {
  if(exitCount > 1){
    exitCount--;
    $('#exitCountInput').value = exitCount;
  }
};
$('#stepIncBtn').onclick = () => {
  if(exitCount < 20){
    exitCount++;
    $('#exitCountInput').value = exitCount;
  }
};

let currentPoolType = 'all';
let currentSourceCategory = 'vpngate';
let allSourcesList = [];

function renderSourceTabs(){
  const container = $('#sourceTabs');
  if(!container) return;
  const presetTabs = [
    { id: 'vpngate', name: 'VPN Gate' },
    { id: 'warp', name: 'WARP' },
    { id: 'windscribe', name: 'Windscribe' },
    { id: 'opera', name: 'Opera' },
    { id: 'proton', name: 'Proton' },
  ];
  const customTabs = (allSourcesList || [])
    .filter(s => !s.is_builtin && !s.is_preset)
    .map(s => ({ id: s.id, name: s.name }));

  const allTabs = [...presetTabs, ...customTabs];
  if(!allTabs.some(t => t.id === currentSourceCategory)){
    currentSourceCategory = 'vpngate';
  }
  container.innerHTML = allTabs.map(t => {
    const active = (t.id === currentSourceCategory) ? ' active' : '';
    let countBadge = '';
    if(t.id === 'vpngate'){
      const vgCount = currentPoolType === 'datacenter' ? 0 : regionList.filter(r => (r.category || 'vpngate') === 'vpngate').reduce((acc, r) => acc + (r.count || 0), 0);
      countBadge = ' <span style="font-size:11px;opacity:0.8">(' + vgCount + ')</span>';
    } else {
      const srcObj = (allSourcesList || []).find(s => s.id === t.id || s.id === 'preset-' + t.id);
      if(srcObj && srcObj.count > 0){
        let c = srcObj.count;
        if(currentPoolType === 'residential') c = srcObj.residential_count || 0;
        else if(currentPoolType === 'datacenter') c = srcObj.datacenter_count || 0;
        countBadge = ' <span style="font-size:11px;opacity:0.8">(' + c + ')</span>';
      }
    }
    return '<button type="button" class="tab-pill' + active + '" data-src="' + esc(t.id) + '">' + esc(t.name) + countBadge + '</button>';
  }).join('');
}

async function loadRegions(){
  try{
    regionList = await api('/api/regions?type=' + encodeURIComponent(currentPoolType)) || [];
  }catch(err){ regionList = []; }
}

$('#poolTabs').onclick = async e => {
  const btn = e.target.closest('[data-pool]');
  if(btn){
    document.querySelectorAll('#poolTabs .tab-pill').forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
    currentPoolType = btn.dataset.pool;
    await loadRegions();
    renderSourceTabs();
    renderRegionList();
  }
};

$('#sourceTabs').onclick = e => {
  const btn = e.target.closest('[data-src]');
  if(btn){
    document.querySelectorAll('#sourceTabs .tab-pill').forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
    currentSourceCategory = btn.dataset.src;
    selectedRegion = '';
    renderRegionList();
  }
};

$('#openNewExitModalBtn').onclick = async () => {
  exitCount = 1;
  $('#exitCountInput').value = exitCount;
  try{
    const [regions, sources] = await Promise.all([
      api('/api/regions?type=' + encodeURIComponent(currentPoolType)),
      api('/api/custom/source/list')
    ]);
    regionList = regions || [];
    allSourcesList = sources || [];
  }catch(e){
    await loadRegions();
  }
  renderSourceTabs();
  renderRegionList();
  openModal('newExitModal');
};

async function createWARPDirectly(){
  const btn = $('#oneClickWarpBtn');
  if(btn){ btn.disabled = true; btn.textContent = '正在向 Cloudflare 申请账号…'; }
  try{
    toast('正在调用 Cloudflare 官方 API 为本机申请免费 WARP 账号…');
    const res = await api('/api/custom/warp/generate', {method:'POST'});
    toast(res.message || 'WARP 账号创建成功！');
    await loadRegions();
    renderRegionList();
  }catch(err){
    toast('创建失败: ' + err.message, true);
    if(btn){ btn.disabled = false; btn.textContent = '⚡ 立即一键申请并创建 WARP 账号'; }
  }
}

function renderRegionList(){
  const kw = ($('#rgFilter').value || '').trim().toLowerCase();
  const catRegions = regionList.filter(r => (r.category || 'vpngate') === currentSourceCategory);

  // 1. 若为 WARP 且未创建账号，直接显示本机一键创建引导
  if(currentSourceCategory === 'warp' && (!catRegions || !catRegions.length)){
    $('#rgList').innerHTML = '<div style="grid-column:1/-1;padding:22px 14px;text-align:center;background:var(--surface-2);border:1px dashed var(--line);border-radius:6px">'
      + '<div style="font-weight:600;font-size:14px;color:var(--text);margin-bottom:6px">⚡ 本机尚未创建 Cloudflare WARP 出口账号</div>'
      + '<div style="font-size:12px;color:var(--dim);margin-bottom:14px;line-height:1.5">WARP 采用 Anycast 就近路由原则，无需添加订阅链接。点击下方按钮直接从 Cloudflare 官方免费注册 WireGuard 凭据并生成出口节点。</div>'
      + '<button class="primary" id="oneClickWarpBtn" style="padding:8px 18px">' + ICON.plus + ' 立即一键申请并创建 WARP 账号</button>'
      + '</div>';
    const b = $('#oneClickWarpBtn');
    if(b) b.onclick = createWARPDirectly;
    return;
  }

  // 2. 若当前分类下暂无节点，显示针对性引导卡片
  if(!catRegions || !catRegions.length){
    const poolTitle = currentPoolType === 'residential' ? '家宽池' : (currentPoolType === 'datacenter' ? '机房池' : '全部节点');

    // 2.1 VPN Gate
    if(currentSourceCategory === 'vpngate'){
      if(currentPoolType === 'datacenter'){
        // VPN Gate 切换到机房池：明确显示为 0 节点！
        $('#rgList').innerHTML = '<div style="grid-column:1/-1;padding:26px 14px;text-align:center;background:var(--surface-2);border:1px dashed var(--line);border-radius:6px">'
          + '<div style="font-size:24px;font-weight:700;color:var(--dim);margin-bottom:4px">0 个节点</div>'
          + '<div style="font-weight:600;font-size:13px;color:var(--text);margin-bottom:6px">当前「机房池」中 VPN Gate 共有 0 个可用节点</div>'
          + '<div style="font-size:12px;color:var(--dim);margin-bottom:16px;line-height:1.5">VPN Gate 官方节点均为真实志愿者的住宅网络（家宽），全部归属于「家宽池」。</div>'
          + '<button class="primary" id="switchToResPoolBtn" style="padding:6px 16px">' + ICON.redo + ' 切换至「家宽池」查看节点</button>'
          + '</div>';
        const swBtn = $('#switchToResPoolBtn');
        if(swBtn) swBtn.onclick = () => {
          const resTab = document.querySelector('#poolTabs [data-pool="residential"]');
          if(resTab) resTab.click();
        };
        return;
      }

      $('#rgList').innerHTML = '<div style="grid-column:1/-1;padding:22px 14px;text-align:center;background:var(--surface-2);border:1px dashed var(--line);border-radius:6px">'
        + '<div style="font-weight:600;font-size:13px;color:var(--text);margin-bottom:6px">当前「VPN Gate」官方节点池暂无可用节点</div>'
        + '<div style="font-size:12px;color:var(--dim);margin-bottom:14px;line-height:1.5">VPN Gate 为系统内置全球家宽源，无需配置订阅链接。<br>若刚启动或已被禁用，请点击下方按钮立即刷新节点池，或前往「订阅源」检查启用状态。</div>'
        + '<div style="display:flex;gap:8px;justify-content:center">'
        +   '<button class="primary" id="refreshVpnGateDirectBtn" style="padding:6px 16px">' + ICON.redo + ' 立即刷新节点池</button>'
        +   '<button class="chip-btn" id="goCustomSourceBtn" style="padding:6px 14px">管理订阅源</button>'
        + '</div>'
        + '</div>';
      const rb = $('#refreshVpnGateDirectBtn');
      if(rb) rb.onclick = async () => {
        rb.disabled = true;
        rb.textContent = '正在刷新…';
        toast('正在拉取 VPN Gate 官方全球节点…');
        try{
          await api('/api/refresh', {method:'POST'});
          toast('官方节点池拉取完成！');
          await loadRegions();
          renderRegionList();
        }catch(err){ toast('刷新失败: ' + err.message, true); }
        rb.disabled = false;
        rb.innerHTML = ICON.redo + ' 立即刷新节点池';
      };
      const gb = $('#goCustomSourceBtn');
      if(gb) gb.onclick = () => { closeModal('newExitModal'); $('#openCustomSourceModalBtn').click(); };
      return;
    }

    // 2.2 WARP
    if(currentSourceCategory === 'warp'){
      if(currentPoolType === 'residential'){
        $('#rgList').innerHTML = '<div style="grid-column:1/-1;padding:26px 14px;text-align:center;background:var(--surface-2);border:1px dashed var(--line);border-radius:6px">'
          + '<div style="font-size:24px;font-weight:700;color:var(--dim);margin-bottom:4px">0 个节点</div>'
          + '<div style="font-weight:600;font-size:13px;color:var(--text);margin-bottom:6px">当前「家宽池」中 WARP 共有 0 个可用节点</div>'
          + '<div style="font-size:12px;color:var(--dim);margin-bottom:16px;line-height:1.5">Cloudflare WARP 为官方机房出站网络，全部归属于「机房池」。</div>'
          + '<button class="primary" id="switchToDcPoolBtn" style="padding:6px 16px">切换至「机房池」查看节点</button>'
          + '</div>';
        const swBtn = $('#switchToDcPoolBtn');
        if(swBtn) swBtn.onclick = () => {
          const dcTab = document.querySelector('#poolTabs [data-pool="datacenter"]');
          if(dcTab) dcTab.click();
        };
        return;
      }
    }

    // 2.3 自定义订阅源与其它预设源（Windscribe, Opera, Proton, hide 等）
    const srcNames = {windscribe:'Windscribe', opera:'Opera', proton:'Proton', warp:'WARP'};
    const customSrc = (allSourcesList || []).find(s => s.id === currentSourceCategory || s.id === 'preset-' + currentSourceCategory);
    const name = customSrc ? customSrc.name : (srcNames[currentSourceCategory] || '该源');
    const totalCount = customSrc ? (customSrc.count || 0) : 0;
    const resCount = customSrc ? (customSrc.residential_count || 0) : 0;
    const dcCount = customSrc ? (customSrc.datacenter_count || 0) : 0;

    // 若该订阅源在系统中存在且有节点，但当前分类下为 0：明确显示 0 节点并提供一键切换！
    if(totalCount > 0){
      const otherPool = currentPoolType === 'residential' ? '机房池' : '家宽池';
      const targetPoolKey = currentPoolType === 'residential' ? 'datacenter' : 'residential';
      const otherCount = currentPoolType === 'residential' ? dcCount : resCount;

      $('#rgList').innerHTML = '<div style="grid-column:1/-1;padding:26px 14px;text-align:center;background:var(--surface-2);border:1px dashed var(--line);border-radius:6px">'
        + '<div style="font-size:24px;font-weight:700;color:var(--dim);margin-bottom:4px">0 个节点</div>'
        + '<div style="font-weight:600;font-size:13px;color:var(--text);margin-bottom:6px">当前「' + esc(poolTitle) + '」中 ' + esc(name) + ' 共有 0 个可用节点</div>'
        + '<div style="font-size:12px;color:var(--dim);margin-bottom:16px;line-height:1.5">该订阅源共包含 ' + totalCount + ' 个节点（' + esc(otherPool) + ' ' + (otherCount || totalCount) + ' 个）。<br>您可以直接切换分类查看并选择拉取。</div>'
        + '<div style="display:flex;gap:8px;justify-content:center">'
        +   '<button class="primary" id="switchToOtherPoolBtn" style="padding:6px 16px">切换至「' + esc(otherPool) + '」查看</button>'
        +   '<button class="chip-btn" id="switchToAllPoolBtn" style="padding:6px 14px">查看全部节点 (' + totalCount + ')</button>'
        + '</div>'
        + '</div>';
      const oBtn = $('#switchToOtherPoolBtn');
      if(oBtn) oBtn.onclick = () => {
        const targetTab = document.querySelector('#poolTabs [data-pool="' + targetPoolKey + '"]');
        if(targetTab) targetTab.click();
      };
      const aBtn = $('#switchToAllPoolBtn');
      if(aBtn) aBtn.onclick = () => {
        const allTab = document.querySelector('#poolTabs [data-pool="all"]');
        if(allTab) allTab.click();
      };
      return;
    }

    const tipMsg = customSrc
      ? '请在主界面右上角「订阅源」中检查该源是否已启用或更新订阅。'
      : ('请在主界面右上角「订阅源」中为 ' + esc(name) + ' 填入订阅链接并启用。');
    $('#rgList').innerHTML = '<div style="grid-column:1/-1;padding:22px 14px;text-align:center;background:var(--surface-2);border:1px dashed var(--line);border-radius:6px">'
      + '<div style="font-weight:600;font-size:13px;color:var(--text);margin-bottom:6px">当前「' + esc(name) + '」暂无可用节点</div>'
      + '<div style="font-size:12px;color:var(--dim);margin-bottom:14px">' + tipMsg + '</div>'
      + '<button class="chip-btn" id="goCustomSourceBtn" style="padding:6px 14px;background:var(--ok-solid);color:#fff">前往「订阅源」配置</button>'
      + '</div>';
    const g = $('#goCustomSourceBtn');
    if(g) g.onclick = () => { closeModal('newExitModal'); $('#openCustomSourceModalBtn').click(); };
    return;
  }

  const filtered = catRegions.filter(r => !kw || r.code.toLowerCase().includes(kw) || r.name.toLowerCase().includes(kw));
  if(!filtered.length){
    $('#rgList').innerHTML = '<div style="grid-column:1/-1;padding:16px;text-align:center;color:var(--dim);font-size:12px">未找到匹配的地区或城市</div>';
    return;
  }

  // 默认选中当前分类的第一个卡片
  if(!selectedRegion || !catRegions.some(r => r.code === selectedRegion)){
    selectedRegion = filtered[0].code;
  }

  $('#rgList').innerHTML = filtered.map(r => {
    let speedStr = r.best_speed_mbps > 0 ? (r.best_speed_mbps.toFixed(0) + ' Mbps') : '可用';
    return '<button class="rg' + (selectedRegion === r.code ? ' sel' : '') + '" data-rgcode="' + esc(r.code) + '" title="' + esc(r.name) + '">'
      + '<b class="rg-title">' + esc(r.name) + '</b>'
      + '<em>' + r.available + ' 个可用 · ' + esc(speedStr) + '</em>'
      + '</button>';
  }).join('');
}
$('#rgFilter').oninput = renderRegionList;

$('#startProvisionBtn').onclick = async e => {
  if(!selectedRegion){ toast('请选择目标地区或分类', true); return; }
  const count = Math.max(1, Math.min(20, parseInt($('#exitCountInput').value, 10) || 1));
  e.target.disabled = true;
  const match = regionList.find(r => r.code === selectedRegion);
  let label = match ? match.name : selectedRegion;
  try{
    await api('/api/provision?count=' + count + '&region=' + encodeURIComponent(selectedRegion) + '&type=' + encodeURIComponent(currentPoolType), {method:'POST'});
    toast('正在拉取 ' + count + ' 条「' + label + '」出口隧道...');
    closeModal('newExitModal');
    poll();
  }catch(err){ toast(err.message, true); }
  e.target.disabled = false;
};

$('#refreshNodesBtn').onclick = () => { toast('已刷新'); poll(); };

const updateCredPreview = () => {
  if(!curCred) return;
  const host = viewData.public_ip || location.hostname;
  const u = $('#crUser').value.trim();
  const p = $('#crPass').value.trim();
  const pt = $('#crPort').value.trim() || curCred.port;
  const auth = (u || p) ? (u + ':' + p + '@') : '';
  $('#credURL').textContent = 'socks5://' + auth + host + ':' + pt;
};
$('#crUser').oninput = updateCredPreview;
$('#crPass').oninput = updateCredPreview;
$('#crPort').oninput = updateCredPreview;

$('#copyCredBtn').onclick = () => copy($('#credURL').textContent);

$('#saveCredBtn').onclick = async e => {
  if(!curCred) return;
  e.target.disabled = true;
  const user = $('#crUser').value.trim();
  const pass = $('#crPass').value.trim();
  const port = parseInt($('#crPort').value.trim(), 10);
  if(!user || !pass){ toast('用户名和密码不能为空', true); e.target.disabled = false; return; }
  if(!port || port < 1 || port > 65535){ toast('端口不合法 (1-65535)', true); e.target.disabled = false; return; }
  
  try{
    await api('/api/cred', {
      method:'POST',
      headers:{'Content-Type':'application/json'},
      body: JSON.stringify({
        slot: curCred.slot,
        user: user,
        pass: pass,
        port: port,
      }),
    });
    toast('SOCKS5 凭据与端口已保存');
    closeModal('credModal');
    poll();
  }catch(err){ toast(err.message, true); }
  e.target.disabled = false;
};

let curSubURL = '';

function switchSubTab(tab) {
  if (tab === 'qr') {
    $('#tabSubQrBtn').classList.add('active');
    $('#tabSubQrBtn').style.borderBottomColor = 'var(--accent)';
    $('#tabSubQrBtn').style.color = 'var(--text)';

    $('#tabSubUrlBtn').classList.remove('active');
    $('#tabSubUrlBtn').style.borderBottomColor = 'transparent';
    $('#tabSubUrlBtn').style.color = 'var(--dim)';

    $('#subQrSection').style.display = 'flex';
    $('#subUrlSection').style.display = 'none';
  } else {
    $('#tabSubUrlBtn').classList.add('active');
    $('#tabSubUrlBtn').style.borderBottomColor = 'var(--accent)';
    $('#tabSubUrlBtn').style.color = 'var(--text)';

    $('#tabSubQrBtn').classList.remove('active');
    $('#tabSubQrBtn').style.borderBottomColor = 'transparent';
    $('#tabSubQrBtn').style.color = 'var(--dim)';

    $('#subQrSection').style.display = 'none';
    $('#subUrlSection').style.display = 'block';
  }
}

$('#tabSubQrBtn').onclick = () => switchSubTab('qr');
$('#tabSubUrlBtn').onclick = () => switchSubTab('url');

function renderSubQr(text) {
  const box = $('#subQrBox');
  box.innerHTML = '';
  try {
    if(typeof QRCode !== 'undefined') {
      new QRCode(box, {
        text: text,
        width: 200,
        height: 200,
        colorDark: '#000000',
        colorLight: '#ffffff',
        correctLevel: (typeof QRCode.CorrectLevel !== 'undefined') ? QRCode.CorrectLevel.M : 0
      });
    } else {
      box.innerHTML = '<div style="color:var(--dim);font-size:12px">正在加载二维码组件...</div>';
    }
  } catch(e) {
    box.innerHTML = '<div style="color:var(--bad);padding:20px;font-size:12px">生成二维码失败: ' + e.message + '</div>';
  }
}

$('#exportAll').onclick = async () => {
  try {
    const s = await api('/api/settings');
    let baseURL = location.href;
    if (s.panel_url && s.panel_url.trim()) {
      let pUrl = s.panel_url.trim().replace(/\/+$/, '');
      let bPath = (s.base_path || '').replace(/^\/+/, '').replace(/\/+$/, '');
      if (bPath) pUrl += '/' + bPath + '/';
      else pUrl += '/';
      baseURL = pUrl;
    }
    curSubURL = new URL('sub=' + encodeURIComponent(s.sub_token || s.password || ''), baseURL).href;

    $('#subUrlInput').value = curSubURL;
    switchSubTab('qr');
    renderSubQr(curSubURL);
    openModal('exportModal');
  } catch(e) { toast(e.message, true); }
};

$('#copySubUrlBtn').onclick = () => {
  copy(curSubURL);
  toast('已复制订阅链接');
};

$('#openSubTabBtn').onclick = () => {
  if (curSubURL) window.open(curSubURL, '_blank');
};

$('#stopAllExitsBtn').onclick = async () => {
  if(!confirm('确定删除全部出口？')) return;
  for(const x of (viewData.exits || [])){
    try{ await api('/api/stop?slot=' + x.slot, {method:'POST'}); }catch(e){}
  }
  toast('已删除全部出口');
  poll();
};

$('#setSSLEnabled').onchange = () => {
  $('#sslConfigBox').style.display = $('#setSSLEnabled').checked ? 'block' : 'none';
};

let curTunnelData = null;

function showTunnelView(view) {
  $('#tnLoading').style.display = (view === 'loading') ? 'flex' : 'none';
  $('#tnStatusCard').style.display = (view === 'status') ? 'block' : 'none';
  $('#tnConfigCard').style.display = (view === 'config') ? 'block' : 'none';

  $('#tnLoadingFoot').style.display = (view === 'loading') ? 'flex' : 'none';
  $('#tnStatusFoot').style.display = (view === 'status') ? 'flex' : 'none';
  $('#tnConfigFoot').style.display = (view === 'config') ? 'flex' : 'none';
}

function setTunnelActionMsg(msg, isErr) {
  const box = $('#tnActionMsg');
  if (!box) return;
  if (!msg) {
    box.className = 'tn-msg';
    box.textContent = '';
    return;
  }
  box.textContent = msg;
  box.className = 'tn-msg ' + (isErr ? 'err' : 'ok');
}

function setTunnelConfigMode(mode) {
  const isQuick = mode === 'quick';
  $('#tnModeQuick').checked = isQuick;
  $('#tnModeNamed').checked = !isQuick;
  $('#tnNamedFieldsBox').style.display = isQuick ? 'none' : 'flex';
  $('#tnQuickModeNote').style.display = isQuick ? 'block' : 'none';
  setTunnelActionMsg('', false);
}

function setTunnelProtocol(proto) {
  const p = (String(proto || '').toLowerCase() === 'http2') ? 'http2' : 'quic';
  $('#tnInputProtocol').value = p;
  $('#tnProtoHttp2').checked = (p === 'http2');
  $('#tnProtoQuic').checked = (p === 'quic');
}

document.querySelectorAll('input[name="tnMode"]').forEach(r => {
  r.addEventListener('change', () => setTunnelConfigMode(r.value));
});
document.querySelectorAll('input[name="tnProtocolRadio"]').forEach(r => {
  r.addEventListener('change', () => setTunnelProtocol(r.value));
});

$('#tnToggleTokenBtn').onclick = () => {
  const inp = $('#tnInputToken');
  const show = inp.type === 'password';
  inp.type = show ? 'text' : 'password';
  $('#tnToggleTokenBtn').setAttribute('aria-pressed', show ? 'true' : 'false');
  $('#tnEyeIconOpen').style.display = show ? 'none' : 'block';
  $('#tnEyeIconClosed').style.display = show ? 'block' : 'none';
};

['#tnInputDomain', '#tnInputToken', '#tnInputPort'].forEach(sel => {
  const el = $(sel);
  if (el) el.addEventListener('input', () => setTunnelActionMsg('', false));
});

function setTunnelBadge(id, active, okText, badText) {
  const el = $(id);
  if (!el) return;
  el.className = 'tn-pill ' + (active ? 'ok' : 'warn');
  const txt = el.querySelector('.tn-pill-text');
  if (txt) txt.textContent = active ? okText : badText;
}

let editingTunnelSlot = -1;
let slotEditDraft = null;
let suiEditOpen = false;
let suiEditDraft = null;

function renderSUIGlobalEditor(t) {
  const bar = $('#tnSuiGlobalEditor');
  const btn = $('#tnSuiEditBtn');
  if (!bar || !btn) return;
  const isSuiShared = (t && (t.slot_mode === 'sui_shared' || t.panel_mode === 's-ui'));
  btn.hidden = !isSuiShared;
  btn.setAttribute('aria-expanded', (isSuiShared && suiEditOpen) ? 'true' : 'false');

  if (!isSuiShared || !suiEditOpen || !suiEditDraft) {
    bar.hidden = true;
    bar.innerHTML = '';
    return;
  }

  const d = suiEditDraft;
  bar.hidden = false;
  bar.innerHTML = '<div class="tn-sui-controls">'
    +   '<span class="tn-sui-note">s-ui 统一配置:</span>'
    +   '<div class="tn-seg" role="group" aria-label="全局协议">'
    +     '<button type="button" class="' + (d.protocol === 'quic' ? 'active' : '') + '" data-tn-sui-proto="quic">QUIC</button>'
    +     '<button type="button" class="' + (d.protocol === 'http2' ? 'active' : '') + '" data-tn-sui-proto="http2">HTTP/2</button>'
    +   '</div>'
    +   '<div class="tn-seg" role="group" aria-label="全局IP版本">'
    +     '<button type="button" class="' + (d.ip_version === 4 ? 'active' : '') + '" data-tn-sui-ip="4">IPv4</button>'
    +     '<button type="button" class="' + (d.ip_version === 6 ? 'active' : '') + '" data-tn-sui-ip="6">IPv6</button>'
    +     '<button type="button" class="' + (d.ip_version === 0 ? 'active' : '') + '" data-tn-sui-ip="0">自动</button>'
    +   '</div>'
    + '</div>'
    + '<div class="tn-sui-controls">'
    +   '<button type="button" class="tn-slot-edit-btn" data-tn-sui-cancel="1" title="取消">取消</button>'
    +   '<button type="button" class="primary tn-slot-save-btn" data-tn-sui-save="1">保存</button>'
    + '</div>';
}

function renderTunnelSlots(t) {
  const grid = $('#tnSlotsGrid');
  if (!grid) return;
  const slots = (t && Array.isArray(t.tunnel_slots) && t.tunnel_slots.length) ? t.tunnel_slots : [];
  if (!slots.length) {
    grid.innerHTML = '';
    renderSUIGlobalEditor(t);
    return;
  }

  const slotMode = (t && t.slot_mode) ? t.slot_mode : ((t && t.panel_mode === 's-ui') ? 'sui_shared' : 'per_slot');
  const isSuiShared = slotMode === 'sui_shared';
  const canEditPerSlot = slotMode === 'per_slot';

  const priEl = $('#tnPrimarySummary');
  if (priEl) {
    if (isSuiShared) {
      priEl.textContent = 's-ui 托管 · 统一配置';
    } else if (slotMode === 'external') {
      priEl.textContent = '独立进程 · 4 路并发';
    } else {
      let primaryNum = 1;
      slots.forEach(s => { if (s.is_primary) primaryNum = (s.index || 0) + 1; });
      priEl.textContent = '主用: 隧道 #' + primaryNum;
    }
  }

  renderSUIGlobalEditor(t);

  grid.innerHTML = slots.map(s => {
    const idx = Number(s.index || 0);
    const num = idx + 1;
    const isPri = canEditPerSlot && !!s.is_primary;
    const isUp = !!s.connected;
    const proto = (s.protocol || t.protocol || 'quic').toLowerCase() === 'http2' ? 'http2' : 'quic';
    const protoLabel = proto === 'http2' ? 'HTTP/2' : 'QUIC';
    const cfgIP = Number(s.cfg_ip_version || 0);
    const runIP = Number(s.ip_version || cfgIP || 0);
    const ipLabel = runIP === 6 ? 'IPv6' : (runIP === 4 ? 'IPv4' : '双栈');
    const ipCls = runIP === 6 ? 'ip6' : (runIP === 4 ? 'ip4' : '');

    if (canEditPerSlot && editingTunnelSlot === idx && slotEditDraft) {
      const d = slotEditDraft;
      return '<div class="tn-slot editing' + (isPri ? ' primary' : '') + '">'
        + '<div class="tn-slot-editor">'
        +   '<div class="tn-slot-top" style="margin-bottom:2px">'
        +     '<span class="tn-slot-id">配置隧道 #' + num + '</span>'
        +     '<button type="button" class="tn-slot-edit-btn" data-tn-slot-cancel="1" title="取消编辑" aria-label="取消编辑">'
        +       '<svg viewBox="0 0 24 24"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg>'
        +     '</button>'
        +   '</div>'
        +   '<div class="tn-seg-row">'
        +     '<div class="tn-seg" role="group" aria-label="协议">'
        +       '<button type="button" class="' + (d.protocol === 'quic' ? 'active' : '') + '" data-tn-draft-proto="quic">QUIC</button>'
        +       '<button type="button" class="' + (d.protocol === 'http2' ? 'active' : '') + '" data-tn-draft-proto="http2">HTTP/2</button>'
        +     '</div>'
        +     '<div class="tn-seg" role="group" aria-label="IP版本">'
        +       '<button type="button" class="' + (d.ip_version === 4 ? 'active' : '') + '" data-tn-draft-ip="4">IPv4</button>'
        +       '<button type="button" class="' + (d.ip_version === 6 ? 'active' : '') + '" data-tn-draft-ip="6">IPv6</button>'
        +       '<button type="button" class="' + (d.ip_version === 0 ? 'active' : '') + '" data-tn-draft-ip="0">自动</button>'
        +     '</div>'
        +   '</div>'
        +   '<div class="tn-slot-foot">'
        +     '<button type="button" class="tn-pri-pick' + (d.set_primary ? ' active' : '') + '" data-tn-draft-pri="1">★ 设为主用</button>'
        +     '<button type="button" class="primary tn-slot-save-btn" data-tn-slot-save="' + idx + '">保存</button>'
        +   '</div>'
        + '</div>'
        + '</div>';
    }

    const addrText = s.edge_addr
      ? esc(s.edge_addr)
      : (isUp ? (isSuiShared ? 's-ui 边缘通道在线' : '边缘节点已连通') : ('待命 · ' + (cfgIP === 0 ? '双栈自动' : ipLabel)));
    const rightMetric = s.streams > 0
      ? (s.streams + ' 流')
      : (s.retries > 0 ? ('重连 ' + s.retries) : (isUp ? '在线' : '就绪'));

    return '<div class="tn-slot' + (isPri ? ' primary' : '') + '">'
      + '<div class="tn-slot-top">'
      +   '<span class="tn-slot-id">'
      +     '<span class="tn-slot-dot' + (isUp ? ' up' : '') + '" aria-hidden="true"></span>'
      +     '<span>隧道 #' + num + '</span>'
      +     (isPri ? '<span class="tn-slot-pri-badge">★ 主用</span>' : '')
      +   '</span>'
      +   '<span class="tn-slot-tags">'
      +     '<span class="tn-tag ' + proto + '">' + protoLabel + '</span>'
      +     '<span class="tn-tag ' + ipCls + '">' + ipLabel + '</span>'
      +     (canEditPerSlot
              ? '<button type="button" class="tn-slot-edit-btn" data-tn-slot-edit="' + idx + '" title="修改隧道 #' + num + ' 配置" aria-label="修改隧道 #' + num + ' 配置">' + ICON.edit + '</button>'
              : '')
      +   '</span>'
      + '</div>'
      + '<div class="tn-slot-sub">'
      +   '<span class="tn-slot-addr" title="' + addrText + '">' + addrText + '</span>'
      +   '<span class="tn-slot-streams">' + rightMetric + '</span>'
      + '</div>'
      + '</div>';
  }).join('');
}

function renderTunnelStatusView(t) {
  curTunnelData = t;
  if (!t || !t.enabled || !t.domain) {
    showTunnelView('config');
    $('#tnCancelConfigBtn').style.display = 'none';
    setTunnelConfigMode('named');
    $('#tnInputDomain').value = '';
    $('#tnInputToken').value = '';
    $('#tnInputPort').value = '8081';
    setTunnelProtocol('quic');
    setTunnelActionMsg('', false);
    return;
  }

  showTunnelView('status');

  const isRunning = !!t.cloudflared_running;
  const isGateway = !!t.gateway_running;
  setTunnelBadge('#tnStatusBadge', isRunning, '隧道运行中', '隧道未运行');
  setTunnelBadge('#tnGatewayBadge', isGateway, '网关就绪', '网关待命');

  const isQuick = (t.mode === 'quick_tunnel') || (t.domain && t.domain.indexOf('.trycloudflare.com') !== -1);
  if (t.tunnel_engine === 'sing-box') {
    $('#tnModeTitle').textContent = 'Cloudflare 隧道 (sing-box 原生)';
    $('#tnModeSub').textContent = isQuick ? 'sing-box 内建临时边缘穿透通道' : 'sing-box 内建固定命名隧道通道';
  } else {
    $('#tnModeTitle').textContent = isQuick ? 'Cloudflare 免费临时隧道' : 'Cloudflare 命名固定隧道';
    $('#tnModeSub').textContent = isQuick ? '自动签发 trycloudflare.com 临时域名' : '绑定自有域名与 Zero Trust Token';
  }

  const domain = t.domain || '';
  const soutPath = (t.sout_path || '').replace(/^\/+|\/+$/g, '');
  const subPath = (t.sub_path || '').replace(/^\/+|\/+$/g, '');
  const wsPath = (t.ws_path || '').replace(/^\/+|\/+$/g, '');
  const suiPath = (t.sui_path || '').replace(/^\/+|\/+$/g, '');

  const tunnelPanelUrl = 'https://' + domain + (soutPath ? ('/' + soutPath + '/') : '/');
  $('#tnDomainLink').href = tunnelPanelUrl;
  $('#tnDomainLink').textContent = domain;

  $('#tnBackPortHint').textContent = '回源 127.0.0.1:' + (t.tunnel_port || 8081);
  $('#tnSoutPath').textContent = soutPath ? ('/' + soutPath + '/') : '/';
  $('#tnSoutPort').textContent = '127.0.0.1:' + (t.sout_port || 43322);

  $('#tnWsPath').textContent = '/' + (wsPath || 'wsargo*');
  $('#tnNodePort').textContent = '127.0.0.1:' + (t.node_port || 26060);

  $('#tnSubPath').textContent = '/' + (subPath || 'sub') + '*';

  if (suiPath && t.sui_port > 0) {
    $('#tnSuiRow').style.display = 'grid';
    $('#tnSuiPath').textContent = '/' + suiPath + '/';
    $('#tnSuiPort').textContent = '127.0.0.1:' + t.sui_port;
  } else {
    $('#tnSuiRow').style.display = 'none';
  }

  $('#tnTokenMasked').textContent = t.token_masked || (isQuick ? '免 Token (临时隧道)' : '已配置');
  $('#tnTunnelPort').textContent = '127.0.0.1:' + (t.tunnel_port || 8081);
  const protoStr = (t.protocol || 'quic').toUpperCase();
  $('#tnProtocolBadge').textContent = protoStr === 'HTTP2' ? 'HTTP/2 (TCP)' : 'QUIC (UDP)';

  renderTunnelSlots(t);
}

async function refreshTunnelView() {
  editingTunnelSlot = -1;
  slotEditDraft = null;
  suiEditOpen = false;
  suiEditDraft = null;
  showTunnelView('loading');
  $('#tnLoading').innerHTML = '<span class="tn-spinner" aria-hidden="true"></span><span>正在获取隧道与分流网关状态...</span>';

  try {
    const t = await api('/api/tunnel');
    renderTunnelStatusView(t);
  } catch(e) {
    showTunnelView('loading');
    $('#tnLoading').innerHTML = '<div style="color:var(--bad);font-weight:600">获取隧道配置失败</div><div style="color:var(--dim);font-size:12px">' + esc(e.message) + '</div>';
  }
}

$('#tnSlotsGrid').addEventListener('click', async e => {
  const editBtn = e.target.closest('[data-tn-slot-edit]');
  if (editBtn && curTunnelData && Array.isArray(curTunnelData.tunnel_slots)) {
    const idx = Number(editBtn.dataset.tnSlotEdit);
    const slot = curTunnelData.tunnel_slots.find(s => Number(s.index) === idx);
    if (!slot) return;
    editingTunnelSlot = idx;
    const cfgProto = (slot.cfg_protocol || slot.protocol || curTunnelData.protocol || 'quic').toLowerCase() === 'http2' ? 'http2' : 'quic';
    const cfgIP = Number(slot.cfg_ip_version !== undefined ? slot.cfg_ip_version : (slot.ip_version || 0));
    slotEditDraft = {
      protocol: cfgProto,
      ip_version: (cfgIP === 4 || cfgIP === 6) ? cfgIP : 0,
      set_primary: !!slot.is_primary
    };
    renderTunnelSlots(curTunnelData);
    return;
  }

  if (e.target.closest('[data-tn-slot-cancel]')) {
    editingTunnelSlot = -1;
    slotEditDraft = null;
    renderTunnelSlots(curTunnelData);
    return;
  }

  const protoBtn = e.target.closest('[data-tn-draft-proto]');
  if (protoBtn && slotEditDraft) {
    slotEditDraft.protocol = protoBtn.dataset.tnDraftProto;
    renderTunnelSlots(curTunnelData);
    return;
  }

  const ipBtn = e.target.closest('[data-tn-draft-ip]');
  if (ipBtn && slotEditDraft) {
    slotEditDraft.ip_version = Number(ipBtn.dataset.tnDraftIp);
    renderTunnelSlots(curTunnelData);
    return;
  }

  const priBtn = e.target.closest('[data-tn-draft-pri]');
  if (priBtn && slotEditDraft) {
    slotEditDraft.set_primary = !slotEditDraft.set_primary;
    renderTunnelSlots(curTunnelData);
    return;
  }

  const saveBtn = e.target.closest('[data-tn-slot-save]');
  if (saveBtn && slotEditDraft) {
    const idx = Number(saveBtn.dataset.tnSlotSave);
    saveBtn.disabled = true;
    saveBtn.textContent = '保存中…';
    try {
      const res = await api('/api/tunnel', {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({
          action: 'update_slot',
          slot_index: idx,
          protocol: slotEditDraft.protocol,
          ip_version: slotEditDraft.ip_version,
          set_primary: slotEditDraft.set_primary
        })
      });
      editingTunnelSlot = -1;
      slotEditDraft = null;
      toast(res.message || ('已更新隧道 #' + (idx + 1) + ' 配置'));
      if (res.status) {
        renderTunnelStatusView(res.status);
      } else {
        await refreshTunnelView();
      }
  } catch(err) {
      toast('保存隧道配置失败: ' + err.message, true);
      saveBtn.disabled = false;
      saveBtn.textContent = '保存';
    }
  }
});

$('#tnSuiEditBtn').addEventListener('click', () => {
  if (!curTunnelData) return;
  if (suiEditOpen) {
    suiEditOpen = false;
    suiEditDraft = null;
  } else {
    suiEditOpen = true;
    const proto = (curTunnelData.protocol || 'quic').toLowerCase() === 'http2' ? 'http2' : 'quic';
    const ipVer = Number(curTunnelData.edge_ip_version || 0);
    suiEditDraft = {
      protocol: proto,
      ip_version: (ipVer === 4 || ipVer === 6) ? ipVer : 0
    };
  }
  renderTunnelSlots(curTunnelData);
});

$('#tnSuiGlobalEditor').addEventListener('click', async e => {
  if (e.target.closest('[data-tn-sui-cancel]')) {
    suiEditOpen = false;
    suiEditDraft = null;
    renderTunnelSlots(curTunnelData);
    return;
  }
  const pBtn = e.target.closest('[data-tn-sui-proto]');
  if (pBtn && suiEditDraft) {
    suiEditDraft.protocol = pBtn.dataset.tnSuiProto;
    renderSUIGlobalEditor(curTunnelData);
    return;
  }
  const ipBtn = e.target.closest('[data-tn-sui-ip]');
  if (ipBtn && suiEditDraft) {
    suiEditDraft.ip_version = Number(ipBtn.dataset.tnSuiIp);
    renderSUIGlobalEditor(curTunnelData);
    return;
  }
  const saveBtn = e.target.closest('[data-tn-sui-save]');
  if (saveBtn && suiEditDraft) {
    saveBtn.disabled = true;
    saveBtn.textContent = '重载中…';
    try {
      const res = await api('/api/tunnel', {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({
          action: 'update_sui_tunnel',
          protocol: suiEditDraft.protocol,
          ip_version: suiEditDraft.ip_version
        })
      });
      suiEditOpen = false;
      suiEditDraft = null;
      toast(res.message || '已通过 s-ui API 更新隧道全局配置');
      if (res.status) {
        renderTunnelStatusView(res.status);
      } else {
        await refreshTunnelView();
      }
      // s-ui 重载隧道后约 1.5s 再静默刷新一次快照以显示新连上的 PoP 节点
      setTimeout(() => {
        if ($('#tunnelModal').classList.contains('open')) {
          api('/api/tunnel').then(latest => {
            if ($('#tunnelModal').classList.contains('open')) renderTunnelStatusView(latest);
          }).catch(() => {});
        }
      }, 1500);
    } catch (err) {
      toast('更新 s-ui 隧道配置失败: ' + err.message, true);
      saveBtn.disabled = false;
      saveBtn.textContent = '保存';
    }
  }
});

$('#tnCopyDomainBtn').onclick = () => {
  const url = $('#tnDomainLink').href;
  if (url && url !== '#') copy(url, '已复制面板访问地址');
};

document.addEventListener('click', e => {
  const pathBtn = e.target.closest('[data-tn-copy-path]');
  if (!pathBtn || !curTunnelData || !curTunnelData.domain) return;
  const kind = pathBtn.dataset.tnCopyPath;
  const domain = curTunnelData.domain;
  if (kind === 'sout') {
    const p = (curTunnelData.sout_path || '').replace(/^\/+|\/+$/g, '');
    copy('https://' + domain + (p ? '/' + p + '/' : '/'), '已复制管理面板 URL');
  } else if (kind === 'sub') {
    const p = (curTunnelData.sub_path || 'sub').replace(/^\/+|\/+$/g, '');
    copy('https://' + domain + '/' + p, '已复制免密订阅入口 URL');
  } else if (kind === 'sui') {
    const p = (curTunnelData.sui_path || '').replace(/^\/+|\/+$/g, '');
    if (p) copy('https://' + domain + '/' + p + '/', '已复制 s-ui 面板 URL');
  }
});

$('#tunnelBtn').onclick = () => {
  openModal('tunnelModal');
  refreshTunnelView();
};

$('#tnSwitchToConfigBtn').onclick = () => {
  showTunnelView('config');
  $('#tnCancelConfigBtn').style.display = 'inline-flex';
  setTunnelActionMsg('', false);
  if (curTunnelData) {
    const isQuick = (curTunnelData.mode === 'quick_tunnel') || (curTunnelData.domain && curTunnelData.domain.indexOf('.trycloudflare.com') !== -1);
    setTunnelConfigMode(isQuick ? 'quick' : 'named');
    $('#tnInputDomain').value = isQuick ? '' : (curTunnelData.domain || '');
    $('#tnInputToken').value = isQuick ? '' : (curTunnelData.token_masked || '');
    $('#tnInputPort').value = curTunnelData.tunnel_port || '8081';
    setTunnelProtocol(curTunnelData.protocol || 'quic');
  } else {
    setTunnelConfigMode('named');
  }
  const inp = $('#tnInputToken');
  if (inp && inp.type !== 'password') {
    inp.type = 'password';
    $('#tnToggleTokenBtn').setAttribute('aria-pressed', 'false');
    $('#tnEyeIconOpen').style.display = 'block';
    $('#tnEyeIconClosed').style.display = 'none';
  }
};

$('#tnCancelConfigBtn').onclick = () => {
  if (curTunnelData && curTunnelData.enabled) {
    showTunnelView('status');
  }
};

$('#tnRestartBtn').onclick = async () => {
  const btn = $('#tnRestartBtn');
  const origHTML = btn.innerHTML;
  btn.disabled = true;
  btn.textContent = '正在重启…';

  try {
    const res = await api('/api/tunnel', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({ action: 'restart' })
    });
    toast(res.message || '隧道已成功重启');
    await refreshTunnelView();
  } catch(e) {
    toast('重启隧道失败: ' + e.message, true);
  } finally {
    btn.disabled = false;
    btn.innerHTML = origHTML;
  }
};

$('#tnDeleteBtn').onclick = async () => {
  if (!confirm('确定关闭 Cloudflare 隧道并恢复默认独立端口公网直连模式吗？\n关闭后服务将恢复公网 0.0.0.0 直连，需通过原 IP/端口访问。')) {
    return;
  }

  const btn = $('#tnDeleteBtn');
  const origHTML = btn.innerHTML;
  btn.disabled = true;
  btn.textContent = '正在关闭…';

  try {
    const res = await api('/api/tunnel', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({ action: 'delete' })
    });
    toast(res.message || '隧道已关闭，正在恢复直连模式...');
    setTimeout(() => {
      closeModal('tunnelModal');
      location.reload();
    }, 2000);
  } catch(e) {
    toast('关闭隧道失败: ' + e.message, true);
    btn.disabled = false;
    btn.innerHTML = origHTML;
  }
};

$('#tnConfigForm').onsubmit = async (e) => {
  e.preventDefault();
  const modeRadio = document.querySelector('input[name="tnMode"]:checked');
  const isQuickMode = modeRadio && modeRadio.value === 'quick';

  const domain = isQuickMode ? '' : $('#tnInputDomain').value.trim();
  const token = isQuickMode ? '' : $('#tnInputToken').value.trim();
  const port = parseInt($('#tnInputPort').value.trim(), 10) || 8081;
  const protocol = $('#tnInputProtocol').value || 'quic';

  if (port < 1 || port > 65535) {
    setTunnelActionMsg('本地回源端口必须在 1 到 65535 之间。', true);
    $('#tnInputPort').focus();
    return;
  }

  const hasOldNamed = curTunnelData && curTunnelData.enabled && curTunnelData.domain && curTunnelData.domain.indexOf('.trycloudflare.com') === -1;
  const isTokenUnchanged = !token || token.indexOf('...') !== -1 || token.indexOf('***') !== -1;

  if (!isQuickMode && !domain) {
    setTunnelActionMsg('请填写隧道域名，或切换到「免费临时隧道」模式。', true);
    $('#tnInputDomain').focus();
    return;
  }
  if (!isQuickMode && !hasOldNamed && isTokenUnchanged) {
    setTunnelActionMsg('命名固定隧道需要填写 Cloudflare Tunnel Token。', true);
    $('#tnInputToken').focus();
    return;
  }

  const btn = $('#tnSaveConfigBtn');
  const origHTML = btn.innerHTML;
  btn.disabled = true;
  btn.textContent = '正在应用配置并启动服务 (约10–20秒)…';
  setTunnelActionMsg('', false);

  try {
    const res = await api('/api/tunnel', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({
        action: 'save',
        domain: domain,
        token: token,
        port: port,
        protocol: protocol
      })
    });
    btn.disabled = false;
    btn.innerHTML = origHTML;
    toast(res.message || '隧道配置成功，服务正在生效...');
    openTunnelMigrationView(res.status);
  } catch(err) {
    btn.disabled = false;
    btn.innerHTML = origHTML;
    if (domain) {
      toast('后端服务已切换至本地反代，正在载入新面板...');
      openTunnelMigrationView({ domain: domain, sout_path: initialBasePath || '' });
    } else {
      setTunnelActionMsg('配置隧道失败: ' + err.message, true);
      toast('配置隧道失败: ' + err.message, true);
    }
  }
};

let migrationProbeTimer = null;

function openTunnelMigrationView(st) {
  closeModal('tunnelModal');
  openModal('tnMigrationModal');

  const domain = (st && st.domain) ? st.domain : (curTunnelData && curTunnelData.domain ? curTunnelData.domain : '');
  let soutPath = (st && st.sout_path) ? st.sout_path.replace(/^\/+|\/+$/g, '') : '';
  if (!soutPath && curTunnelData && curTunnelData.sout_path) {
    soutPath = curTunnelData.sout_path.replace(/^\/+|\/+$/g, '');
  }
  if (!soutPath && typeof initialBasePath !== 'undefined' && initialBasePath) {
    soutPath = initialBasePath.replace(/^\/+|\/+$/g, '');
  }
  if (!soutPath) {
    const p = window.location.pathname.replace(/^\/+|\/+$/g, '');
    if (p && p !== 'sout') {
      soutPath = p;
    }
  }
  const targetUrl = 'https://' + domain + (soutPath ? ('/' + soutPath + '/') : '/');

  $('#tnMigrateUrlInput').value = targetUrl;
  $('#tnMigrateNewTabLink').href = targetUrl;

  $('#tnMigrateCopyBtn').onclick = () => copy(targetUrl, '新面板访问地址已复制');

  $('#tnMigrateStayBtn').onclick = () => {
    if (migrationProbeTimer) clearInterval(migrationProbeTimer);
    closeModal('tnMigrationModal');
    toast('已保留在当前页面，请保存新面板地址：' + targetUrl);
  };

  const dot = $('#tnMigrateDot');
  const statusTxt = $('#tnMigrateStatusText');
  const goBtn = $('#tnMigrateGoBtn');
  const progBar = $('#tnMigrateProgressBar');

  dot.style.background = 'var(--warn)';
  dot.classList.add('pulsing');
  statusTxt.textContent = '正在等待 Cloudflare 边缘网络建立路由... (探测中 0/25)';
  statusTxt.style.color = 'var(--text)';
  if (progBar) progBar.style.width = '4%';
  goBtn.disabled = true;
  goBtn.textContent = '等待边缘网络就绪…';

  let count = 0;
  const maxTries = 25;
  if (migrationProbeTimer) clearInterval(migrationProbeTimer);

  migrationProbeTimer = setInterval(async () => {
    count++;
    statusTxt.textContent = '正在探测 Cloudflare 边缘网络连通状态... (第 ' + count + '/' + maxTries + ' 次)';
    if (progBar) progBar.style.width = Math.min(96, Math.round((count / maxTries) * 100)) + '%';

    try {
      await fetch(targetUrl, { mode: 'no-cors', cache: 'no-store' });
      clearInterval(migrationProbeTimer);
      migrationProbeTimer = null;

      dot.style.background = 'var(--ok)';
      dot.classList.remove('pulsing');
      if (progBar) progBar.style.width = '100%';
      statusTxt.textContent = 'Cloudflare 边缘隧道已就绪，可以安全访问！';
      statusTxt.style.color = 'var(--ok)';

      let cd = 3;
      goBtn.disabled = false;
      goBtn.textContent = '立即前往新面板 (' + cd + 's)';

      const cdTimer = setInterval(() => {
        cd--;
        if (cd > 0) {
          goBtn.textContent = '立即前往新面板 (' + cd + 's)';
        } else {
          clearInterval(cdTimer);
          location.href = targetUrl;
        }
      }, 1000);

      goBtn.onclick = () => {
        clearInterval(cdTimer);
        location.href = targetUrl;
      };
    } catch(e) {
      if (count >= maxTries) {
        clearInterval(migrationProbeTimer);
        migrationProbeTimer = null;
        dot.style.background = 'var(--warn)';
        dot.classList.remove('pulsing');
        statusTxt.textContent = '边缘网络可能仍处于握手分发中，请手动在新标签页打开';
        goBtn.disabled = false;
        goBtn.textContent = '在新标签页手动尝试打开 ↗';
        goBtn.onclick = () => {
          window.open(targetUrl, '_blank');
        };
      }
    }
  }, 2500);
}

let curExistingNodes = {};
let curCdnDefaultPort = 2053;
let cdnTlsLastAutoDomain = '';

function syncCdnTlsPortChips() {
  const curPort = ($('#presetCdnTlsPort') ? $('#presetCdnTlsPort').value.trim() : '');
  document.querySelectorAll('[data-cdn-port]').forEach(btn => {
    btn.classList.toggle('active', curPort !== '' && btn.dataset.cdnPort === curPort);
  });
}

function syncCdnTlsDomainFromLocalCert(allowReplaceAuto) {
  const sel = $('#cdnTlsLocalCertSelect');
  const domInput = $('#presetCdnTlsDomain');
  if (!sel || !domInput || !sel.value) return;
  const curVal = domInput.value.trim();
  if (curVal && !(allowReplaceAuto && curVal === cdnTlsLastAutoDomain)) return;
  try {
    const cObj = JSON.parse(sel.value);
    const d = (cObj.domain || '').trim().replace(/^\*\./, '');
    if (d) {
      domInput.value = d;
      cdnTlsLastAutoDomain = d;
    }
  } catch(e) {}
}

function updateCdnTlsCertSections() {
  const checked = document.querySelector('input[name="cdnTlsCertType"]:checked');
  const val = checked ? checked.value : 'self_signed';
  $('#cdnTlsLocalCertSelectBox').style.display = (val === 'local_acme') ? 'block' : 'none';
  $('#cdnTlsCustomCertBox').style.display = (val === 'custom') ? 'flex' : 'none';
  if (val === 'local_acme') {
    syncCdnTlsDomainFromLocalCert(false);
  }
}

async function openAddNodePresetModal() {
  openModal('addNodePresetModal');
  $('#presetBackendMode').textContent = '正在检测母机架构与引擎...';

  // 重置 vless-cdn-tls 表单与状态，避免二次打开弹窗残留上次输入
  if ($('#presetCdnTlsDomain')) $('#presetCdnTlsDomain').value = '';
  if ($('#presetCdnTlsPort')) $('#presetCdnTlsPort').value = '';
  if ($('#presetCdnTlsPath')) $('#presetCdnTlsPath').value = '';
  if ($('#cdnTlsCustomCertFile')) $('#cdnTlsCustomCertFile').value = '';
  if ($('#cdnTlsCustomKeyFile')) $('#cdnTlsCustomKeyFile').value = '';
  cdnTlsLastAutoDomain = '';
  const defaultCdnRadio = document.querySelector('input[name="cdnTlsCertType"][value="self_signed"]');
  if (defaultCdnRadio) defaultCdnRadio.checked = true;
  syncCdnTlsPortChips();
  updateCdnTlsCertSections();

  try {
    const info = await api('/api/node/preset_info');
    const modeText = (info.panel_mode === 's-ui') ? 's-ui 模式' : 'sing-box 独立模式';
    $('#presetBackendMode').textContent = modeText;

    if (info.domain) {
      $('#presetArgoDomain').value = info.domain;
      $('#presetArgoWarn').style.display = 'none';
    } else {
      $('#presetArgoDomain').value = '';
      $('#presetArgoWarn').style.display = 'block';
    }

    if (info.node_port > 0) {
      $('#presetArgoPort').value = info.node_port;
    }
    if (info.ws_path) {
      $('#presetArgoPath').value = info.ws_path;
    }

    curCdnDefaultPort = (info.cdn_default_port && info.cdn_default_port > 0) ? info.cdn_default_port : 2053;
    const cdnPortInput = $('#presetCdnTlsPort');
    if (cdnPortInput) {
      cdnPortInput.placeholder = '默认 ' + curCdnDefaultPort;
    }
    syncCdnTlsPortChips();

    const cdnDomInput = $('#presetCdnTlsDomain');
    if (cdnDomInput) {
      cdnDomInput.placeholder = '例如 cdn.example.com';
    }

    const certRow = $('#tuicLocalCertRow');
    const certSelect = $('#tuicLocalCertSelect');
    const hy2CertRow = $('#hy2LocalCertRow');
    const hy2CertSelect = $('#hy2LocalCertSelect');
    const cdnCertRow = $('#cdnTlsLocalCertRow');
    const cdnCertSelect = $('#cdnTlsLocalCertSelect');
    if (info.acme_certs && info.acme_certs.length > 0) {
      certRow.style.display = 'flex';
      certSelect.innerHTML = '';
      if (hy2CertRow) hy2CertRow.style.display = 'flex';
      if (hy2CertSelect) hy2CertSelect.innerHTML = '';
      if (cdnCertRow) cdnCertRow.style.display = 'flex';
      if (cdnCertSelect) cdnCertSelect.innerHTML = '';
      info.acme_certs.forEach(c => {
        const label = c.domain + ' (' + c.cert + ')';
        const val = JSON.stringify(c);
        const opt = document.createElement('option');
        opt.value = val;
        opt.textContent = label;
        certSelect.appendChild(opt);
        if (hy2CertSelect) {
          const optHy2 = document.createElement('option');
          optHy2.value = val;
          optHy2.textContent = label;
          hy2CertSelect.appendChild(optHy2);
        }
        if (cdnCertSelect) {
          const opt2 = document.createElement('option');
          opt2.value = val;
          opt2.textContent = label;
          cdnCertSelect.appendChild(opt2);
        }
      });
    } else {
      certRow.style.display = 'none';
      if (hy2CertRow) hy2CertRow.style.display = 'none';
      if (hy2CertSelect) hy2CertSelect.innerHTML = '';
      if (cdnCertRow) cdnCertRow.style.display = 'none';
      if (cdnCertSelect) cdnCertSelect.innerHTML = '';
      const cdnChecked = document.querySelector('input[name="cdnTlsCertType"]:checked');
      if (cdnChecked && cdnChecked.value === 'local_acme') {
        const selfRadio = document.querySelector('input[name="cdnTlsCertType"][value="self_signed"]');
        if (selfRadio) selfRadio.checked = true;
      }
    }
    updateCdnTlsCertSections();

    // 动态检测与展示已存在节点状态
    curExistingNodes = info.existing_nodes || {};

    // 1. Reality 判定
    const rEx = curExistingNodes.vless_reality && curExistingNodes.vless_reality.exists;
    const rBtn = $('#createPresetRealityBtn');
    const rAlert = $('#presetRealityExistAlert');
    const rTitle = $('#tabTitleVlessReality');
    if (rTitle) {
      rTitle.innerHTML = '<span>VLESS-Reality</span>' + (rEx ? ' <span style="font-size:10px;padding:1px 4px;border-radius:4px;background:rgba(210,153,34,0.2);color:var(--warn);font-weight:normal;white-space:nowrap">已存在</span>' : '');
    }
    if (rEx) {
      rAlert.style.display = 'block';
      rAlert.innerHTML = '⚠️ 已存在 VLESS-Reality 节点 (' + esc(curExistingNodes.vless_reality.detail || '') + ')。如需重新创建，请先删除现有节点。';
      rBtn.disabled = true;
      rBtn.textContent = '已存在该节点';
      rBtn.style.opacity = '0.6';
      rBtn.style.cursor = 'not-allowed';
    } else {
      rAlert.style.display = 'none';
      rBtn.disabled = false;
      rBtn.textContent = '创建节点';
      rBtn.style.opacity = '1';
      rBtn.style.cursor = 'pointer';
    }

    // 2. Argo 判定
    const aEx = curExistingNodes.vless_argo && curExistingNodes.vless_argo.exists;
    const aBtn = $('#createPresetArgoBtn');
    const aAlert = $('#presetArgoExistAlert');
    const aTitle = $('#tabTitleVlessArgo');
    if (aTitle) {
      aTitle.innerHTML = '<span>VLESS-Argo</span>' + (aEx ? ' <span style="font-size:10px;padding:1px 4px;border-radius:4px;background:rgba(210,153,34,0.2);color:var(--warn);font-weight:normal;white-space:nowrap">已存在</span>' : '');
    }
    if (aEx) {
      aAlert.style.display = 'block';
      aAlert.innerHTML = '⚠️ 已存在 VLESS-Argo 节点 (' + esc(curExistingNodes.vless_argo.detail || '') + ')。如需重新创建，请先删除现有节点。';
      aBtn.disabled = true;
      aBtn.textContent = '已存在该节点';
      aBtn.style.opacity = '0.6';
      aBtn.style.cursor = 'not-allowed';
    } else {
      aAlert.style.display = 'none';
      aBtn.disabled = false;
      aBtn.textContent = '创建节点';
      aBtn.style.opacity = '1';
      aBtn.style.cursor = 'pointer';
    }

    // 3. TUIC 独立判定
    const tEx = curExistingNodes.tuic && curExistingNodes.tuic.exists;
    const tBtn = $('#createPresetTuicBtn');
    const tAlert = $('#presetTuicExistAlert');
    const tTitle = $('#tabTitleTuic');
    if (tTitle) {
      tTitle.innerHTML = '<span>TUIC</span>' + (tEx ? ' <span style="font-size:10px;padding:1px 4px;border-radius:4px;background:rgba(210,153,34,0.2);color:var(--warn);font-weight:normal;white-space:nowrap">已存在</span>' : '');
    }
    if (tEx) {
      tAlert.style.display = 'block';
      tAlert.innerHTML = '⚠️ 已存在 TUIC 节点 (' + esc(curExistingNodes.tuic.detail || '') + ')。如需重新创建，请先删除现有节点。';
      tBtn.disabled = true;
      tBtn.textContent = '已存在该节点';
      tBtn.style.opacity = '0.6';
      tBtn.style.cursor = 'not-allowed';
    } else {
      tAlert.style.display = 'none';
      tBtn.disabled = false;
      tBtn.textContent = '创建节点';
      tBtn.style.opacity = '1';
      tBtn.style.cursor = 'pointer';
    }

    // 4. Hysteria2 独立判定
    const hEx = curExistingNodes.hysteria2 && curExistingNodes.hysteria2.exists;
    const hBtn = $('#createPresetHy2Btn');
    const hAlert = $('#presetHy2ExistAlert');
    const hTitle = $('#tabTitleHy2');
    if (hTitle) {
      hTitle.innerHTML = '<span>Hysteria2</span>' + (hEx ? ' <span style="font-size:10px;padding:1px 4px;border-radius:4px;background:rgba(210,153,34,0.2);color:var(--warn);font-weight:normal;white-space:nowrap">已存在</span>' : '');
    }
    if (hEx) {
      hAlert.style.display = 'block';
      hAlert.innerHTML = '⚠️ 已存在 Hysteria2 节点 (' + esc(curExistingNodes.hysteria2.detail || '') + ')。如需重新创建，请先删除现有节点。';
      hBtn.disabled = true;
      hBtn.textContent = '已存在该节点';
      hBtn.style.opacity = '0.6';
      hBtn.style.cursor = 'not-allowed';
    } else {
      hAlert.style.display = 'none';
      hBtn.disabled = false;
      hBtn.textContent = '创建节点';
      hBtn.style.opacity = '1';
      hBtn.style.cursor = 'pointer';
    }

    // 4. vless-cdn-tls 判定（支持无限添加多个，不再禁用创建按钮）
    const cInfo = curExistingNodes.vless_cdn_tls || {};
    const cNodes = Array.isArray(cInfo.nodes) ? cInfo.nodes : [];
    const cCount = (typeof cInfo.count === 'number' && cInfo.count >= 0)
      ? cInfo.count
      : (cNodes.length > 0 ? cNodes.length : (cInfo.exists ? 1 : 0));
    const cBtn = $('#createPresetCdnTlsBtn');
    const cAlert = $('#presetCdnTlsExistAlert');
    const cTitle = $('#tabTitleVlessCdnTls');
    if (cTitle) {
      cTitle.innerHTML = '<span>vless-cdn-tls</span>' + (cCount > 0
        ? ' <span style="font-size:10px;padding:1px 5px;border-radius:4px;background:var(--accent-soft);color:var(--accent);font-weight:normal;white-space:nowrap">已有 ' + cCount + ' 个</span>'
        : '');
    }
    if (cCount > 0) {
      const cDetail = cInfo.detail
        || cNodes.map(x => [x.tag || '', x.port ? (':' + x.port) : ''].filter(Boolean).join('')).filter(Boolean).join('、')
        || [cInfo.tag || '', cInfo.port ? ('端口 ' + cInfo.port) : ''].filter(Boolean).join(' · ');
      cAlert.style.display = 'block';
      cAlert.innerHTML = 'ℹ️ 当前已有 <b>' + cCount + '</b> 个 vless-cdn-tls 节点' + (cDetail ? ('（' + esc(cDetail) + '）') : '') + '，支持继续添加新节点（将自动分配独立端口与标识）。';
    } else {
      cAlert.style.display = 'none';
    }
    if (cBtn) {
      cBtn.disabled = false;
      cBtn.textContent = '创建节点';
      cBtn.style.opacity = '1';
      cBtn.style.cursor = 'pointer';
    }
  } catch(e) {
    $('#presetBackendMode').textContent = '检测失败: ' + e.message;
  }
}

function initAddNodePresetEvents() {
  const secBtn = $('#addNodeBtnSection');
  if (secBtn) secBtn.onclick = () => openAddNodePresetModal();

  const tabs = [
    { btn: $('#tabBtnVlessReality'), content: $('#tabContentVlessReality') },
    { btn: $('#tabBtnVlessArgo'), content: $('#tabContentVlessArgo') },
    { btn: $('#tabBtnTuic'), content: $('#tabContentTuic') },
    { btn: $('#tabBtnHy2'), content: $('#tabContentHy2') },
    { btn: $('#tabBtnVlessCdnTls'), content: $('#tabContentVlessCdnTls') }
  ];

  tabs.forEach(t => {
    if (!t.btn) return;
    t.btn.onclick = () => {
      tabs.forEach(o => {
        if (o.btn) {
          o.btn.classList.remove('active');
          o.btn.style.borderColor = 'var(--line)';
        }
        if (o.content) o.content.style.display = 'none';
      });
      t.btn.classList.add('active');
      t.btn.style.borderColor = 'var(--accent)';
      t.content.style.display = 'block';
    };
  });

  function refreshNodes() {
    poll();
  }

  document.querySelectorAll('input[name="tuicCertType"]').forEach(r => {
    r.onchange = () => {
      const checked = document.querySelector('input[name="tuicCertType"]:checked');
      const val = checked ? checked.value : 'self_signed';
      $('#tuicLocalCertSelectBox').style.display = (val === 'local_acme') ? 'block' : 'none';
      $('#tuicCustomCertBox').style.display = (val === 'custom') ? 'flex' : 'none';
    };
  });

  document.querySelectorAll('input[name="hy2CertType"]').forEach(r => {
    r.onchange = () => {
      const checked = document.querySelector('input[name="hy2CertType"]:checked');
      const val = checked ? checked.value : 'self_signed';
      $('#hy2LocalCertSelectBox').style.display = (val === 'local_acme') ? 'block' : 'none';
      $('#hy2CustomCertBox').style.display = (val === 'custom') ? 'flex' : 'none';
    };
  });

  document.querySelectorAll('input[name="cdnTlsCertType"]').forEach(r => {
    r.onchange = () => updateCdnTlsCertSections();
  });

  const cdnLocalSel = $('#cdnTlsLocalCertSelect');
  if (cdnLocalSel) {
    cdnLocalSel.onchange = () => syncCdnTlsDomainFromLocalCert(true);
  }

  document.querySelectorAll('[data-cdn-port]').forEach(chip => {
    chip.onclick = () => {
      const portInput = $('#presetCdnTlsPort');
      if (!portInput) return;
      portInput.value = chip.dataset.cdnPort || '';
      syncCdnTlsPortChips();
    };
  });

  const cdnPortInput = $('#presetCdnTlsPort');
  if (cdnPortInput) {
    cdnPortInput.oninput = () => syncCdnTlsPortChips();
  }

  // 1. 生成 Reality
  $('#createPresetRealityBtn').onclick = async () => {
    if (curExistingNodes.vless_reality && curExistingNodes.vless_reality.exists) {
      toast('已存在 VLESS-Reality 节点，如需重新创建请先删除旧节点。', true);
      return;
    }

    const btn = $('#createPresetRealityBtn');
    const origText = btn.textContent;
    btn.disabled = true;
    btn.textContent = '正在创建...';

    const sni = $('#presetRealitySNI').value.trim() || 'apple.com';
    const port = parseInt($('#presetRealityPort').value.trim(), 10) || 0;

    try {
      const res = await api('/api/node/create_preset', {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({
          preset: 'vless_reality',
          sni: sni,
          port: port
        })
      });
      toast(res.message || '节点创建成功！');
      closeModal('addNodePresetModal');
      poll();
    } catch(e) {
      toast('创建失败: ' + e.message, true);
    } finally {
      btn.disabled = false;
      btn.textContent = origText;
    }
  };

  // 2. 生成 Argo
  $('#createPresetArgoBtn').onclick = async () => {
    if (curExistingNodes.vless_argo && curExistingNodes.vless_argo.exists) {
      toast('已存在 VLESS-Argo 节点，如需重新创建请先删除旧节点。', true);
      return;
    }

    const btn = $('#createPresetArgoBtn');
    const origText = btn.textContent;
    btn.disabled = true;
    btn.textContent = '正在创建...';

    const domain = $('#presetArgoDomain').value.trim();
    const port = parseInt($('#presetArgoPort').value.trim(), 10) || 2082;
    const wsPath = $('#presetArgoPath').value.trim() || '/wsargo';

    try {
      const res = await api('/api/node/create_preset', {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({
          preset: 'vless_argo',
          domain: domain,
          port: port,
          ws_path: wsPath
        })
      });
      toast(res.message || '节点创建成功！');
      closeModal('addNodePresetModal');
      poll();
    } catch(e) {
      toast('创建失败: ' + e.message, true);
    } finally {
      btn.disabled = false;
      btn.textContent = origText;
    }
  };

  // 3. 独立生成 TUIC
  async function submitQuicPreset(proto, label, btnId, portId, radioName, localSelId, domId, certId, keyId) {
    if (curExistingNodes[proto] && curExistingNodes[proto].exists) {
      toast('已存在 ' + label + ' 节点，如需重新创建请先删除旧节点。', true);
      return;
    }

    const btn = $(btnId);
    const origText = btn.textContent;
    btn.disabled = true;
    btn.textContent = '正在创建...';

    const rawPort = ($(portId).value || '').trim();
    let port = 0;
    if (rawPort !== '') {
      port = parseInt(rawPort, 10);
      if (!Number.isInteger(port) || port < 1 || port > 65535) {
        toast('监听端口必须在 1-65535 之间', true);
        btn.disabled = false;
        btn.textContent = origText;
        return;
      }
    }

    const checked = document.querySelector('input[name="' + radioName + '"]:checked');
    const certType = checked ? checked.value : 'self_signed';
    let domain = 'apple.com';
    let certFile = '';
    let keyFile = '';

    if (certType === 'local_acme') {
      const selVal = $(localSelId).value;
      if (selVal) {
        try {
          const cObj = JSON.parse(selVal);
          domain = cObj.domain;
          certFile = cObj.cert;
          keyFile = cObj.key;
        } catch(e) {}
      }
    } else if (certType === 'custom') {
      domain = $(domId).value.trim();
      certFile = $(certId).value.trim();
      keyFile = $(keyId).value.trim();
      if (!domain || !certFile || !keyFile) {
        toast('请填写完整证书与私钥路径', true);
        btn.disabled = false;
        btn.textContent = origText;
        return;
      }
    }

    try {
      const res = await api('/api/node/create_preset', {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({
          preset: proto,
          port: port,
          cert_type: certType,
          domain: domain,
          cert_file: certFile,
          key_file: keyFile
        })
      });
      toast(res.message || (label + ' 节点创建成功！'));
      closeModal('addNodePresetModal');
      poll();
    } catch(e) {
      toast('创建失败: ' + e.message, true);
    } finally {
      btn.disabled = false;
      btn.textContent = origText;
    }
  }

  $('#createPresetTuicBtn').onclick = () => submitQuicPreset(
    'tuic', 'TUIC', '#createPresetTuicBtn', '#presetTuicPort',
    'tuicCertType', '#tuicLocalCertSelect', '#tuicCustomDomain', '#tuicCustomCertFile', '#tuicCustomKeyFile'
  );

  $('#createPresetHy2Btn').onclick = () => submitQuicPreset(
    'hysteria2', 'Hysteria2', '#createPresetHy2Btn', '#presetHy2Port',
    'hy2CertType', '#hy2LocalCertSelect', '#hy2CustomDomain', '#hy2CustomCertFile', '#hy2CustomKeyFile'
  );

  // 4. 生成 vless-cdn-tls（支持无限创建多个）
  $('#createPresetCdnTlsBtn').onclick = async () => {

    const domain = $('#presetCdnTlsDomain').value.trim();
    if (!domain || /\s/.test(domain)) {
      toast('请填写有效的 CDN 域名 (Host / SNI)', true);
      return;
    }
    if (domain.includes('*')) {
      toast('请填写具体 CDN 子域名（如 cdn.example.com），不能包含通配符 *', true);
      return;
    }

    const portRaw = $('#presetCdnTlsPort').value.trim();
    let port = 0;
    if (portRaw !== '') {
      if (!/^\d+$/.test(portRaw)) {
        toast('监听端口必须为 1-65535 的整数', true);
        return;
      }
      port = parseInt(portRaw, 10);
      if (port < 1 || port > 65535) {
        toast('监听端口必须在 1-65535 之间', true);
        return;
      }
    }

    let wsPath = $('#presetCdnTlsPath').value.trim();
    if (wsPath && !wsPath.startsWith('/')) {
      wsPath = '/' + wsPath;
    }

    const checked = document.querySelector('input[name="cdnTlsCertType"]:checked');
    const certType = checked ? checked.value : 'self_signed';
    let certFile = '';
    let keyFile = '';

    if (certType === 'local_acme') {
      const selVal = $('#cdnTlsLocalCertSelect').value;
      if (!selVal) {
        toast('请选择一个本地证书', true);
        return;
      }
      try {
        const cObj = JSON.parse(selVal);
        certFile = cObj.cert || cObj.cert_file || '';
        keyFile = cObj.key || cObj.key_file || '';
      } catch(e) {}
      if (!certFile || !keyFile) {
        toast('所选本地证书缺少有效路径，请重新选择', true);
        return;
      }
    } else if (certType === 'custom') {
      certFile = $('#cdnTlsCustomCertFile').value.trim();
      keyFile = $('#cdnTlsCustomKeyFile').value.trim();
      if (!certFile || !keyFile) {
        toast('请填写完整的证书文件路径与私钥文件路径', true);
        return;
      }
    }

    const btn = $('#createPresetCdnTlsBtn');
    const origText = btn.textContent;
    btn.disabled = true;
    btn.textContent = '正在创建...';

    try {
      const res = await api('/api/node/create_preset', {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({
          preset: 'vless_cdn_tls',
          domain: domain,
          port: port,
          ws_path: wsPath,
          cert_type: certType,
          cert_file: certFile,
          key_file: keyFile
        })
      });
      toast(res.message || '节点创建成功！');
      closeModal('addNodePresetModal');
      poll();
    } catch(e) {
      toast('创建失败: ' + e.message, true);
    } finally {
      btn.disabled = false;
      btn.textContent = origText;
    }
  };
}

function initCertEvents() {
  const modal = $('#certModal');
  if (!modal) return;

  function switchCertTab(tab) {
    if (tab === 'list') {
      $('#tabBtnCertList').classList.add('active');
      $('#tabBtnCertList').style.borderColor = 'var(--accent)';
      $('#tabBtnCertApply').classList.remove('active');
      $('#tabBtnCertApply').style.borderColor = 'var(--line)';
      $('#tabContentCertList').style.display = 'block';
      $('#tabContentCertApply').style.display = 'none';
      loadCerts();
    } else {
      $('#tabBtnCertApply').classList.add('active');
      $('#tabBtnCertApply').style.borderColor = 'var(--accent)';
      $('#tabBtnCertList').classList.remove('active');
      $('#tabBtnCertList').style.borderColor = 'var(--line)';
      $('#tabContentCertApply').style.display = 'block';
      $('#tabContentCertList').style.display = 'none';
    }
  }

  $('#tabBtnCertList').onclick = () => switchCertTab('list');
  $('#tabBtnCertApply').onclick = () => switchCertTab('apply');

  document.querySelectorAll('input[name="applyCertMode"]').forEach(radio => {
    radio.onchange = () => {
      const isCF = radio.value === 'cloudflare';
      $('#applyCFBox').style.display = isCF ? 'flex' : 'none';
      $('#applySelfBox').style.display = isCF ? 'none' : 'flex';
    };
  });

  $('#certBtn').onclick = () => {
    openModal('certModal');
    switchCertTab('list');
  };

  async function loadCerts() {
    const container = $('#certListContainer');
    container.innerHTML = '<div style="text-align:center;color:var(--dim);padding:24px 0">正在加载证书...</div>';
    try {
      const res = await api('/api/certs');
      const certs = (res && res.certs) || [];
      $('#certCountBadge').textContent = certs.length;

      if (!certs.length) {
        container.innerHTML = '<div style="text-align:center;color:var(--dim);padding:28px 0;background:var(--surface-2);border-radius:6px;border:1px dashed var(--line);font-size:12px">暂无本地证书，请点击上方「申请证书」添加</div>';
        return;
      }

      container.innerHTML = certs.map(c => {
        const isAcme = c.type === 'acme';
        const typeBadge = isAcme
          ? '<span style="background:rgba(31,111,235,0.15);color:var(--accent);font-size:11px;padding:2px 6px;border-radius:4px;font-weight:600">Let\'s Encrypt / CF DNS</span>'
          : '<span style="background:rgba(139,148,158,0.15);color:var(--dim);font-size:11px;padding:2px 6px;border-radius:4px;font-weight:600">自签证书</span>';

        let expireBadge = '';
        if (c.is_valid) {
          expireBadge = '<span style="color:var(--ok);font-size:11px;font-weight:600">剩余 ' + c.days_left + ' 天</span>';
        } else {
          expireBadge = '<span style="color:var(--bad);font-size:11px;font-weight:600">已过期</span>';
        }

        const issuerText = c.issuer ? ('颁发机构: ' + esc(c.issuer)) : '';
        const expireDateText = c.not_after ? ('到期: ' + esc(c.not_after)) : '';

        return '<div style="background:var(--card);border:1px solid var(--line);border-radius:6px;padding:12px 14px;display:flex;flex-direction:column;gap:8px">'
          + '<div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap">'
          +   '<div style="display:flex;align-items:center;gap:8px">'
          +     '<span style="font-weight:600;font-size:13px;color:var(--text)">' + esc(c.domain) + '</span>'
          +     typeBadge
          +   '</div>'
          +   '<div style="display:flex;align-items:center;gap:10px">'
          +     expireBadge
          +     '<button class="icon danger" data-del-cert-domain="' + esc(c.domain) + '" data-del-cert-type="' + esc(c.type) + '" title="删除此证书" style="padding:2px">' + ICON.trash + '</button>'
          +   '</div>'
          + '</div>'
          + (issuerText || expireDateText ? ('<div style="font-size:11px;color:var(--dim);display:flex;gap:12px;flex-wrap:wrap">' + (issuerText ? '<span>' + issuerText + '</span>' : '') + (expireDateText ? '<span>' + expireDateText + '</span>' : '') + '</div>') : '')
          + '<div style="display:grid;grid-template-columns:1fr 1fr;gap:8px;background:var(--surface-2);border-radius:4px;padding:8px 10px;font-size:11px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace">'
          +   '<div style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="' + esc(c.cert_path) + '">'
          +     '<span style="color:var(--dim)">证书: </span>'
          +     '<span style="color:var(--text)">' + esc(c.cert_path) + '</span>'
          +   '</div>'
          +   '<div style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="' + esc(c.key_path) + '">'
          +     '<span style="color:var(--dim)">私钥: </span>'
          +     '<span style="color:var(--text)">' + esc(c.key_path) + '</span>'
          +   '</div>'
          + '</div>'
          + '<div style="display:flex;justify-content:flex-end;gap:8px">'
          +   '<button type="button" class="chip-btn" data-copy-val="' + esc(c.cert_path) + '" style="font-size:11px;padding:2px 8px">复制证书路径</button>'
          +   '<button type="button" class="chip-btn" data-copy-val="' + esc(c.key_path) + '" style="font-size:11px;padding:2px 8px">复制私钥路径</button>'
          + '</div>'
          + '</div>';
      }).join('');
    } catch(err) {
      container.innerHTML = '<div style="color:var(--bad);text-align:center;padding:20px 0;font-size:12px">加载证书失败: ' + esc(err.message) + '</div>';
    }
  }

  $('#certListContainer').onclick = async e => {
    const copyBtn = e.target.closest('[data-copy-val]');
    if (copyBtn) {
      const val = copyBtn.dataset.copyVal;
      await copy(val, '已复制路径');
      return;
    }

    const delBtn = e.target.closest('[data-del-cert-domain]');
    if (delBtn) {
      const domain = delBtn.dataset.delCertDomain;
      const type = delBtn.dataset.delCertType;
      if (!confirm('确定删除域名「' + domain + '」的证书吗？')) return;
      try {
        await api('/api/cert/delete', {
          method: 'POST',
          headers: {'Content-Type': 'application/json'},
          body: JSON.stringify({ domain: domain, type: type })
        });
        toast('证书已删除');
        loadCerts();
      } catch(err) {
        toast('删除失败: ' + err.message, true);
      }
    }
  };

  $('#submitApplyCertBtn').onclick = async () => {
    const checked = document.querySelector('input[name="applyCertMode"]:checked');
    const mode = checked ? checked.value : 'cloudflare';
    let domain = '';
    let token = '';
    let force = false;

    if (mode === 'cloudflare') {
      domain = $('#inputCertDomain').value.trim();
      token = $('#inputCertToken').value.trim();
      force = $('#inputCertForce').checked;
      if (!domain) {
        toast('请填写申请域名', true);
        return;
      }
      if (!token) {
        toast('请填写 Cloudflare API Token', true);
        return;
      }
    } else {
      domain = $('#inputSelfDomain').value.trim() || 'apple.com';
    }

    const btn = $('#submitApplyCertBtn');
    const origText = btn.textContent;
    btn.disabled = true;
    btn.textContent = mode === 'cloudflare' ? '正在申请证书 (约需 10-30 秒)...' : '正在生成自签证书...';

    try {
      const res = await api('/api/cert/apply', {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({
          mode: mode,
          domain: domain,
          token: token,
          force: force
        })
      });
      toast(res.message || '证书签发成功！');
      if (mode === 'cloudflare') {
        $('#inputCertDomain').value = '';
      }
      switchCertTab('list');
    } catch(err) {
      toast('申请证书失败: ' + err.message, true);
    } finally {
      btn.disabled = false;
      btn.textContent = origText;
    }
  };
}

let initialBasePath = '';
let settingsGatewayEnabled = false;
let settingsActualPort = 0;
let settingsPanelMode = 'sing-box';

function syncSettingsDynamicLoopbackUI(){
  const cb = $('#setDynamicLoopback');
  const fixedGroup = $('#setFixedPortGroup');
  const runtimeHint = $('#setDynamicLoopbackRuntimeHint');
  if(!cb) return;
  const isDyn = !!cb.checked;
  const hideFixedWeb = isDyn && settingsGatewayEnabled;
  if(fixedGroup) fixedGroup.style.display = hideFixedWeb ? 'none' : 'block';
  if(runtimeHint){
    if(hideFixedWeb){
      runtimeHint.style.display = 'block';
      runtimeHint.textContent = settingsActualPort > 0
        ? ('当前 Web 面板由动态回环托管：127.0.0.1:' + settingsActualPort + '（通过隧道/反代网关访问）')
        : '保存后 Web 面板与 vless-argo 节点将自动切换为 127.0.0.1:0 动态回环端口';
    } else if(isDyn){
      runtimeHint.style.display = 'block';
      runtimeHint.textContent = '当前未开启隧道网关，Web 面板仍保留下方固定端口供直连访问；vless-argo 隧道节点将使用动态回环端口。';
    } else {
      runtimeHint.style.display = 'none';
    }
  }
  if(!isDyn && (!$('#setPort').value.trim() || $('#setPort').value.trim() === '0')){
    $('#setPort').value = '43322';
  }
}

if($('#setDynamicLoopback')){
  $('#setDynamicLoopback').onchange = () => syncSettingsDynamicLoopbackUI();
}

$('#settingsBtn').onclick = async () => {
  openModal('settingsModal');
  $('#setPw').value = '';
  try{
    const s = await api('/api/settings');
    initialBasePath = (s.base_path || '').replace(/^\/+|\/+$/g, '');
    settingsGatewayEnabled = !!(s.gateway_enabled || (s.tunnel && s.tunnel.enabled));
    settingsActualPort = Number(s.actual_port || 0);
    settingsPanelMode = s.panel_mode || 'sing-box';

    $('#setPath').value = initialBasePath;
    $('#setPort').value = (s.port && s.port > 0) ? s.port : (s.dynamic_loopback && settingsGatewayEnabled ? '' : (s.actual_port || 43322));
    $('#setListen').value = (s.listen_addr === '127.0.0.1') ? '127.0.0.1' : '0.0.0.0';
    $('#setPanelUrl').value = s.panel_url || '';
    $('#setSSLEnabled').checked = !!s.ssl_enabled;
    $('#sslConfigBox').style.display = s.ssl_enabled ? 'block' : 'none';
    $('#setSSLDomain').value = s.ssl_domain || '';
    $('#setSSLKey').value = s.ssl_key || '';
    $('#setSSLCert').value = s.ssl_cert || '';

    const dlCb = $('#setDynamicLoopback');
    const dlLabel = $('#setDynamicLoopbackLabel');
    const dlDesc = $('#setDynamicLoopbackDesc');
    if(dlCb){
      if(settingsPanelMode === 's-ui'){
        dlCb.checked = false;
        dlCb.disabled = true;
        if(dlLabel) dlLabel.style.cursor = 'not-allowed';
        if(dlDesc) dlDesc.textContent = '当前为 s-ui 独立面板模式，动态回环端口仅适用于内嵌 sing-box 单核模式。';
      } else {
        dlCb.disabled = false;
        dlCb.checked = !!s.dynamic_loopback;
        if(dlLabel) dlLabel.style.cursor = 'pointer';
        if(dlDesc) dlDesc.textContent = '💡 内部端口紧张的机器（如 serv00）建议开启。开启后将统一接管隧道/反代模式下的 Web 面板端口与内嵌 sing-box 隧道回源节点 (vless-argo) 端口。';
      }
      syncSettingsDynamicLoopbackUI();
    }
  }catch(e){}
};

$('#saveSettingsBtn').onclick = async e => {
  const pw = $('#setPw').value.trim();
  const currentInputPath = $('#setPath').value.trim().replace(/^\/+|\/+$/g, '');
  const body = {};

  if(pw) body.password = pw;
  if(currentInputPath !== initialBasePath) {
    if(!confirm('⚠️ 警告：检测到您修改了【访问路径】！\n\n修改路径会导致当前面板 URL 立即变更！\n若您正在使用域名或反向代理网关/隧道，请确保反向代理规则已同步修改，否则会导致 404 无法访问！\n\n确定要保存新的访问路径吗？')){
      return;
    }
    body.base_path = currentInputPath;
  }

  const dlCb = $('#setDynamicLoopback');
  const isDyn = !!(dlCb && !dlCb.disabled && dlCb.checked);
  if(settingsPanelMode !== 's-ui' && dlCb){
    body.dynamic_loopback = isDyn;
  }

  e.target.disabled = true;
  if(!(isDyn && settingsGatewayEnabled)){
    const port = parseInt($('#setPort').value.trim(), 10);
    if(port) body.port = port;
    body.listen_addr = $('#setListen').value;
  }
  body.panel_url = $('#setPanelUrl').value.trim();
  body.ssl_enabled = $('#setSSLEnabled').checked;
  body.ssl_domain = $('#setSSLDomain').value.trim();
  body.ssl_key = $('#setSSLKey').value.trim();
  body.ssl_cert = $('#setSSLCert').value.trim();
  try{
    await api('/api/settings', {
      method:'POST',
      headers:{'Content-Type':'application/json'},
      body: JSON.stringify(body),
    });
    toast('设置已保存');
    closeModal('settingsModal');
    poll();
    if(body.base_path !== undefined && body.base_path !== initialBasePath) {
      setTimeout(() => {
        const bp = (body.base_path ? '/' + body.base_path : '') + '/';
        location.href = location.origin + bp;
      }, 1000);
      return;
    }
    if(body.ssl_enabled && location.protocol === 'http:'){
      setTimeout(() => {
        const host = body.ssl_domain || location.hostname;
        const p = body.port || location.port;
        const bp = (currentInputPath ? '/' + currentInputPath : '') + '/';
        location.href = 'https://' + host + (p && p != 443 ? ':' + p : '') + bp;
      }, 1200);
    }
  }catch(err){ toast(err.message, true); }
  e.target.disabled = false;
};

$('#checkUpdateBtn').onclick = async e => {
  e.target.disabled = true;
  const box = $('#updateInfoBox');
  box.style.display = 'block';
  box.innerHTML = '<span style="color:var(--dim)">正在连接 GitHub 检查最新版本...</span>';
  try{
    const st = await api('/api/update/check');
    $('#updateCurVer').textContent = '当前版本: ' + (st.current || 'dev');
    if(st.has_update){
      box.innerHTML = '<div style="color:var(--ok);font-weight:600;margin-bottom:4px">发现新版本: ' + esc(st.latest) + '</div>'
        + '<div style="color:var(--dim);margin-bottom:8px;max-height:80px;overflow-y:auto;white-space:pre-wrap">' + esc(st.notes || '暂无更新日志') + '</div>'
        + '<button class="primary" id="applyUpdateBtn" style="font-size:12px;padding:4px 10px">立即一键更新</button>';
      $('#applyUpdateBtn').onclick = async btn => {
        btn.target.disabled = true;
        btn.target.textContent = '正在启动更新...';
        try{
          await api('/api/update/apply', {method:'POST'});
          const pollTimer = setInterval(async () => {
            try {
              const u = await api('/api/update/status');
              if(!u.running && u.status === 'idle') return;
              if(u.status === 'downloading') {
                btn.target.textContent = '下载中: ' + u.progress + '% (' + (u.speed || '计算中...') + ')';
              } else if(u.status === 'verifying') {
                btn.target.textContent = '正在校验包...';
              } else if(u.status === 'extracting' || u.status === 'installing') {
                btn.target.textContent = u.message || '正在静默安装部署...';
              } else if(u.status === 'restarting') {
                clearInterval(pollTimer);
                btn.target.textContent = '正在重启服务...';
                toast('更新完成，服务正在重启...');
                setTimeout(() => location.reload(), 4000);
              } else if(u.status === 'error') {
                clearInterval(pollTimer);
                toast('更新失败: ' + (u.error || u.message || '未知错误'), true);
                btn.target.disabled = false;
                btn.target.textContent = '重试一键更新';
              }
            } catch(e) {
              clearInterval(pollTimer);
              toast('服务已交由底层独立任务执行静默更新与重启，约 15 秒后自动恢复...');
              let countdown = 15;
              btn.target.textContent = '正在重启并上线 (' + countdown + 's)...';
              const cdTimer = setInterval(() => {
                countdown--;
                if(countdown > 0) {
                  btn.target.textContent = '正在重启并上线 (' + countdown + 's)...';
                } else {
                  clearInterval(cdTimer);
                  location.reload();
                }
              }, 1000);
            }
          }, 1000);
        }catch(err){
          toast('启动更新失败: ' + err.message, true);
          btn.target.disabled = false;
          btn.target.textContent = '立即一键更新';
        }
      };
    } else {
      box.innerHTML = '<span style="color:var(--ok)">✓ 当前已是最新版本 (' + esc(st.latest || st.current) + ')</span>';
    }
  }catch(err){
    box.innerHTML = '<span style="color:var(--danger)">✗ 检查更新失败: ' + esc(err.message) + '</span>';
  }
  e.target.disabled = false;
};

// ---- 添加自定义出口（直接粘贴完整 sing-box 支持的协议节点） ----
function parseNodePreview(raw){
  raw = (raw || '').trim();
  const box = $('#csNodePreview');
  if(!raw){
    box.style.display = 'none';
    return null;
  }
  let proto = 'SOCKS5';
  let host = '-';
  let port = '-';
  let remark = '-';
  let auth = '无';

  if(raw.startsWith('{') || raw.startsWith('[')){
    try {
      let obj = JSON.parse(raw);
      if(Array.isArray(obj)) obj = obj[0] || {};
      if(obj.outbounds && Array.isArray(obj.outbounds)) obj = obj.outbounds[0] || {};
      const t = (obj.type || '').toLowerCase();
      if(t === 'tuic'){
        proto = 'TUIC';
        host = obj.server || '-';
        port = obj.server_port || 443;
        remark = obj.tag || host;
        auth = obj.uuid ? ('UUID: ' + esc(obj.uuid)) : '无';
      } else if(t === 'hysteria2' || t === 'hy2'){
        proto = 'Hysteria2';
        host = obj.server || '-';
        port = obj.server_port || 443;
        remark = obj.tag || host;
        auth = '密码认证';
      } else if(t === 'vless'){
        proto = 'VLESS';
        host = obj.server || '-';
        port = obj.server_port || 443;
        remark = obj.tag || host;
        auth = obj.uuid ? ('UUID: ' + esc(obj.uuid)) : '无';
      } else if(t === 'vmess'){
        proto = 'VMess';
        host = obj.server || '-';
        port = obj.server_port || 443;
        remark = obj.tag || host;
        auth = obj.uuid ? ('UUID: ' + esc(obj.uuid)) : '无';
      } else if(t === 'trojan'){
        proto = 'Trojan';
        host = obj.server || '-';
        port = obj.server_port || 443;
        remark = obj.tag || host;
        auth = '密码认证';
      } else if(t === 'shadowsocks' || t === 'ss'){
        proto = 'Shadowsocks';
        host = obj.server || '-';
        port = obj.server_port || 8388;
        remark = obj.tag || host;
        auth = obj.method ? ('加密: ' + esc(obj.method)) : '密码认证';
      } else if(t === 'wireguard'){
        proto = 'WireGuard';
        host = obj.server || 'engage.cloudflareclient.com';
        port = obj.server_port || 2408;
        remark = obj.tag || 'WARP WireGuard';
        auth = '私钥认证';
      } else if(t === 'socks' || t === 'socks5'){
        proto = 'SOCKS5';
        host = obj.server || '-';
        port = obj.server_port || 1080;
        remark = obj.tag || host;
        auth = obj.username ? ('用户: ' + esc(obj.username)) : '无';
      } else if(t === 'http'){
        proto = (obj.tls && obj.tls.enabled) ? 'HTTPS' : 'HTTP';
        host = obj.server || '-';
        port = obj.server_port || (proto === 'HTTPS' ? 443 : 80);
        remark = obj.tag || host;
        auth = obj.username ? ('用户: ' + esc(obj.username)) : '无';
      } else if(t){
        proto = t.toUpperCase();
        host = obj.server || '-';
        port = obj.server_port || '-';
        remark = obj.tag || '-';
      }
    } catch(e){}
  } else if(raw.startsWith('tuic://')){
    proto = 'TUIC';
    try {
      const u = new URL(raw);
      host = u.hostname;
      port = u.port || 443;
      if(u.username) auth = 'UUID: ' + decodeURIComponent(u.username);
      if(u.hash) remark = decodeURIComponent(u.hash.replace(/^#/, ''));
    } catch(e){
      // 容错解析
      const m = raw.match(/tuic:\/\/([^:@]+)(?::([^@]+))?@([^:/?#]+)(?::(\d+))?/i);
      if(m){
        auth = 'UUID: ' + m[1];
        host = m[3];
        port = m[4] || 443;
      }
      if(raw.includes('#')) remark = decodeURIComponent(raw.split('#')[1]);
    }
  } else if(raw.startsWith('hysteria2://') || raw.startsWith('hy2://')){
    proto = 'Hysteria2';
    try {
      const u = new URL(raw);
      host = u.hostname;
      port = u.port || 443;
      auth = '密码认证';
      if(u.hash) remark = decodeURIComponent(u.hash.replace(/^#/, ''));
    } catch(e){
      const m = raw.match(/hy(?:steria)?2:\/\/([^@]+)@([^:/?#]+)(?::(\d+))?/i);
      if(m){
        host = m[2];
        port = m[3] || 443;
        auth = '密码认证';
      }
      if(raw.includes('#')) remark = decodeURIComponent(raw.split('#')[1]);
    }
  } else if(raw.startsWith('vless://')){
    proto = 'VLESS';
    try {
      const u = new URL(raw);
      host = u.hostname;
      port = u.port || 443;
      if(u.username) auth = 'UUID: ' + decodeURIComponent(u.username);
      if(u.hash) remark = decodeURIComponent(u.hash.replace(/^#/, ''));
    } catch(e){
      const m = raw.match(/vless:\/\/([^@]+)@([^:/?#]+)(?::(\d+))?/i);
      if(m){
        auth = 'UUID: ' + m[1];
        host = m[2];
        port = m[3] || 443;
      }
      if(raw.includes('#')) remark = decodeURIComponent(raw.split('#')[1]);
    }
  } else if(raw.startsWith('vmess://')){
    proto = 'VMess';
    try {
      let b64 = raw.replace(/^vmess:\/\//, '');
      if(b64.includes('#')) b64 = b64.split('#')[0];
      const jsonStr = atob(b64.replace(/-/g, '+').replace(/_/g, '/'));
      const v = JSON.parse(jsonStr);
      host = v.add || '-';
      port = v.port || 443;
      remark = v.ps || host;
      if(v.id) auth = 'UUID: ' + v.id;
    } catch(e){}
  } else if(raw.startsWith('trojan://')){
    proto = 'Trojan';
    try {
      const u = new URL(raw);
      host = u.hostname;
      port = u.port || 443;
      auth = '密码认证';
      if(u.hash) remark = decodeURIComponent(u.hash.replace(/^#/, ''));
    } catch(e){
      const m = raw.match(/trojan:\/\/([^@]+)@([^:/?#]+)(?::(\d+))?/i);
      if(m){
        host = m[2];
        port = m[3] || 443;
        auth = '密码认证';
      }
      if(raw.includes('#')) remark = decodeURIComponent(raw.split('#')[1]);
    }
  } else if(raw.startsWith('ss://')){
    proto = 'Shadowsocks';
    try {
      if(raw.includes('@')){
        const u = new URL(raw);
        host = u.hostname;
        port = u.port || 8388;
        if(u.hash) remark = decodeURIComponent(u.hash.replace(/^#/, ''));
        auth = '加密认证';
      } else {
        let body = raw.replace(/^ss:\/\//, '');
        if(body.includes('#')){
          remark = decodeURIComponent(body.split('#')[1]);
          body = body.split('#')[0];
        }
        const dec = atob(body.replace(/-/g, '+').replace(/_/g, '/'));
        if(dec.includes('@')){
          const hp = dec.split('@')[1].split(':');
          host = hp[0];
          port = hp[1] || 8388;
          auth = '加密: ' + dec.split('@')[0].split(':')[0];
        }
      }
    } catch(e){}
  } else if(raw.startsWith('wireguard://')){
    proto = 'WireGuard';
    try {
      const u = new URL(raw);
      host = u.hostname || 'engage.cloudflareclient.com';
      port = u.port || 2408;
      if(u.hash) remark = decodeURIComponent(u.hash.replace(/^#/, ''));
      auth = '私钥认证';
    } catch(e){ host = 'engage.cloudflareclient.com'; port = 2408; }
  } else if(raw.startsWith('socks5://') || raw.startsWith('socks://')){
    proto = 'SOCKS5';
    try {
      const u = new URL(raw);
      host = u.hostname;
      port = u.port || 1080;
      if(u.username) auth = '用户: ' + decodeURIComponent(u.username);
      if(u.hash) remark = decodeURIComponent(u.hash.replace(/^#/, ''));
    } catch(e){}
  } else if(raw.startsWith('https://') || raw.startsWith('http://')){
    proto = raw.startsWith('https://') ? 'HTTPS' : 'HTTP';
    try {
      const u = new URL(raw);
      host = u.hostname;
      port = u.port || (proto === 'HTTPS' ? 443 : 80);
      if(u.username) auth = '用户: ' + decodeURIComponent(u.username);
      if(u.hash) remark = decodeURIComponent(u.hash.replace(/^#/, ''));
    } catch(e){}
  } else {
    const parts = raw.split(':');
    if(parts.length >= 2){
      host = parts[0];
      port = parts[1];
      if(port === '443') proto = 'HTTPS';
      if(parts.length >= 4) auth = '用户: ' + parts[2];
    }
  }

  box.style.display = 'block';
  const badge = $('#csParsedProtoBadge');
  badge.textContent = proto;
  if(proto === 'TUIC') badge.style.background = '#8a63d2';
  else if(proto === 'Hysteria2') badge.style.background = '#ea4aaa';
  else if(proto === 'VLESS') badge.style.background = '#00bcd4';
  else if(proto === 'VMess') badge.style.background = '#ff9800';
  else if(proto === 'Trojan') badge.style.background = '#f85149';
  else if(proto === 'Shadowsocks') badge.style.background = '#6e7681';
  else if(proto === 'WireGuard') badge.style.background = '#0969da';
  else if(proto === 'HTTPS') badge.style.background = '#2ea043';
  else if(proto === 'HTTP') badge.style.background = '#d29922';
  else badge.style.background = '#1f6feb';

  $('#csParsedHost').textContent = host;
  $('#csParsedPort').textContent = port;
  $('#csParsedRemark').textContent = remark || host;
  $('#csParsedAuth').textContent = auth;

  return { proto, host, port, remark };
}

$('#openCustomExitModalBtn').onclick = () => {
  $('#csNodeText').value = '';
  $('#csNodePreview').style.display = 'none';
  $('#csTestResult').innerHTML = '';
  openModal('customExitModal');
};

$('#csNodeText').oninput = () => {
  parseNodePreview($('#csNodeText').value);
};

$('#csTestBtn').onclick = async e => {
  const content = $('#csNodeText').value.trim();
  if(!content){ toast('请先粘贴节点配置', true); return; }
  e.target.disabled = true;
  $('#csTestResult').innerHTML = '<span style="color:var(--dim)">正在测试节点连通性...</span>';
  try{
    const res = await api('/api/custom/socks/test', {
      method:'POST',
      headers:{'Content-Type':'application/json'},
      body: JSON.stringify({ content: content })
    });
    const p = (res.protocol || 'socks5').toUpperCase();
    $('#csTestResult').innerHTML = '<span style="color:var(--ok)">✓ 连通成功！出口 IP: ' + esc(res.exit_ip) + ' (' + res.ping + ' ms) [' + esc(p) + ']</span>';
  }catch(err){
    $('#csTestResult').innerHTML = '<span style="color:var(--danger)">✗ 测试失败: ' + esc(err.message) + '</span>';
  }
  e.target.disabled = false;
};

$('#saveCustomExitBtn').onclick = async e => {
  const content = $('#csNodeText').value.trim();
  if(!content){ toast('请粘贴 sing-box 节点配置', true); return; }
  e.target.disabled = true;
  try{
    await api('/api/custom/socks/add', {
      method:'POST',
      headers:{'Content-Type':'application/json'},
      body: JSON.stringify({ content: content })
    });
    toast('自定义出口已成功添加并启用');
    closeModal('customExitModal');
    poll();
  }catch(err){ toast(err.message, true); }
  e.target.disabled = false;
};

// ---- 订阅源管理相关 ----
function switchSrcTab(tab){
  const isUrl = tab === 'url';
  $('#tabSrcUrlBtn').classList.toggle('active', isUrl);
  $('#tabSrcBatchBtn').classList.toggle('active', !isUrl);
  $('#srcUrlView').style.display = isUrl ? 'block' : 'none';
  $('#srcBatchView').style.display = isUrl ? 'none' : 'block';
}
$('#tabSrcUrlBtn').onclick = () => switchSrcTab('url');
$('#tabSrcBatchBtn').onclick = () => switchSrcTab('batch');

$('#openCustomSourceModalBtn').onclick = () => {
  $('#srcName').value = '';
  $('#srcURL').value = '';
  $('#srcBatchName').value = '';
  $('#srcBatchContent').value = '';
  switchSrcTab('url');
  openModal('customSourceModal');
  loadSourcesList();
};

$('#addSourceBtn').onclick = async e => {
  const name = $('#srcName').value.trim();
  const url = $('#srcURL').value.trim();
  if(!url){ toast('请填写订阅链接', true); return; }
  e.target.disabled = true;
  try{
    const res = await api('/api/custom/source/add', {
      method:'POST',
      headers:{'Content-Type':'application/json'},
      body: JSON.stringify({name: name, url: url}),
    });
    toast('订阅源添加成功，解析 ' + res.count + ' 个节点');
    $('#srcName').value = '';
    $('#srcURL').value = '';
    loadSourcesList();
  }catch(err){ toast(err.message, true); }
  e.target.disabled = false;
};

$('#addBatchSourceBtn').onclick = async e => {
  const name = $('#srcBatchName').value.trim();
  const content = $('#srcBatchContent').value.trim();
  if(!content){ toast('请粘贴批量节点或订阅内容', true); return; }
  e.target.disabled = true;
  try{
    const res = await api('/api/custom/source/add', {
      method:'POST',
      headers:{'Content-Type':'application/json'},
      body: JSON.stringify({name: name, content: content}),
    });
    toast('批量导入成功！已保存为订阅源，包含 ' + res.count + ' 个节点');
    $('#srcBatchName').value = '';
    $('#srcBatchContent').value = '';
    switchSrcTab('url');
    loadSourcesList();
  }catch(err){ toast(err.message, true); }
  e.target.disabled = false;
};

async function loadSourcesList(){
  const box = $('#sourcesContainer');
  try{
    const list = await api('/api/custom/source/list');
    allSourcesList = list || [];
    renderSourceTabs();
    if(!list || !list.length){
      box.innerHTML = '<div style="color:var(--dim);font-size:12px;text-align:center;padding:12px">暂无订阅源，请在上方添加在线订阅或批量导入节点</div>';
      return;
    }
    box.innerHTML = list.map(s => {
      const typeBadge = s.is_builtin
        ? '<span style="background:var(--ok-solid);color:#fff;font-size:10px;padding:2px 6px;border-radius:3px;font-weight:600;flex-shrink:0">系统内置</span>'
        : (s.is_preset
          ? '<span style="background:#0969da;color:#fff;font-size:10px;padding:2px 6px;border-radius:3px;font-weight:600;flex-shrink:0">预置主流源</span>'
          : (s.type === 'batch'
            ? '<span style="background:#8957e5;color:#fff;font-size:10px;padding:2px 6px;border-radius:3px;font-weight:600;flex-shrink:0">本地批量</span>'
            : '<span style="background:#1f6feb;color:#fff;font-size:10px;padding:2px 6px;border-radius:3px;font-weight:600;flex-shrink:0">在线订阅</span>'));
      
      const isWarp = s.type === 'warp' || s.id === 'preset-warp';
      const isConfigured = isWarp ? (s.count > 0) : (!!s.url || s.count > 0);
      const isEn = s.enabled !== false;
      let statusBadge = '';
      if(isWarp){
        if(s.count > 0){
          statusBadge = isEn
            ? '<span style="background:var(--ok-soft);color:var(--ok);border:1px solid var(--ok-line);font-size:10px;padding:2px 6px;border-radius:3px;font-weight:600;flex-shrink:0">已就绪</span>'
            : '<span style="background:var(--bad-soft);color:var(--bad);border:1px solid var(--bad-line);font-size:10px;padding:2px 6px;border-radius:3px;font-weight:600;flex-shrink:0">已禁用</span>';
        } else {
          statusBadge = '<span style="background:rgba(139,148,158,.15);color:#8b949e;border:1px solid rgba(139,148,158,.3);font-size:10px;padding:2px 6px;border-radius:3px;font-weight:600;flex-shrink:0">未创建账号</span>';
        }
      } else if(!isConfigured && !s.is_builtin){
        statusBadge = '<span style="background:var(--warn-soft);color:var(--warn);border:1px solid var(--warn-line);font-size:10px;padding:2px 6px;border-radius:3px;font-weight:600;flex-shrink:0">待配置链接</span>';
      } else {
        statusBadge = isEn
          ? '<span style="background:var(--ok-soft);color:var(--ok);border:1px solid var(--ok-line);font-size:10px;padding:2px 6px;border-radius:3px;font-weight:600;flex-shrink:0">已启用</span>'
          : '<span style="background:var(--bad-soft);color:var(--bad);border:1px solid var(--bad-line);font-size:10px;padding:2px 6px;border-radius:3px;font-weight:600;flex-shrink:0">已禁用</span>';
      }

      const toggleBtn = isEn
        ? '<button class="chip-btn danger" data-toggle-src="' + esc(s.id) + '" title="点击禁用此源（节点将从家宽/机房池移除）">禁用</button>'
        : '<button class="chip-btn" style="background:var(--ok-solid);color:#fff" data-toggle-src="' + esc(s.id) + '" title="点击启用此源（节点将加入家宽/机房池）">启用</button>';

      let actBtns = '';
      if(s.is_builtin){
        actBtns = toggleBtn + '<button class="chip-btn" data-refresh-src="' + esc(s.id) + '" title="立即刷新官方节点数据">' + ICON.redo + ' 刷新节点池</button>';
      } else if(isWarp){
        actBtns = '<button class="chip-btn" style="background:#0969da;color:#fff;border-color:#0969da" data-gen-warp="1" title="调用 Cloudflare 官方 API 为本机直接免费申请 WireGuard 账号并生成节点">⚡ 申请/重建 WARP</button>'
          + (s.count > 0 ? toggleBtn : '')
          + (s.count > 0 ? ('<button class="icon danger" data-del-src="' + esc(s.id) + '" title="清空 WARP 账号与节点">' + ICON.trash + '</button>') : '');
      } else {
        const editBtn = '<button class="chip-btn" data-edit-url="' + esc(s.id) + '" data-name="' + esc(s.name) + '" data-url="' + esc(s.url || '') + '" title="填入或修改此源的订阅链接">' + (isConfigured ? '修改链接' : '配置链接') + '</button>';
        const refreshBtn = isConfigured ? ('<button class="icon" data-refresh-src="' + esc(s.id) + '" title="立即拉取更新源节点">' + ICON.redo + '</button>') : '';
        const delBtn = s.is_preset
          ? (isConfigured ? ('<button class="icon danger" data-del-src="' + esc(s.id) + '" title="清空此预置源节点与链接">' + ICON.trash + '</button>') : '')
          : ('<button class="icon danger" data-del-src="' + esc(s.id) + '" title="删除此源">' + ICON.trash + '</button>');
        actBtns = editBtn + (isConfigured ? toggleBtn : '') + refreshBtn + delBtn;
      }

      const timeStr = s.updated_at ? (' · 上次更新: ' + new Date(s.updated_at).toLocaleTimeString()) : '';
      let nodeCounts = '';
      if(s.is_builtin){
        nodeCounts = s.count + ' 个节点 (全部为 🏠 家宽)' + timeStr;
      } else if(isWarp){
        nodeCounts = s.count > 0
          ? (s.count + ' 个节点 (全部为 🏢 机房) · 已就绪' + timeStr)
          : '本机尚未创建 WARP 账号，点击右侧「申请 WARP」即可一键生成原生出口';
      } else if(!isConfigured){
        nodeCounts = '尚未配置订阅链接，请点击右侧「配置链接」填入';
      } else {
        nodeCounts = s.count + ' 个节点 (🏠 家宽: ' + (s.residential_count || 0) + ' · 🏢 机房: ' + (s.datacenter_count || 0) + ')' + timeStr;
      }

      const displayUrl = isWarp 
        ? (s.count > 0 ? 'Cloudflare 官方 WireGuard 原生出口 · 本机专属账户' : '无需订阅链接 · 本机原生创建') 
        : (s.url ? s.url : '待填入订阅链接 (点击配置链接)');


      return '<div style="background:var(--surface-2);border:1px solid var(--line);border-radius:6px;padding:10px 14px;display:flex;align-items:center;justify-content:space-between;gap:12px">'
        + '<div style="min-width:0;flex:1">'
        +   '<div style="font-weight:600;font-size:13px;display:flex;align-items:center;gap:6px;white-space:nowrap;overflow:hidden">' 
        +     '<span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:200px" title="' + esc(s.name) + '">' + esc(s.name) + '</span>'
        +     typeBadge + ' ' + statusBadge
        +   '</div>'
        +   '<div style="font-size:11px;color:var(--dim);margin-top:3px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' + esc(nodeCounts) + '</div>'
        +   '<div style="font-size:11px;color:var(--dim);margin-top:2px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="' + esc(displayUrl) + '">' + esc(displayUrl) + '</div>'
        + '</div>'
        + '<div style="display:flex;gap:6px;align-items:center;flex-shrink:0">'
        +   actBtns
        + '</div>'
        + '</div>';
    }).join('');
  }catch(err){ box.innerHTML = '<div style="color:var(--danger)">加载失败: ' + esc(err.message) + '</div>'; }
}


$('#sourcesContainer').onchange = async e => {
  const sel = e.target.closest('.source-auto-select');
  if(sel){
    const id = sel.dataset.srcId;
    const val = parseInt(sel.value, 10);
    const autoUpdate = val > 0;
    const interval = autoUpdate ? val : 60;
    try{
      await api('/api/custom/source/settings', {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({id: id, auto_update: autoUpdate, update_interval_m: interval})
      });
      toast(autoUpdate ? ('已设置自动更新: ' + sel.options[sel.selectedIndex].text) : '已关闭该源自动更新');
    }catch(err){ toast('设置失败: ' + err.message, true); }
  }
};

$('#sourcesContainer').onclick = async e => {
  const genWarp = e.target.closest('[data-gen-warp]');
  if(genWarp){
    genWarp.disabled = true;
    genWarp.textContent = '申请中…';
    try{
      toast('正在向 Cloudflare 官方免费申请原生 WARP WireGuard 账号…');
      const res = await api('/api/custom/warp/generate', {method:'POST'});
      toast(res.message || 'WARP 账号创建成功！');
      loadSourcesList();
      poll();
    }catch(err){ toast('申请失败: ' + err.message, true); }
    genWarp.disabled = false;
    genWarp.textContent = '⚡ 申请/重建 WARP';
    return;
  }

  const editUrl = e.target.closest('[data-edit-url]');
  if(editUrl){
    const id = editUrl.dataset.editUrl;
    const name = editUrl.dataset.name;
    const oldUrl = editUrl.dataset.url || '';
    const newUrl = prompt('请输入「' + name + '」的订阅/节点链接 (留空则清空该源):', oldUrl);
    if(newUrl === null) return;
    try{
      toast('正在更新并解析拉取节点…');
      await api('/api/custom/source/settings', {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({id: id, url: newUrl.trim()})
      });
      toast('「' + name + '」订阅更新成功！');
      loadSourcesList();
      poll();
    }catch(err){ toast('配置失败: ' + err.message, true); }
    return;
  }

  const tog = e.target.closest('[data-toggle-src]');
  if(tog){
    const id = tog.dataset.toggleSrc;
    tog.disabled = true;
    try{
      const res = await api('/api/custom/source/toggle?id=' + encodeURIComponent(id), {method:'POST'});
      toast(res.enabled ? '已启用该源，节点已分类加入家宽/机房池' : '已禁用该源，节点已从池中移出');
      loadSourcesList();
    }catch(err){ toast(err.message, true); }
    tog.disabled = false;
    return;
  }

  const ref = e.target.closest('[data-refresh-src]');
  if(ref){
    const id = ref.dataset.refreshSrc;
    try{
      const res = await api('/api/custom/source/refresh?id=' + encodeURIComponent(id), {method:'POST'});
      toast('源已手动拉取更新，当前 ' + res.count + ' 个节点');
      loadSourcesList();
    }catch(err){ toast(err.message, true); }
    return;
  }

  const del = e.target.closest('[data-del-src]');
  if(del){
    if(!confirm('确定重置或删除此源？')) return;
    const id = del.dataset.delSrc;
    try{
      await api('/api/custom/source/delete?id=' + encodeURIComponent(id), {method:'POST'});
      toast('已操作完成');
      loadSourcesList();
    }catch(err){ toast(err.message, true); }
    return;
  }
};

// 系统日志查看交互
let curLogSource = 'sout';
async function loadLogs(src) {
  if (src) curLogSource = src;
  const box = $('#logContentBox');
  const status = $('#logStatusText');
  const srcName = curLogSource === 'sui' ? 's-ui'
    : (curLogSource === 'sing-box' ? 'sing-box 内核'
    : (curLogSource === 'tunnel' ? 'Cloudflare 隧道' : 'sout 服务'));
  box.textContent = '正在获取 ' + srcName + ' 日志...';
  try {
    const res = await api('/api/logs?source=' + encodeURIComponent(curLogSource) + '&lines=250');
    box.textContent = res.logs || '暂无日志输出';
    status.textContent = '来源: ' + res.source + ' | 已显示最近 ' + (res.lines || 250) + ' 行';
    if ($('#logAutoScroll').checked) {
      box.scrollTop = box.scrollHeight;
    }
  } catch (err) {
    box.textContent = '获取日志失败: ' + err.message;
    status.textContent = '获取失败';
  }
}

$('#viewLogsBtn').onclick = () => {
  openModal('systemLogsModal');
  loadLogs('sout');
};

$('#logSourceTabs').onclick = e => {
  const btn = e.target.closest('[data-src]');
  if (!btn) return;
  $('#logSourceTabs').querySelectorAll('.tab-pill').forEach(b => b.classList.remove('active'));
  btn.classList.add('active');
  loadLogs(btn.dataset.src);
};

$('#refreshLogsBtn').onclick = () => loadLogs();

$('#copyLogsBtn').onclick = () => {
  const text = $('#logContentBox').textContent;
  if (!text) return;
  navigator.clipboard.writeText(text).then(() => {
    toast('日志已复制到剪贴板');
  }).catch(() => {
    toast('复制失败，请手动选择复制', true);
  });
};

// ---- 主题粒子（萤火 / 金粉 / 光尘） ----
(function(){
  var canvas = document.getElementById('ozParticles');
  if(!canvas) return;
  var ctx = canvas.getContext('2d');
  var PRESETS = {
    forest:   {count:30, colors:['#5eead4','#c4a7f5','#f0a6ca'], mode:'firefly', speed:.1,  size:[1.0,2.4], alpha:[.18,.7]}
  };
  var W=0,H=0,dpr=1,parts=[],preset=null,raf=0,running=false,last=0,sprites={};
  var reduced = !!(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches);
  function rand(a,b){ return a + Math.random()*(b-a); }
  function sprite(color){
    if(sprites[color]) return sprites[color];
    var r=16, s=document.createElement('canvas');
    s.width=s.height=r*2;
    var c=s.getContext('2d');
    var g=c.createRadialGradient(r,r,0,r,r,r);
    g.addColorStop(0,color);
    g.addColorStop(.22,color);
    g.addColorStop(.55,'rgba(255,255,255,.18)');
    g.addColorStop(1,'rgba(255,255,255,0)');
    c.fillStyle=g;
    c.beginPath(); c.arc(r,r,r,0,Math.PI*2); c.fill();
    sprites[color]=s;
    return s;
  }
  function makeParticle(anywhere){
    return {
      x: rand(0,W),
      y: anywhere ? rand(0,H) : (preset.mode==='fall' ? -12 : H+12),
      r: rand(preset.size[0],preset.size[1]),
      a: rand(preset.alpha[0],preset.alpha[1]),
      color: preset.colors[Math.floor(Math.random()*preset.colors.length)],
      vx: rand(-.12,.12),
      vy: (preset.mode==='fall'? 1 : -1) * rand(.5,1.2) * preset.speed,
      ph: Math.random()*Math.PI*2,
      tw: rand(.6,1.4)
    };
  }
  function seed(){
    parts=[];
    if(!preset) return;
    var n=Math.round(preset.count*Math.min(1.5,Math.max(.65,W/1280)));
    for(var i=0;i<n;i++) parts.push(makeParticle(true));
  }
  function resize(){
    dpr=Math.min(2,window.devicePixelRatio||1);
    W=window.innerWidth; H=window.innerHeight;
    canvas.width=Math.round(W*dpr); canvas.height=Math.round(H*dpr);
    canvas.style.width=W+'px'; canvas.style.height=H+'px';
    ctx.setTransform(dpr,0,0,dpr,0,0);
  }
  function paint(){
    ctx.clearRect(0,0,W,H);
    for(var i=0;i<parts.length;i++){
      var p=parts[i], sp=sprite(p.color);
      ctx.globalAlpha=p.a*p.tw;
      ctx.drawImage(sp,p.x-p.r*3,p.y-p.r*3,p.r*6,p.r*6);
    }
    ctx.globalAlpha=1;
  }
  function step(t){
    if(!running) return;
    var dt=Math.min(50,(t-last)||16); last=t;
    var k=dt/16.67;
    for(var i=0;i<parts.length;i++){
      var p=parts[i];
      if(preset.mode==='firefly'){
        p.x+=Math.sin(t/2600+p.ph)*0.12*k+p.vx*k;
        p.y+=Math.cos(t/3100+p.ph*1.7)*0.1*k+p.vy*k;
        p.tw=0.45+0.55*Math.abs(Math.sin(t/900+p.ph));
      } else {
        p.x+=p.vx*k+Math.sin(t/1800+p.ph)*0.16*k;
        p.y+=p.vy*k;
        p.tw=0.7+0.3*Math.sin(t/1400+p.ph);
      }
      if(p.x<-20) p.x=W+20; if(p.x>W+20) p.x=-20;
      if(p.y<-30){ p.y=H+20; p.x=rand(0,W); }
      if(p.y>H+30){ p.y=-20; p.x=rand(0,W); }
    }
    paint();
    raf=requestAnimationFrame(step);
  }
  function stop(){ running=false; if(raf) cancelAnimationFrame(raf); raf=0; }
  function start(){ stop(); running=true; last=0; raf=requestAnimationFrame(step); }
  function setTheme(name){
    stop();
    preset=PRESETS[name]||null;
    resize();
    ctx.clearRect(0,0,W,H);
    if(!preset){ canvas.style.display='none'; return; }
    canvas.style.display='block';
    seed();
    if(reduced){ paint(); } else { start(); }
  }
  window.ozScene={ setTheme:setTheme };
  var initial=(document.documentElement.getAttribute('data-theme')||'classic');
  if(PRESETS[initial]) setTheme(initial);
  window.addEventListener('resize',function(){
    if(!preset) return;
    resize(); seed();
    if(reduced) paint();
  });
  document.addEventListener('visibilitychange',function(){
    if(!preset) return;
    if(document.hidden){ stop(); }
    else if(!reduced){ start(); }
  });
})();

// ---- 界面主题切换（默认魔法森林） ----
const SOUT_THEMES = ['classic', 'forest'];
const THEME_META = {
  classic:{name:'经典暗夜', color:'#58a6ff'},
  forest: {name:'魔法森林', color:'#5eead4'}
};
function applyTheme(name, persist){
  if(SOUT_THEMES.indexOf(name) < 0) name = 'classic';
  if(name === 'classic'){ document.documentElement.removeAttribute('data-theme'); }
  else { document.documentElement.setAttribute('data-theme', name); }
  document.querySelectorAll('.theme-item').forEach(function(el){
    el.classList.toggle('active', el.getAttribute('data-theme') === name);
  });
  const meta = THEME_META[name];
  const label = $('#themeName'); if(label) label.textContent = meta.name;
  const dot = $('#themeDot'); if(dot) dot.style.background = meta.color;
  if(persist !== false){ try{ localStorage.setItem('sout.theme', name); }catch(e){} }
  if(window.ozScene) window.ozScene.setTheme(name);
}
function closeThemeMenu(){
  const m = $('#themeMenu'); if(m) m.classList.remove('open');
  const b = $('#themeBtn'); if(b) b.setAttribute('aria-expanded', 'false');
}
$('#themeBtn').onclick = function(e){
  e.stopPropagation();
  const open = $('#themeMenu').classList.toggle('open');
  this.setAttribute('aria-expanded', open ? 'true' : 'false');
};
$('#themeMenu').addEventListener('click', function(e){
  const item = e.target.closest('.theme-item');
  if(!item) return;
  applyTheme(item.getAttribute('data-theme'));
  closeThemeMenu();
});
document.addEventListener('click', function(e){
  if(!e.target.closest('.theme-picker')) closeThemeMenu();
});
document.addEventListener('keydown', function(e){ if(e.key === 'Escape') closeThemeMenu(); });
applyTheme(document.documentElement.getAttribute('data-theme') || 'forest', false);

initAddNodePresetEvents();
initCertEvents();
poll();
setInterval(poll, 3000);
api('/api/custom/source/list').then(l => { allSourcesList = l || []; renderSourceTabs(); }).catch(() => {});
</script>
</body>
</html>`

// qrcodeMinJS 为纯前端 QRCode.js 压缩版，完全离线运行
const qrcodeMinJS = `var QRCode;!function(){function a(a){this.mode=c.MODE_8BIT_BYTE,this.data=a,this.parsedData=[];for(var b=[],d=0,e=this.data.length;e>d;d++){var f=this.data.charCodeAt(d);f>65536?(b[0]=240|(1835008&f)>>>18,b[1]=128|(258048&f)>>>12,b[2]=128|(4032&f)>>>6,b[3]=128|63&f):f>2048?(b[0]=224|(61440&f)>>>12,b[1]=128|(4032&f)>>>6,b[2]=128|63&f):f>128?(b[0]=192|(1984&f)>>>6,b[1]=128|63&f):b[0]=f,this.parsedData=this.parsedData.concat(b)}this.parsedData.length!=this.data.length&&(this.parsedData.unshift(191),this.parsedData.unshift(187),this.parsedData.unshift(239))}function b(a,b){this.typeNumber=a,this.errorCorrectLevel=b,this.modules=null,this.moduleCount=0,this.dataCache=null,this.dataList=[]}function i(a,b){if(void 0==a.length)throw new Error(a.length+"/"+b);for(var c=0;c<a.length&&0==a[c];)c++;this.num=new Array(a.length-c+b);for(var d=0;d<a.length-c;d++)this.num[d]=a[d+c]}function j(a,b){this.totalCount=a,this.dataCount=b}function k(){this.buffer=[],this.length=0}function m(){return"undefined"!=typeof CanvasRenderingContext2D}function n(){var a=!1,b=navigator.userAgent;return/android/i.test(b)&&(a=!0,aMat=b.toString().match(/android ([0-9]\.[0-9])/i),aMat&&aMat[1]&&(a=parseFloat(aMat[1]))),a}function r(a,b){for(var c=1,e=s(a),f=0,g=l.length;g>=f;f++){var h=0;switch(b){case d.L:h=l[f][0];break;case d.M:h=l[f][1];break;case d.Q:h=l[f][2];break;case d.H:h=l[f][3]}if(h>=e)break;c++}if(c>l.length)throw new Error("Too long data");return c}function s(a){var b=encodeURI(a).toString().replace(/\%[0-9a-fA-F]{2}/g,"a");return b.length+(b.length!=a?3:0)}a.prototype={getLength:function(){return this.parsedData.length},write:function(a){for(var b=0,c=this.parsedData.length;c>b;b++)a.put(this.parsedData[b],8)}},b.prototype={addData:function(b){var c=new a(b);this.dataList.push(c),this.dataCache=null},isDark:function(a,b){if(0>a||this.moduleCount<=a||0>b||this.moduleCount<=b)throw new Error(a+","+b);return this.modules[a][b]},getModuleCount:function(){return this.moduleCount},make:function(){this.makeImpl(!1,this.getBestMaskPattern())},makeImpl:function(a,c){this.moduleCount=4*this.typeNumber+17,this.modules=new Array(this.moduleCount);for(var d=0;d<this.moduleCount;d++){this.modules[d]=new Array(this.moduleCount);for(var e=0;e<this.moduleCount;e++)this.modules[d][e]=null}this.setupPositionProbePattern(0,0),this.setupPositionProbePattern(this.moduleCount-7,0),this.setupPositionProbePattern(0,this.moduleCount-7),this.setupPositionAdjustPattern(),this.setupTimingPattern(),this.setupTypeInfo(a,c),this.typeNumber>=7&&this.setupTypeNumber(a),null==this.dataCache&&(this.dataCache=b.createData(this.typeNumber,this.errorCorrectLevel,this.dataList)),this.mapData(this.dataCache,c)},setupPositionProbePattern:function(a,b){for(var c=-1;7>=c;c++)if(!(-1>=a+c||this.moduleCount<=a+c))for(var d=-1;7>=d;d++)-1>=b+d||this.moduleCount<=b+d||(this.modules[a+c][b+d]=c>=0&&6>=c&&(0==d||6==d)||d>=0&&6>=d&&(0==c||6==c)||c>=2&&4>=c&&d>=2&&4>=d?!0:!1)},getBestMaskPattern:function(){for(var a=0,b=0,c=0;8>c;c++){this.makeImpl(!0,c);var d=f.getLostPoint(this);(0==c||a>d)&&(a=d,b=c)}return b},createMovieClip:function(a,b,c){var d=a.createEmptyMovieClip(b,c),e=1;this.make();for(var f=0;f<this.modules.length;f++)for(var g=f*e,h=0;h<this.modules[f].length;h++){var i=h*e,j=this.modules[f][h];j&&(d.beginFill(0,100),d.moveTo(i,g),d.lineTo(i+e,g),d.lineTo(i+e,g+e),d.lineTo(i,g+e),d.endFill())}return d},setupTimingPattern:function(){for(var a=8;a<this.moduleCount-8;a++)null==this.modules[a][6]&&(this.modules[a][6]=0==a%2);for(var b=8;b<this.moduleCount-8;b++)null==this.modules[6][b]&&(this.modules[6][b]=0==b%2)},setupPositionAdjustPattern:function(){for(var a=f.getPatternPosition(this.typeNumber),b=0;b<a.length;b++)for(var c=0;c<a.length;c++){var d=a[b],e=a[c];if(null==this.modules[d][e])for(var g=-2;2>=g;g++)for(var h=-2;2>=h;h++)this.modules[d+g][e+h]=-2==g||2==g||-2==h||2==h||0==g&&0==h?!0:!1}},setupTypeNumber:function(a){for(var b=f.getBCHTypeNumber(this.typeNumber),c=0;18>c;c++){var d=!a&&1==(1&b>>c);this.modules[Math.floor(c/3)][c%3+this.moduleCount-8-3]=d}for(var c=0;18>c;c++){var d=!a&&1==(1&b>>c);this.modules[c%3+this.moduleCount-8-3][Math.floor(c/3)]=d}},setupTypeInfo:function(a,b){for(var c=this.errorCorrectLevel<<3|b,d=f.getBCHTypeInfo(c),e=0;15>e;e++){var g=!a&&1==(1&d>>e);6>e?this.modules[e][8]=g:8>e?this.modules[e+1][8]=g:this.modules[this.moduleCount-15+e][8]=g}for(var e=0;15>e;e++){var g=!a&&1==(1&d>>e);8>e?this.modules[8][this.moduleCount-e-1]=g:9>e?this.modules[8][15-e-1+1]=g:this.modules[8][15-e-1]=g}this.modules[this.moduleCount-8][8]=!a},mapData:function(a,b){for(var c=-1,d=this.moduleCount-1,e=7,g=0,h=this.moduleCount-1;h>0;h-=2)for(6==h&&h--;;){for(var i=0;2>i;i++)if(null==this.modules[d][h-i]){var j=!1;g<a.length&&(j=1==(1&a[g]>>>e));var k=f.getMask(b,d,h-i);k&&(j=!j),this.modules[d][h-i]=j,e--,-1==e&&(g++,e=7)}if(d+=c,0>d||this.moduleCount<=d){d-=c,c=-c;break}}}},b.PAD0=236,b.PAD1=17,b.createData=function(a,c,d){for(var e=j.getRSBlocks(a,c),g=new k,h=0;h<d.length;h++){var i=d[h];g.put(i.mode,4),g.put(i.getLength(),f.getLengthInBits(i.mode,a)),i.write(g)}for(var l=0,h=0;h<e.length;h++)l+=e[h].dataCount;if(g.getLengthInBits()>8*l)throw new Error("code length overflow. ("+g.getLengthInBits()+">"+8*l+")");for(g.getLengthInBits()+4<=8*l&&g.put(0,4);0!=g.getLengthInBits()%8;)g.putBit(!1);for(;;){if(g.getLengthInBits()>=8*l)break;if(g.put(b.PAD0,8),g.getLengthInBits()>=8*l)break;g.put(b.PAD1,8)}return b.createBytes(g,e)},b.createBytes=function(a,b){for(var c=0,d=0,e=0,g=new Array(b.length),h=new Array(b.length),j=0;j<b.length;j++){var k=b[j].dataCount,l=b[j].totalCount-k;d=Math.max(d,k),e=Math.max(e,l),g[j]=new Array(k);for(var m=0;m<g[j].length;m++)g[j][m]=255&a.buffer[m+c];c+=k;var n=f.getErrorCorrectPolynomial(l),o=new i(g[j],n.getLength()-1),p=o.mod(n);h[j]=new Array(n.getLength()-1);for(var m=0;m<h[j].length;m++){var q=m+p.getLength()-h[j].length;h[j][m]=q>=0?p.get(q):0}}for(var r=0,m=0;m<b.length;m++)r+=b[m].totalCount;for(var s=new Array(r),t=0,m=0;d>m;m++)for(var j=0;j<b.length;j++)m<g[j].length&&(s[t++]=g[j][m]);for(var m=0;e>m;m++)for(var j=0;j<b.length;j++)m<h[j].length&&(s[t++]=h[j][m]);return s};for(var c={MODE_NUMBER:1,MODE_ALPHA_NUM:2,MODE_8BIT_BYTE:4,MODE_KANJI:8},d={L:1,M:0,Q:3,H:2},e={PATTERN000:0,PATTERN001:1,PATTERN010:2,PATTERN011:3,PATTERN100:4,PATTERN101:5,PATTERN110:6,PATTERN111:7},f={PATTERN_POSITION_TABLE:[[],[6,18],[6,22],[6,26],[6,30],[6,34],[6,22,38],[6,24,42],[6,26,46],[6,28,50],[6,30,54],[6,32,58],[6,34,62],[6,26,46,66],[6,26,48,70],[6,26,50,74],[6,30,54,78],[6,30,56,82],[6,30,58,86],[6,34,62,90],[6,28,50,72,94],[6,26,50,74,98],[6,30,54,78,102],[6,28,54,80,106],[6,32,58,84,110],[6,30,58,86,114],[6,34,62,90,118],[6,26,50,74,98,122],[6,30,54,78,102,126],[6,26,52,78,104,130],[6,30,56,82,108,134],[6,34,60,86,112,138],[6,30,58,86,114,142],[6,34,62,90,118,146],[6,30,54,78,102,126,150],[6,24,50,76,102,128,154],[6,28,54,80,106,132,158],[6,32,58,84,110,136,162],[6,26,54,82,110,138,166],[6,30,58,86,114,142,170]],G15:1335,G18:7973,G15_MASK:21522,getBCHTypeInfo:function(a){for(var b=a<<10;f.getBCHDigit(b)-f.getBCHDigit(f.G15)>=0;)b^=f.G15<<f.getBCHDigit(b)-f.getBCHDigit(f.G15);return(a<<10|b)^f.G15_MASK},getBCHTypeNumber:function(a){for(var b=a<<12;f.getBCHDigit(b)-f.getBCHDigit(f.G18)>=0;)b^=f.G18<<f.getBCHDigit(b)-f.getBCHDigit(f.G18);return a<<12|b},getBCHDigit:function(a){for(var b=0;0!=a;)b++,a>>>=1;return b},getPatternPosition:function(a){return f.PATTERN_POSITION_TABLE[a-1]},getMask:function(a,b,c){switch(a){case e.PATTERN000:return 0==(b+c)%2;case e.PATTERN001:return 0==b%2;case e.PATTERN010:return 0==c%3;case e.PATTERN011:return 0==(b+c)%3;case e.PATTERN100:return 0==(Math.floor(b/2)+Math.floor(c/3))%2;case e.PATTERN101:return 0==b*c%2+b*c%3;case e.PATTERN110:return 0==(b*c%2+b*c%3)%2;case e.PATTERN111:return 0==(b*c%3+(b+c)%2)%2;default:throw new Error("bad maskPattern:"+a)}},getErrorCorrectPolynomial:function(a){for(var b=new i([1],0),c=0;a>c;c++)b=b.multiply(new i([1,g.gexp(c)],0));return b},getLengthInBits:function(a,b){if(b>=1&&10>b)switch(a){case c.MODE_NUMBER:return 10;case c.MODE_ALPHA_NUM:return 9;case c.MODE_8BIT_BYTE:return 8;case c.MODE_KANJI:return 8;default:throw new Error("mode:"+a)}else if(27>b)switch(a){case c.MODE_NUMBER:return 12;case c.MODE_ALPHA_NUM:return 11;case c.MODE_8BIT_BYTE:return 16;case c.MODE_KANJI:return 10;default:throw new Error("mode:"+a)}else{if(!(41>b))throw new Error("type:"+b);switch(a){case c.MODE_NUMBER:return 14;case c.MODE_ALPHA_NUM:return 13;case c.MODE_8BIT_BYTE:return 16;case c.MODE_KANJI:return 12;default:throw new Error("mode:"+a)}}},getLostPoint:function(a){for(var b=a.getModuleCount(),c=0,d=0;b>d;d++)for(var e=0;b>e;e++){for(var f=0,g=a.isDark(d,e),h=-1;1>=h;h++)if(!(0>d+h||d+h>=b))for(var i=-1;1>=i;i++)0>e+i||e+i>=b||(0!=h||0!=i)&&g==a.isDark(d+h,e+i)&&f++;f>5&&(c+=3+f-5)}for(var d=0;b-1>d;d++)for(var e=0;b-1>e;e++){var j=0;a.isDark(d,e)&&j++,a.isDark(d+1,e)&&j++,a.isDark(d,e+1)&&j++,a.isDark(d+1,e+1)&&j++,(0==j||4==j)&&(c+=3)}for(var d=0;b>d;d++)for(var e=0;b-6>e;e++)a.isDark(d,e)&&!a.isDark(d,e+1)&&a.isDark(d,e+2)&&a.isDark(d,e+3)&&a.isDark(d,e+4)&&!a.isDark(d,e+5)&&a.isDark(d,e+6)&&(c+=40);for(var e=0;b>e;e++)for(var d=0;b-6>d;d++)a.isDark(d,e)&&!a.isDark(d+1,e)&&a.isDark(d+2,e)&&a.isDark(d+3,e)&&a.isDark(d+4,e)&&!a.isDark(d+5,e)&&a.isDark(d+6,e)&&(c+=40);for(var k=0,e=0;b>e;e++)for(var d=0;b>d;d++)a.isDark(d,e)&&k++;var l=Math.abs(100*k/b/b-50)/5;return c+=10*l}},g={glog:function(a){if(1>a)throw new Error("glog("+a+")");return g.LOG_TABLE[a]},gexp:function(a){for(;0>a;)a+=255;for(;a>=256;)a-=255;return g.EXP_TABLE[a]},EXP_TABLE:new Array(256),LOG_TABLE:new Array(256)},h=0;8>h;h++)g.EXP_TABLE[h]=1<<h;for(var h=8;256>h;h++)g.EXP_TABLE[h]=g.EXP_TABLE[h-4]^g.EXP_TABLE[h-5]^g.EXP_TABLE[h-6]^g.EXP_TABLE[h-8];for(var h=0;255>h;h++)g.LOG_TABLE[g.EXP_TABLE[h]]=h;i.prototype={get:function(a){return this.num[a]},getLength:function(){return this.num.length},multiply:function(a){for(var b=new Array(this.getLength()+a.getLength()-1),c=0;c<this.getLength();c++)for(var d=0;d<a.getLength();d++)b[c+d]^=g.gexp(g.glog(this.get(c))+g.glog(a.get(d)));return new i(b,0)},mod:function(a){if(this.getLength()-a.getLength()<0)return this;for(var b=g.glog(this.get(0))-g.glog(a.get(0)),c=new Array(this.getLength()),d=0;d<this.getLength();d++)c[d]=this.get(d);for(var d=0;d<a.getLength();d++)c[d]^=g.gexp(g.glog(a.get(d))+b);return new i(c,0).mod(a)}},j.RS_BLOCK_TABLE=[[1,26,19],[1,26,16],[1,26,13],[1,26,9],[1,44,34],[1,44,28],[1,44,22],[1,44,16],[1,70,55],[1,70,44],[2,35,17],[2,35,13],[1,100,80],[2,50,32],[2,50,24],[4,25,9],[1,134,108],[2,67,43],[2,33,15,2,34,16],[2,33,11,2,34,12],[2,86,68],[4,43,27],[4,43,19],[4,43,15],[2,98,78],[4,49,31],[2,32,14,4,33,15],[4,39,13,1,40,14],[2,121,97],[2,60,38,2,61,39],[4,40,18,2,41,19],[4,40,14,2,41,15],[2,146,116],[3,58,36,2,59,37],[4,36,16,4,37,17],[4,36,12,4,37,13],[2,86,68,2,87,69],[4,69,43,1,70,44],[6,43,19,2,44,20],[6,43,15,2,44,16],[4,101,81],[1,80,50,4,81,51],[4,50,22,4,51,23],[3,36,12,8,37,13],[2,116,92,2,117,93],[6,58,36,2,59,37],[4,46,20,6,47,21],[7,42,14,4,43,15],[4,133,107],[8,59,37,1,60,38],[8,44,20,4,45,21],[12,33,11,4,34,12],[3,145,115,1,146,116],[4,64,40,5,65,41],[11,36,16,5,37,17],[11,36,12,5,37,13],[5,109,87,1,110,88],[5,65,41,5,66,42],[5,54,24,7,55,25],[11,36,12],[5,122,98,1,123,99],[7,73,45,3,74,46],[15,43,19,2,44,20],[3,45,15,13,46,16],[1,135,107,5,136,108],[10,74,46,1,75,47],[1,50,22,15,51,23],[2,42,14,17,43,15],[5,150,120,1,151,121],[9,69,43,4,70,44],[17,50,22,1,51,23],[2,42,14,19,43,15],[3,141,113,4,142,114],[3,70,44,11,71,45],[17,47,21,4,48,22],[9,39,13,16,40,14],[3,135,107,5,136,108],[3,67,41,13,68,42],[15,54,24,5,55,25],[15,43,15,10,44,16],[4,144,116,4,145,117],[17,68,42],[17,50,22,6,51,23],[19,46,16,6,47,17],[2,139,111,7,140,112],[17,74,46],[7,54,24,16,55,25],[34,37,13],[4,151,121,5,152,122],[4,75,47,14,76,48],[11,54,24,14,55,25],[16,45,15,14,46,16],[6,147,117,4,148,118],[6,73,45,14,74,46],[11,54,24,16,55,25],[30,46,16,2,47,17],[8,132,106,4,133,107],[8,75,47,13,76,48],[7,54,24,22,55,25],[22,45,15,13,46,16],[10,142,114,2,143,115],[19,74,46,4,75,47],[28,50,22,6,51,23],[33,46,16,4,47,17],[8,152,122,4,153,123],[22,73,45,3,74,46],[8,53,23,26,54,24],[12,45,15,28,46,16],[3,147,117,10,148,118],[3,73,45,23,74,46],[4,54,24,31,55,25],[11,45,15,31,46,16],[7,146,116,7,147,117],[21,73,45,7,74,46],[1,53,23,37,54,24],[19,45,15,26,46,16],[5,145,115,10,146,116],[19,75,47,10,76,48],[15,54,24,25,55,25],[23,45,15,25,46,16],[13,145,115,3,146,116],[2,74,46,29,75,47],[42,54,24,1,55,25],[23,45,15,28,46,16],[17,145,115],[10,74,46,23,75,47],[10,54,24,35,55,25],[19,45,15,35,46,16],[17,145,115,1,146,116],[14,74,46,21,75,47],[29,54,24,19,55,25],[11,45,15,46,46,16],[13,145,115,6,146,116],[14,74,46,23,75,47],[44,54,24,7,55,25],[59,46,16,1,47,17],[12,151,121,7,152,122],[12,75,47,26,76,48],[39,54,24,14,55,25],[22,45,15,41,46,16],[6,151,121,14,152,122],[6,75,47,34,76,48],[46,54,24,10,55,25],[2,45,15,64,46,16],[17,152,122,4,153,123],[29,74,46,14,75,47],[49,54,24,10,55,25],[24,45,15,46,46,16],[4,152,122,18,153,123],[13,74,46,32,75,47],[48,54,24,14,55,25],[42,45,15,32,46,16],[20,147,117,4,148,118],[40,75,47,7,76,48],[43,54,24,22,55,25],[10,45,15,67,46,16],[19,148,118,6,149,119],[18,75,47,31,76,48],[34,54,24,34,55,25],[20,45,15,61,46,16]],j.getRSBlocks=function(a,b){var c=j.getRsBlockTable(a,b);if(void 0==c)throw new Error("bad rs block @ typeNumber:"+a+"/errorCorrectLevel:"+b);for(var d=c.length/3,e=[],f=0;d>f;f++)for(var g=c[3*f+0],h=c[3*f+1],i=c[3*f+2],k=0;g>k;k++)e.push(new j(h,i));return e},j.getRsBlockTable=function(a,b){switch(b){case d.L:return j.RS_BLOCK_TABLE[4*(a-1)+0];case d.M:return j.RS_BLOCK_TABLE[4*(a-1)+1];case d.Q:return j.RS_BLOCK_TABLE[4*(a-1)+2];case d.H:return j.RS_BLOCK_TABLE[4*(a-1)+3];default:return void 0}},k.prototype={get:function(a){var b=Math.floor(a/8);return 1==(1&this.buffer[b]>>>7-a%8)},put:function(a,b){for(var c=0;b>c;c++)this.putBit(1==(1&a>>>b-c-1))},getLengthInBits:function(){return this.length},putBit:function(a){var b=Math.floor(this.length/8);this.buffer.length<=b&&this.buffer.push(0),a&&(this.buffer[b]|=128>>>this.length%8),this.length++}};var l=[[17,14,11,7],[32,26,20,14],[53,42,32,24],[78,62,46,34],[106,84,60,44],[134,106,74,58],[154,122,86,64],[192,152,108,84],[230,180,130,98],[271,213,151,119],[321,251,177,137],[367,287,203,155],[425,331,241,177],[458,362,258,194],[520,412,292,220],[586,450,322,250],[644,504,364,280],[718,560,394,310],[792,624,442,338],[858,666,482,382],[929,711,509,403],[1003,779,565,439],[1091,857,611,461],[1171,911,661,511],[1273,997,715,535],[1367,1059,751,593],[1465,1125,805,625],[1528,1190,868,658],[1628,1264,908,698],[1732,1370,982,742],[1840,1452,1030,790],[1952,1538,1112,842],[2068,1628,1168,898],[2188,1722,1228,958],[2303,1809,1283,983],[2431,1911,1351,1051],[2563,1989,1423,1093],[2699,2099,1499,1139],[2809,2213,1579,1219],[2953,2331,1663,1273]],o=function(){var a=function(a,b){this._el=a,this._htOption=b};return a.prototype.draw=function(a){function g(a,b){var c=document.createElementNS("http://www.w3.org/2000/svg",a);for(var d in b)b.hasOwnProperty(d)&&c.setAttribute(d,b[d]);return c}var b=this._htOption,c=this._el,d=a.getModuleCount();Math.floor(b.width/d),Math.floor(b.height/d),this.clear();var h=g("svg",{viewBox:"0 0 "+String(d)+" "+String(d),width:"100%",height:"100%",fill:b.colorLight});h.setAttributeNS("http://www.w3.org/2000/xmlns/","xmlns:xlink","http://www.w3.org/1999/xlink"),c.appendChild(h),h.appendChild(g("rect",{fill:b.colorDark,width:"1",height:"1",id:"template"}));for(var i=0;d>i;i++)for(var j=0;d>j;j++)if(a.isDark(i,j)){var k=g("use",{x:String(i),y:String(j)});k.setAttributeNS("http://www.w3.org/1999/xlink","href","#template"),h.appendChild(k)}},a.prototype.clear=function(){for(;this._el.hasChildNodes();)this._el.removeChild(this._el.lastChild)},a}(),p="svg"===document.documentElement.tagName.toLowerCase(),q=p?o:m()?function(){function a(){this._elImage.src=this._elCanvas.toDataURL("image/png"),this._elImage.style.display="block",this._elCanvas.style.display="none"}function d(a,b){var c=this;if(c._fFail=b,c._fSuccess=a,null===c._bSupportDataURI){var d=document.createElement("img"),e=function(){c._bSupportDataURI=!1,c._fFail&&_fFail.call(c)},f=function(){c._bSupportDataURI=!0,c._fSuccess&&c._fSuccess.call(c)};return d.onabort=e,d.onerror=e,d.onload=f,d.src="data:image/gif;base64,iVBORw0KGgoAAAANSUhEUgAAAAUAAAAFCAYAAACNbyblAAAAHElEQVQI12P4//8/w38GIAXDIBKE0DHxgljNBAAO9TXL0Y4OHwAAAABJRU5ErkJggg==",void 0}c._bSupportDataURI===!0&&c._fSuccess?c._fSuccess.call(c):c._bSupportDataURI===!1&&c._fFail&&c._fFail.call(c)}if(this._android&&this._android<=2.1){var b=1/window.devicePixelRatio,c=CanvasRenderingContext2D.prototype.drawImage;CanvasRenderingContext2D.prototype.drawImage=function(a,d,e,f,g,h,i,j){if("nodeName"in a&&/img/i.test(a.nodeName))for(var l=arguments.length-1;l>=1;l--)arguments[l]=arguments[l]*b;else"undefined"==typeof j&&(arguments[1]*=b,arguments[2]*=b,arguments[3]*=b,arguments[4]*=b);c.apply(this,arguments)}}var e=function(a,b){this._bIsPainted=!1,this._android=n(),this._htOption=b,this._elCanvas=document.createElement("canvas"),this._elCanvas.width=b.width,this._elCanvas.height=b.height,a.appendChild(this._elCanvas),this._el=a,this._oContext=this._elCanvas.getContext("2d"),this._bIsPainted=!1,this._elImage=document.createElement("img"),this._elImage.style.display="none",this._el.appendChild(this._elImage),this._bSupportDataURI=null};return e.prototype.draw=function(a){var b=this._elImage,c=this._oContext,d=this._htOption,e=a.getModuleCount(),f=d.width/e,g=d.height/e,h=Math.round(f),i=Math.round(g);b.style.display="none",this.clear();for(var j=0;e>j;j++)for(var k=0;e>k;k++){var l=a.isDark(j,k),m=k*f,n=j*g;c.strokeStyle=l?d.colorDark:d.colorLight,c.lineWidth=1,c.fillStyle=l?d.colorDark:d.colorLight,c.fillRect(m,n,f,g),c.strokeRect(Math.floor(m)+.5,Math.floor(n)+.5,h,i),c.strokeRect(Math.ceil(m)-.5,Math.ceil(n)-.5,h,i)}this._bIsPainted=!0},e.prototype.makeImage=function(){this._bIsPainted&&d.call(this,a)},e.prototype.isPainted=function(){return this._bIsPainted},e.prototype.clear=function(){this._oContext.clearRect(0,0,this._elCanvas.width,this._elCanvas.height),this._bIsPainted=!1},e.prototype.round=function(a){return a?Math.floor(1e3*a)/1e3:a},e}():function(){var a=function(a,b){this._el=a,this._htOption=b};return a.prototype.draw=function(a){for(var b=this._htOption,c=this._el,d=a.getModuleCount(),e=Math.floor(b.width/d),f=Math.floor(b.height/d),g=['<table style="border:0;border-collapse:collapse;">'],h=0;d>h;h++){g.push("<tr>");for(var i=0;d>i;i++)g.push('<td style="border:0;border-collapse:collapse;padding:0;margin:0;width:'+e+"px;height:"+f+"px;background-color:"+(a.isDark(h,i)?b.colorDark:b.colorLight)+';"></td>');g.push("</tr>")}g.push("</table>"),c.innerHTML=g.join("");var j=c.childNodes[0],k=(b.width-j.offsetWidth)/2,l=(b.height-j.offsetHeight)/2;k>0&&l>0&&(j.style.margin=l+"px "+k+"px")},a.prototype.clear=function(){this._el.innerHTML=""},a}();QRCode=function(a,b){if(this._htOption={width:256,height:256,typeNumber:4,colorDark:"#000000",colorLight:"#ffffff",correctLevel:d.H},"string"==typeof b&&(b={text:b}),b)for(var c in b)this._htOption[c]=b[c];"string"==typeof a&&(a=document.getElementById(a)),this._android=n(),this._el=a,this._oQRCode=null,this._oDrawing=new q(this._el,this._htOption),this._htOption.text&&this.makeCode(this._htOption.text)},QRCode.prototype.makeCode=function(a){this._oQRCode=new b(r(a,this._htOption.correctLevel),this._htOption.correctLevel),this._oQRCode.addData(a),this._oQRCode.make(),this._el.title=a,this._oDrawing.draw(this._oQRCode),this.makeImage()},QRCode.prototype.makeImage=function(){"function"==typeof this._oDrawing.makeImage&&(!this._android||this._android>=3)&&this._oDrawing.makeImage()},QRCode.prototype.clear=function(){this._oDrawing.clear()},QRCode.CorrectLevel=d}();`

