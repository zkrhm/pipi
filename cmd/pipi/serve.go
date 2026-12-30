package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"html/template"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/zkrhm/pipi/internal/api"
	"github.com/zkrhm/pipi/internal/diag"
	"github.com/zkrhm/pipi/internal/guide"
	"github.com/zkrhm/pipi/internal/metrics"
	"github.com/zkrhm/pipi/internal/render"
	"github.com/zkrhm/pipi/internal/ws"
)

// reloadJS polls the workspace fingerprint and reloads when files change.
// It is only injected in serve mode. A feedback draft that is not sent yet
// holds the reload, so typed text is not lost, and its card says so; the poll
// reloads once every draft is empty.
const reloadJS = `
(function(){var v=null;function held(){var h=false;document.querySelectorAll(".fb").forEach(function(d){var ta=d.querySelector(".fb-edit"),m=d.querySelector(".fb-msg"),b=d.querySelector(".fb-send");if(!ta||ta.textContent.trim()==="")return;h=true;if(m&&b&&!b.disabled){m.className="fb-msg fb-held";m.textContent="Page changed; reload held until you send or clear this draft."}});return h}setInterval(function(){fetch("/_pipi/version").then(function(r){return r.text()}).then(function(t){if(v===null)v=t;else if(t!==v&&!held())location.reload()}).catch(function(){})},1000)})();
`

// feedbackJS adds a Feedback control to each open work item card; done cards
// get none. Only pipi serve appends it to the page script, so `pipi render`
// output has no control and no way to post one. The comment is typed into a
// small WYSIWYG editor (contenteditable, with Ctrl+B/I/E/K and a toolbar), and
// Markdown shortcuts typed by hand (**x**, *x*, `x`, [t](url), "- ", "1. ") turn
// into formatting as they are typed. What is sent is the Markdown of the editor
// (toMd), never its HTML, and the page shows a sent comment from the same DOM
// (tidy keeps only the elements the editor makes). A refused write shows the
// check messages inline. A sent comment is added to the card's Feedback list at
// once and the form closes, so the page already shows it when the reload comes.
const feedbackJS = `
(function(){var path=location.pathname.split("/"),workspace=decodeURIComponent(path[1]||""),site=decodeURIComponent(path[2]||"");
var SAFE=/^(https?:\/\/|mailto:)/i,KEEP={B:1,STRONG:1,I:1,EM:1,CODE:1,A:1,UL:1,OL:1,LI:1,BR:1,DIV:1,P:1};
function failure(res){var b=res.body||{};if(b.error)return b.error;var l=(b.introduced||[]).map(function(d){return d.message});return "Refused by pipi check"+(l.length?": "+l.join("; "):"")}
function two(n){return (n<10?"0":"")+n}
function stamp(){var t=new Date();return t.getFullYear()+"-"+two(t.getMonth()+1)+"-"+two(t.getDate())+" "+two(t.getHours())+":"+two(t.getMinutes())}
function sp(k){return new Array(k+1).join(" ")}
function esc(s){return s.replace(/\u200b/g,"").replace(/[\n\u00a0]/g," ").replace(/[\\\u0060*_\[\]<>&]/g,"\\$&")}
function lead(s){return s.replace(/^[#>+\-=~]/,"\\$&").replace(/^(\d+)([.)])(?=\s|$)/,"$1\\$2")}
function wrap(s,mark){var m=/^(\s*)([\s\S]*?)(\s*)$/.exec(s);return m[2]?m[1]+mark+m[2]+mark+m[3]:s}
// inl is the Markdown of one node on a single line.
function inl(n){
if(n.nodeType===3)return esc(n.data);
if(n.nodeType!==1)return "";
var t=n.tagName;
if(t==="BR")return "";
if(t==="CODE"){var code=n.textContent,f="\u0060";if(!code)return "";while(code.indexOf(f)>=0)f+="\u0060";var pad=/^\u0060|\u0060$/.test(code)?" ":"";return f+pad+code+pad+f}
var s="";for(var c=n.firstChild;c;c=c.nextSibling)s+=inl(c);
if(t==="B"||t==="STRONG")return wrap(s,"**");
if(t==="I"||t==="EM")return wrap(s,"*");
if(t==="A"){var h=n.getAttribute("href")||"";return s&&SAFE.test(h)?"["+s+"]("+h.replace(/[()\s<>]/g,encodeURIComponent)+")":s}
return s}
// toMd turns the editor into Markdown: one row per line, lists nested by two
// spaces, a hard break (backslash) between lines of one paragraph, and a blank
// line where a line leaves a deeper list.
function toMd(root){
var rows=[],cur="",marker=null,depth=0;
function endRow(){if(cur===""&&marker===null)return;rows.push({text:cur,list:marker,depth:depth});cur="";marker=null}
function walk(n){
for(var c=n.firstChild;c;c=c.nextSibling){
if(c.nodeType===3){c.data.split("\n").forEach(function(part,k){if(k)endRow();cur+=esc(part)});continue}
if(c.nodeType!==1)continue;
var t=c.tagName;
if(t==="BR"){endRow();continue}
if(t==="UL"||t==="OL"){
endRow();
for(var li=c.firstChild;li;li=li.nextSibling){
if(li.nodeType!==1||li.tagName!=="LI")continue;
marker=t==="OL"?"1. ":"- ";depth++;walk(li);endRow();depth--}
continue}
if(t==="DIV"||t==="P"){endRow();var first=rows.length;walk(c);endRow();
if(c.textContent===""&&rows.length===first)rows.push({text:"",list:null,depth:depth});
continue}
cur+=inl(c)}}
walk(root);endRow();
var out=[];
rows.forEach(function(r,i){
if(r.list===null&&r.text===""){out.push("");return}
var prev=rows[i-1],next=rows[i+1];
// A row that leaves a deeper list needs a blank line, or it would continue that item.
if(prev&&(prev.list!==null||prev.text!=="")&&prev.depth>r.depth)out.push("");
// The next line of the same paragraph (same depth) is a hard break.
var hard=next&&next.list===null&&next.text!==""&&next.depth===r.depth&&r.text!=="";
var body=lead(r.text)+(hard?"\\":"");
out.push(r.list!==null?sp(2*(r.depth-1))+r.list+body:sp(2*r.depth)+body)});
return out.join("\n")}
// tidy keeps the elements the editor makes and drops the rest, unwrapping them.
function tidy(n){
Array.prototype.slice.call(n.childNodes).forEach(function(c){
if(c.nodeType!==1)return;
tidy(c);
Array.prototype.slice.call(c.attributes).forEach(function(a){if(c.tagName!=="A"||a.name!=="href")c.removeAttribute(a.name)});
if(!KEEP[c.tagName]||(c.tagName==="A"&&!SAFE.test(c.getAttribute("href")||""))){while(c.firstChild)n.insertBefore(c.firstChild,c);n.removeChild(c)}})}
// RULES are the Markdown shortcuts; a match is turned into its element when its closing mark is typed.
var RULES=[
{re:/\*\*([^\s*](?:[^*]*[^\s*])?)\*\*$/,tag:"B",g:1},
{re:/(^|[^*])\*([^\s*](?:[^*]*[^\s*])?)\*$/,tag:"I",g:2,pre:1},
{re:/\u0060([^\u0060]+)\u0060$/,tag:"CODE",g:1},
{re:/\[([^\]]+)\]\(((?:https?:\/\/|mailto:)[^\s)]+)\)$/i,tag:"A",g:1,href:2}];
function ancestor(n,tag){for(;n&&n!==document;n=n.parentNode)if(n.nodeType===1&&n.tagName===tag)return n;return null}
function lineBox(n,ed){
var p=n.parentNode,br=n.previousSibling&&n.previousSibling.nodeName==="BR"?n.previousSibling:null;
if(p!==ed&&!br)return p;
var box=document.createElement("div");
if(p===ed)p.insertBefore(box,n);else{p.after(box);br.remove()}
for(var c=n;c&&c.nodeName!=="BR"&&!/^(DIV|P|UL|OL)$/.test(c.nodeName);){var nx=c.nextSibling;box.appendChild(c);c=nx}
if(p!==ed&&c){var rest=document.createElement("div");box.after(rest);if(c.nodeName==="BR"){var b=c;c=c.nextSibling;b.remove()}for(;c;){var nx2=c.nextSibling;rest.appendChild(c);c=nx2}if(!rest.firstChild)rest.remove()}
return box}
function listShortcut(s,r,n,ed){
var pre=n.data.slice(0,r.startOffset),m=/^([-*]|1\.)[ \u00a0]$/.exec(pre),p=n.previousSibling;
if(!m||(p&&!/^(BR|DIV|P)$/.test(p.nodeName))||!/^(DIV|P|LI)$/.test(n.parentNode.tagName))return false;
n.data=n.data.slice(r.startOffset);
if(n.parentNode.tagName==="LI"){var lr=document.createRange();lr.setStart(n,0);lr.collapse(true);s.removeAllRanges();s.addRange(lr);return true}
var box=lineBox(n,ed);
if(box.textContent==="")box.replaceChildren(document.createElement("br"));
var nr=document.createRange();nr.setStart(box,0);nr.collapse(true);s.removeAllRanges();s.addRange(nr);
document.execCommand(m[1]==="1."?"insertOrderedList":"insertUnorderedList",false,null);
return true}
function inlineShortcut(s,r,n){
if(ancestor(n,"CODE")||ancestor(n,"A"))return;
var pre=n.data.slice(0,r.startOffset);
for(var i=0;i<RULES.length;i++){
var R=RULES[i],m=R.re.exec(pre);
if(!m)continue;
var at=m.index+(R.pre?m[R.pre].length:0),mid=n.splitText(at),tail=mid.splitText(pre.length-at),el=document.createElement(R.tag);
el.textContent=m[R.g];
if(R.href)el.setAttribute("href",m[R.href]);
mid.parentNode.replaceChild(el,mid);
var zw=document.createTextNode("\u200b");tail.parentNode.insertBefore(zw,tail);var nr=document.createRange();nr.setStart(zw,1);nr.collapse(true);s.removeAllRanges();s.addRange(nr);
return}}
function addLine(card,fb,src){var h=card.querySelector(":scope>h2.feedback-head"),ul=h&&h.nextElementSibling;
if(!h){h=document.createElement("h2");h.className="feedback-head";h.textContent="Feedback";card.insertBefore(h,card.querySelector(":scope>.rel,:scope>.who")||fb)}
if(!ul||ul.tagName!=="UL"){ul=document.createElement("ul");h.after(ul)}
var li=document.createElement("li"),box=document.createElement("input");box.type="checkbox";box.disabled=true;
li.appendChild(box);li.appendChild(document.createTextNode(" "+stamp()+" · "));
var tmp=document.createElement("div");for(var c=src.firstChild;c;c=c.nextSibling)tmp.appendChild(c.cloneNode(true));
tidy(tmp);while(tmp.firstChild)li.appendChild(tmp.firstChild);li.className="fb-new";ul.appendChild(li)}
document.querySelectorAll('article.card[id^="w-"]:not(.done)').forEach(function(card){
var id=card.querySelector(".cid").textContent.trim();
var fb=document.createElement("div");fb.className="fb";
var d=document.createElement("details");fb.appendChild(d);
var s=document.createElement("summary");s.textContent="Feedback";d.appendChild(s);
var tools=document.createElement("div");tools.className="fb-tools";tools.setAttribute("role","toolbar");tools.setAttribute("aria-label","Formatting");
var ed=document.createElement("div");ed.className="fb-edit";ed.contentEditable="true";ed.spellcheck=true;
ed.setAttribute("role","textbox");ed.setAttribute("aria-multiline","true");ed.setAttribute("aria-label","Feedback on "+id);ed.setAttribute("data-placeholder","Write feedback");
var lk=document.createElement("input");lk.type="url";lk.placeholder="https://…";lk.hidden=true;lk.setAttribute("aria-label","Link address");
var saved=null;
var btn=document.createElement("button");btn.type="button";btn.className="fb-send";btn.textContent="Send";
var msg=document.createElement("p");msg.className="fb-msg";msg.setAttribute("role","status");
function exec(name,val){document.execCommand(name,false,val||null)}
function codeToggle(){
var s=getSelection();if(!s.rangeCount)return;var r=s.getRangeAt(0);if(!ed.contains(r.commonAncestorContainer))return;
var c=ancestor(r.startContainer,"CODE");
if(c){c.replaceWith(document.createTextNode(c.textContent));return}
var el=document.createElement("code");
if(r.collapsed)el.textContent="code";else el.appendChild(r.extractContents());
r.insertNode(el);
var nr=document.createRange();nr.selectNodeContents(el);s.removeAllRanges();s.addRange(nr)}
function linkOpen(){var s=getSelection();if(!s.rangeCount)return;saved=s.getRangeAt(0).cloneRange();lk.hidden=false;lk.value="";lk.focus()}
function tool(label,title,fn){var b=document.createElement("button");b.type="button";b.textContent=label;b.title=title;b.setAttribute("aria-label",title);
b.addEventListener("mousedown",function(e){e.preventDefault()});
b.addEventListener("click",function(){ed.focus();fn()});tools.appendChild(b)}
tool("B","Bold (Ctrl+B)",function(){exec("bold")});
tool("I","Italic (Ctrl+I)",function(){exec("italic")});
tool("Code","Code (Ctrl+E)",codeToggle);
tool("Link","Link (Ctrl+K)",linkOpen);
tool("\u2022 List","Bulleted list",function(){exec("insertUnorderedList")});
tool("1. List","Numbered list",function(){exec("insertOrderedList")});
tools.appendChild(lk);
lk.addEventListener("keydown",function(e){
if(e.key==="Escape"){e.preventDefault();lk.hidden=true;ed.focus();return}
if(e.key!=="Enter")return;
e.preventDefault();
var url=lk.value.trim();
if(!SAFE.test(url)){msg.className="fb-msg fb-err";msg.textContent="Use an https, http or mailto link.";return}
lk.hidden=true;ed.focus();
if(!saved)return;
var s=getSelection(),r=saved;s.removeAllRanges();s.addRange(r);
if(r.collapsed){var t=document.createTextNode(url);r.insertNode(t);r=document.createRange();r.selectNodeContents(t);s.removeAllRanges();s.addRange(r)}
document.execCommand("createLink",false,url);saved=null});
lk.addEventListener("blur",function(){lk.hidden=true});
ed.addEventListener("keydown",function(e){
if(!(e.ctrlKey||e.metaKey)||e.altKey)return;
var k=e.key.toLowerCase();
if(k==="enter"){e.preventDefault();send();return}
var go={b:function(){exec("bold")},i:function(){exec("italic")},e:codeToggle,k:linkOpen}[k];
if(go){e.preventDefault();go()}});
ed.addEventListener("input",function(e){
if(e.inputType!=="insertText")return;
var s=getSelection();if(!s.rangeCount)return;var r=s.getRangeAt(0),n=r.startContainer;
if(!r.collapsed||n.nodeType!==3||!ed.contains(n))return;
if(!listShortcut(s,r,n,ed))inlineShortcut(s,r,n)});
ed.addEventListener("paste",function(e){e.preventDefault();exec("insertText",(e.clipboardData||window.clipboardData).getData("text/plain"))});
ed.addEventListener("drop",function(e){e.preventDefault()});
d.appendChild(tools);d.appendChild(ed);d.appendChild(btn);fb.appendChild(msg);
d.addEventListener("toggle",function(){if(!d.open&&ed.textContent.trim()!=="")d.open=true;if(d.open)ed.focus()});
function send(){
if(btn.disabled)return;
var md=toMd(ed);
btn.disabled=true;ed.contentEditable="false";btn.textContent="Sending…";msg.className="fb-msg";msg.textContent="";
fetch("/_pipi/feedback",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({workspace:workspace,site:site,id:id,text:md})})
.then(function(r){return r.json().catch(function(){return {error:"HTTP "+r.status}}).then(function(j){return {ok:r.ok,body:j}})})
.then(function(res){
if(res.ok&&res.body.ok){addLine(card,fb,ed);ed.innerHTML="";d.open=false;msg.className="fb-msg fb-ok";msg.textContent="Sent.";return}
msg.className="fb-msg fb-err";msg.textContent=failure(res)})
.catch(function(){msg.className="fb-msg fb-err";msg.textContent="Could not reach pipi serve."})
.then(function(){btn.disabled=false;ed.contentEditable="true";btn.textContent="Send"})}
btn.addEventListener("click",send);
card.appendChild(fb);
});
})();
`

// indexData feeds the landing page. Open counts come from render.OpenWork,
// the same rule the nav badges use.
type indexData struct {
	Name, Root         string
	Prefix             string // URL path of the workspace, "/<ws>/"
	Sites              []indexSite
	Pages, Cards, Open int
	Problems           int      // all diagnostics, including those outside any project
	Other              []string // problems not inside a loaded project
}

// rootData feeds the root page, one card per workspace.
type rootData struct {
	Name, Root string
	Workspaces []indexData
}

type indexSite struct {
	Title, Alias, Theme string
	Open                int
	Pages               []indexPage
	Diags               []string
}

type indexPage struct {
	Name, Title string
	Cards       int
	Open        int
}

// indexCSS is inline so the landing page makes no external requests.
const indexCSS = `
:root{--bg:#f3f5f8;--panel:#ffffff;--panel2:#eaeef4;--ink:#14202e;--ink2:#44566b;--ink3:#6b7b8e;--line:#d5dce6;--line2:#b4c0cf;--accent:#1f4fbf;--bad:#b3261e;--bad-bg:#fbe3e0;--warn:#9a5d00;--warn-bg:#fbefd5;color-scheme:light}
@media (prefers-color-scheme:dark){:root{--bg:#0f161f;--panel:#16202c;--panel2:#1d2a39;--ink:#e6edf5;--ink2:#a9b8c9;--ink3:#8394a8;--line:#2a3a4d;--line2:#3d5068;--accent:#7ba3ff;--bad:#ff8a80;--bad-bg:#40191a;--warn:#f0b254;--warn-bg:#3a2c12;color-scheme:dark}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--ink);font:15px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif}
.wrap{max-width:1040px;margin:0 auto;padding:24px 16px 56px}
a{color:var(--accent)}
a:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
code{font-family:ui-monospace,Menlo,Consolas,monospace;font-size:.9em;background:var(--panel2);padding:.05em .35em;border-radius:4px;overflow-wrap:anywhere}
h1,h2,h3{line-height:1.2;margin:0;text-wrap:balance;overflow-wrap:anywhere}
h1{font-size:clamp(24px,4vw,32px)}
.eyebrow{font-size:11.5px;font-weight:600;letter-spacing:.04em;text-transform:uppercase;color:var(--ink3)}
.band{background:var(--panel);border:1px solid var(--line);border-radius:12px;padding:18px 20px;display:grid;gap:10px}
.root{color:var(--ink2);font-size:13px}
.totals{display:flex;flex-wrap:wrap;gap:10px;margin:6px 0 0}
.totals div{flex:1 1 120px;border:1px solid var(--line);border-radius:8px;padding:8px 12px;background:var(--bg)}
.totals dt{font-size:12px;color:var(--ink2);text-transform:uppercase;letter-spacing:.04em}
.totals dd{margin:0;font-size:26px;font-weight:700;line-height:1.1;font-variant-numeric:tabular-nums}
.totals .open dd{color:var(--warn)}
.legend{display:flex;flex-wrap:wrap;gap:6px 12px;align-items:center;font-size:12.5px;color:var(--ink3)}
.problems{margin-top:20px;background:var(--warn-bg);color:var(--ink);border:1px solid var(--warn);border-left:5px solid var(--warn);border-radius:10px;padding:14px 16px}
.problems>h2{font-size:17px;color:var(--warn);margin-bottom:6px}
.pgroup+.pgroup{margin-top:12px}
.pgroup h3{font-size:14px;margin-bottom:4px}
.pgroup ul{margin:0;padding-left:18px}
.pgroup li{margin:3px 0;overflow-wrap:anywhere}
.pgroup code{background:var(--panel);font-size:12.5px}
h2.sec{font-size:13px;font-weight:600;letter-spacing:.05em;text-transform:uppercase;color:var(--ink2);margin:30px 0 0}
.site{background:var(--panel);border:1px solid var(--line);border-radius:12px;padding:16px 18px;margin-top:14px;min-width:0}
.shead{display:flex;flex-wrap:wrap;justify-content:space-between;gap:10px 16px;align-items:flex-start}
.shead h3{font-size:19px}
.smeta{display:flex;flex-wrap:wrap;gap:6px;margin-top:6px}
.chip{font-size:12px;border:1px solid var(--line2);border-radius:99px;padding:0 9px;color:var(--ink2);background:var(--panel2);white-space:nowrap}
.sum{display:flex;flex-wrap:wrap;gap:6px;align-items:center}
.bdg{font-family:ui-monospace,Menlo,Consolas,monospace;font-size:12px;font-weight:600;padding:1px 8px;border-radius:99px;background:var(--bad-bg);color:var(--bad);border:1px solid var(--bad);white-space:nowrap}
.bdg.prob{background:transparent;color:var(--bad);border:1px dashed var(--bad)}
.bdg.zero{background:transparent;color:var(--ink3);border:1px dashed var(--line2)}
.tiles{display:grid;grid-template-columns:repeat(auto-fill,minmax(230px,1fr));gap:10px;margin-top:14px}
.tile{display:flex;flex-direction:column;gap:6px;text-decoration:none;color:var(--ink);background:var(--bg);border:1px solid var(--line);border-radius:10px;padding:12px 14px;min-width:0}
.tile:hover{border-color:var(--accent)}
.tile.hot{background:var(--panel);border-left:5px solid var(--warn)}
.ptitle{font-weight:600;overflow-wrap:anywhere}
.tmeta{display:flex;flex-wrap:wrap;gap:6px;align-items:center;font-size:12.5px;color:var(--ink2)}
.calm{font-size:12.5px;color:var(--ink3)}
.empty{color:var(--ink3);margin:12px 0 0}
.vh{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
`

var indexTmpl = template.Must(template.New("index").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>pipi serve</title>
<style>` + indexCSS + `</style></head>
<body><main class="wrap">
<header class="band">
<div class="eyebrow"><a href="/">pipi serve</a> · workspace</div>
<h1>{{.Name}}</h1>
<code class="root">{{.Root}}</code>
<dl class="totals">
<div><dt>projects</dt><dd>{{len .Sites}}</dd></div>
<div><dt>pages</dt><dd>{{.Pages}}</dd></div>
<div><dt>cards</dt><dd>{{.Cards}}</dd></div>
<div class="open"><dt>open items</dt><dd>{{.Open}}</dd></div>
</dl>
<div class="legend"><span class="bdg">● n</span> open work items <span class="bdg prob">⚠ n</span> pipi check problems</div>
</header>
{{if .Problems}}<section class="problems" aria-labelledby="problems-head">
<h2 id="problems-head">pipi check: {{.Problems}} problem(s)</h2>
{{range .Sites}}{{if .Diags}}<div class="pgroup"><h3>{{.Title}}</h3><ul>{{range .Diags}}<li><code>{{.}}</code></li>{{end}}</ul></div>{{end}}{{end}}{{if .Other}}<div class="pgroup"><h3>Workspace and other files</h3><ul>{{range .Other}}<li><code>{{.}}</code></li>{{end}}</ul></div>{{end}}
</section>{{end}}
<h2 class="sec">Projects</h2>
{{if not .Sites}}<p class="empty">No projects in workspace.yaml.</p>{{end}}
{{range .Sites}}{{$a := .Alias}}<article class="site" aria-labelledby="site-{{.Alias}}">
<header class="shead">
<div>
<h3 id="site-{{.Alias}}">{{.Title}}</h3>
<div class="smeta"><span class="chip"><code>{{.Alias}}</code></span><span class="chip">theme {{.Theme}}</span></div>
</div>
<div class="sum">
<span class="bdg{{if not .Open}} zero{{end}}">● {{.Open}} open work items</span>
<span class="bdg prob{{if not .Diags}} zero{{end}}">⚠ {{len .Diags}} problem(s)</span>
</div>
</header>
<div class="tiles">{{range .Pages}}<a class="tile{{if .Open}} hot{{end}}" href="{{$.Prefix}}{{$a}}/{{.Name}}.html">
<span class="ptitle">{{.Title}}</span>
<span class="tmeta"><code>{{.Name}}</code><span>{{.Cards}} cards</span>{{if .Open}}<span class="bdg" title="{{.Open}} open work items">● {{.Open}}<span class="vh"> open work items</span></span>{{else}}<span class="calm">no open items</span>{{end}}</span>
</a>{{else}}<p class="empty">No pages.</p>{{end}}</div>
</article>
{{end}}
</main>
<script>` + reloadJS + `</script></body></html>`))

// rootTmpl is the landing page: one card per workspace, linking to its overview.
var rootTmpl = template.Must(template.New("root").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>pipi serve</title>
<style>` + indexCSS + `</style></head>
<body><main class="wrap">
<header class="band">
<div class="eyebrow">pipi serve · root</div>
<h1>{{.Name}}</h1>
<code class="root">{{.Root}}</code>
<div class="legend"><span class="bdg">● n</span> open work items <span class="bdg prob">⚠ n</span> pipi check problems</div>
</header>
<h2 class="sec">Workspaces</h2>
{{range .Workspaces}}<article class="site">
<header class="shead">
<div>
<h3><a href="{{.Prefix}}">{{.Name}}</a></h3>
<div class="smeta"><span class="chip">{{len .Sites}} projects</span></div>
</div>
<div class="sum">
<span class="bdg{{if not .Open}} zero{{end}}">● {{.Open}} open work items</span>
<span class="bdg prob{{if not .Problems}} zero{{end}}">⚠ {{.Problems}} problem(s)</span>
</div>
</header>
</article>
{{else}}<p class="empty">No workspaces here. A workspace is a folder with a workspace.yaml.</p>{{end}}
</main>
<script>` + reloadJS + `</script></body></html>`))

// serve renders on request from the source folders, never from out/.
func serve(root, only, addr string, publicHosts, transcripts []string, stdout, stderr io.Writer) int {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(stderr, "pipi serve: %v\n", err)
		return exitUsage
	}
	fmt.Fprintf(stdout, "pipi serve: http://%s/ (root %s)\n", ln.Addr(), root)
	if err := http.Serve(ln, handlerWith(root, only, transcripts, publicHosts...)); err != nil {
		fmt.Fprintf(stderr, "pipi serve: %v\n", err)
		return exitInvalid
	}
	return exitOK
}

// workspaces lists the workspace folders served: all under root, or only the one named.
func workspaces(root, only string) []string {
	var out []string
	for _, dir := range ws.Workspaces(root) {
		if only == "" || filepath.Base(dir) == only {
			out = append(out, dir)
		}
	}
	return out
}

// handler serves / (the workspaces), /<ws>/ (its overview), /<ws>/<project>/
// and /<ws>/<project>/<page>.html (pages), and /<ws>/<project>/img/<name> (pictures
// from the project's items/img). Workspaces are looked up per request,
// so a new workspace folder appears without a restart.
func handler(root, only string, publicHosts ...string) http.Handler {
	return handlerWith(root, only, nil, publicHosts...)
}

// handlerWith is handler with the transcript roots the work log reads sessions from.
func handlerWith(root, only string, transcripts []string, publicHosts ...string) http.Handler {
	mux := http.NewServeMux()
	works := &workServer{root: root, only: only, transcripts: transcripts, publicHosts: publicHosts}
	mux.HandleFunc("/_pipi/work", works.post)
	mux.HandleFunc("/_pipi/metrics", works.get)
	mux.HandleFunc("/_pipi/version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprint(w, fingerprint(root, workspaces(root, only)))
	})
	apis := &workspaceAPIs{byDir: map[string]*api.API{}}
	post := feedbackHandler(func(name string) *api.API {
		if d := servedDir(root, only, name); d != "" {
			return apis.get(d)
		}
		return nil
	}, publicHosts)
	list := feedbackListHandler(root, only, apis, publicHosts)
	mux.HandleFunc("/_pipi/feedback", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			list(w, r)
			return
		}
		post(w, r)
	})
	mux.HandleFunc("/_pipi/guide", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		fmt.Fprint(w, guide.Cards)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		path := strings.Trim(r.URL.Path, "/")
		if path == "" {
			_ = rootTmpl.Execute(w, rootView(root, only))
			return
		}
		parts := strings.Split(path, "/")
		if len(parts) > 4 || len(parts) == 4 && parts[2] != ws.ImageDir {
			http.NotFound(w, r)
			return
		}
		dir := ""
		for _, d := range workspaces(root, only) {
			if filepath.Base(d) == parts[0] {
				dir = d
			}
		}
		if dir == "" {
			http.NotFound(w, r)
			return
		}
		wsp, diags := ws.Load(dir)
		if len(parts) == 1 {
			_ = indexTmpl.Execute(w, indexView(dir, wsp, diags))
			return
		}
		if len(parts) == 4 {
			for _, s := range wsp.Sites {
				if s.Alias == parts[1] {
					serveImage(w, r, dir, s, parts[3])
					return
				}
			}
			http.NotFound(w, r)
			return
		}
		name := "index"
		if len(parts) == 3 {
			name = strings.TrimSuffix(parts[2], ".html")
			if name == "" {
				name = "index"
			}
		}
		for _, s := range wsp.Sites {
			if s.Alias != parts[1] {
				continue
			}
			for _, p := range s.Pages {
				if p.Name == name {
					crumbs := []render.Crumb{
						{Label: "root", Href: "/"},
						{Label: wsLabel(dir, wsp), Href: "/" + parts[0] + "/"},
						{Label: s.Title, Href: "/" + parts[0] + "/" + s.Alias + "/"},
					}
					work, werr := works.pageWork(s)
					servePage(w, p, onlySite(diags, dir, s), crumbs, "/"+parts[0]+"/"+s.Alias+"/", work, werr)
					return
				}
			}
		}
		http.NotFound(w, r)
	})
	return mux
}

// rootView lists the served workspaces with the same counts as their overviews.
func rootView(root, only string) rootData {
	v := rootData{Name: filepath.Base(root), Root: root}
	for _, dir := range workspaces(root, only) {
		wsp, diags := ws.Load(dir)
		v.Workspaces = append(v.Workspaces, indexView(dir, wsp, diags))
	}
	return v
}

// wsLabel is the workspace's title, or its folder name when it has none.
func wsLabel(dir string, w *ws.Workspace) string {
	if w.Title != "" {
		return w.Title
	}
	return filepath.Base(dir)
}

// indexView counts projects, pages, cards and open items, and files each problem
// under the project whose folder holds it.
func indexView(dir string, w *ws.Workspace, diags diag.List) indexData {
	v := indexData{Name: wsLabel(dir, w), Root: dir, Prefix: "/" + filepath.Base(dir) + "/", Problems: len(diags)}
	prefixes := make([]string, len(w.Sites))
	for i, s := range w.Sites {
		is := indexSite{Title: s.Title, Alias: s.Alias, Theme: s.Theme.Name}
		prefixes[i] = sitePrefix(dir, s)
		for _, p := range s.Pages {
			ip := indexPage{Name: p.Name, Title: p.Title, Cards: len(p.Cards)}
			if ip.Title == "" {
				ip.Title = p.Name
			}
			ip.Open = render.OpenWork(s.Theme, p.Cards)
			is.Pages = append(is.Pages, ip)
			is.Open += ip.Open
			v.Pages++
			v.Cards += ip.Cards
		}
		v.Open += is.Open
		v.Sites = append(v.Sites, is)
	}
	for _, d := range diags {
		i := -1
		for j, pre := range prefixes {
			if strings.HasPrefix(d.File, pre) {
				i = j
				break
			}
		}
		if i < 0 {
			v.Other = append(v.Other, d.String())
		} else {
			v.Sites[i].Diags = append(v.Sites[i].Diags, d.String())
		}
	}
	return v
}

// sitePrefix is the project's folder relative to the workspace, slash-separated, with a trailing slash.
func sitePrefix(root string, site *ws.Site) string {
	rel, _ := filepath.Rel(root, site.Dir)
	return filepath.ToSlash(rel) + "/"
}

// serveImage sends a picture from the project's items/img folder. Only a plain
// name of a served picture type is looked up, and a file whose real path lies
// outside the workspace (a symlink, say) is refused.
func serveImage(w http.ResponseWriter, r *http.Request, dir string, s *ws.Site, name string) {
	file, ok := s.ImageFile(dir, name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	// An SVG can carry script; the sandbox header keeps it inert if opened directly.
	w.Header().Set("Content-Type", ws.ImageTypes[strings.ToLower(filepath.Ext(name))])
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Pictures revalidate on each request, so a live reload answers 304 when unchanged.
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, name, info.ModTime(), f)
}

// servePage renders with validation problems as a banner instead of refusing,
// so a broken card does not blank the preview. base is the project's URL, where its pictures are.
func servePage(w http.ResponseWriter, p *ws.Page, diags diag.List, crumbs []render.Crumb, base string, work map[string]metrics.Summary, workErr error) {
	defer func() {
		if v := recover(); v != nil {
			log.Printf("render %s: %v", p.File, v)
			http.Error(w, fmt.Sprintf("render %s failed: %v\n\n%s", p.File, v, strings.Join(strs(diags), "\n")), http.StatusInternalServerError)
		}
	}()
	banner := strs(diags)
	if workErr != nil && !hasCode(diags, diag.Metrics) {
		banner = append(banner, "work log: "+workErr.Error())
	}
	html, err := render.Page(p, render.Options{Banner: banner, Script: reloadJS + feedbackJS, Crumbs: crumbs, ImgBase: base, Work: work})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(html)
}

// feedbackMaxBody bounds the JSON of a feedback POST; the text itself is capped at 2000 characters.
const feedbackMaxBody = 16 << 10

// feedbackHandler takes {site, id, text} from the page and adds the feedback
// line. The listener is loopback, but a page on another site can reach it from
// the browser, so a POST must name this server in its Host, be JSON and not come
// from another origin. The Host check comes first: a page that rebinds its own
// name to 127.0.0.1 sends a matching Origin, so only the name it asks for can
// tell it apart. A cross-site page cannot send application/json without a
// preflight, which this server never answers.
// workspaceAPIs keeps one api.API per workspace folder, so feedback posts to
// the same workspace share its write lock.
type workspaceAPIs struct {
	mu    sync.Mutex
	byDir map[string]*api.API
}

func (w *workspaceAPIs) get(dir string) *api.API {
	w.mu.Lock()
	defer w.mu.Unlock()
	if a, ok := w.byDir[dir]; ok {
		return a
	}
	a := api.New(dir)
	w.byDir[dir] = a
	return a
}

// feedbackHandler takes posts from the page's Feedback control. lookup finds the
// workspace the page belongs to; nil means no such workspace is served.
func feedbackHandler(lookup func(workspace string) *api.API, publicHosts []string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "GET, POST")
			feedbackErr(w, http.StatusMethodNotAllowed, "feedback takes GET or POST")
			return
		}
		if !jsonPostOK(w, r, publicHosts, "feedback") {
			return
		}
		var req struct{ Workspace, Site, ID, Text string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, feedbackMaxBody)).Decode(&req); err != nil {
			feedbackErr(w, http.StatusBadRequest, "body must be JSON with workspace, site, id and text")
			return
		}
		a := lookup(req.Workspace)
		if a == nil {
			feedbackErr(w, http.StatusNotFound, fmt.Sprintf("no workspace %q is served here", req.Workspace))
			return
		}
		res, err := a.AddFeedback(req.ID, req.Site, req.Text)
		if err != nil {
			feedbackErr(w, feedbackStatus(err), err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	}
}

// feedbackListItem is one feedback item as GET /_pipi/feedback lists it: the workspace
// it sits in, the URL of its card on the page, and the item itself.
type feedbackListItem struct {
	Workspace string `json:"workspace"`
	URL       string `json:"url"`
	api.FeedbackItem
}

// feedbackListHandler answers GET /_pipi/feedback with {count, feedback}: the
// feedback lines of the served workspaces, newest first. Query parameters:
// workspace (omit for every served one), site, since ("YYYY-MM-DD" or
// "YYYY-MM-DD HH:MM"), all=1 for resolved lines too, and limit for the newest
// few. A read gets the same Host check as a post: a page that rebinds its name
// to this server could otherwise read the comments.
func feedbackListHandler(root, only string, apis *workspaceAPIs, publicHosts []string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !allowedHost(r.Host, publicHosts) {
			feedbackErr(w, http.StatusForbidden, "feedback is accepted only under this server's host names")
			return
		}
		q := r.URL.Query()
		fq := api.FeedbackQuery{Site: q.Get("site"), Since: q.Get("since")}
		if v := q.Get("all"); v != "" {
			all, err := strconv.ParseBool(v)
			if err != nil {
				feedbackErr(w, http.StatusBadRequest, "all must be 1 or 0")
				return
			}
			fq.All = all
		}
		limit := 0
		if v := q.Get("limit"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				feedbackErr(w, http.StatusBadRequest, "limit must be a whole number, 0 or more; 0 is all")
				return
			}
			limit = n
		}
		name := q.Get("workspace")
		dirs := workspaces(root, only)
		if name != "" {
			d := servedDir(root, only, name)
			if d == "" {
				feedbackErr(w, http.StatusNotFound, fmt.Sprintf("no workspace %q is served here", name))
				return
			}
			dirs = []string{d}
		}
		out := []feedbackListItem{}
		siteFound := false
		for _, d := range dirs {
			items, err := apis.get(d).ListFeedback(fq)
			if name == "" && errors.Is(err, api.ErrNotFound) {
				continue // this workspace has no such site
			}
			if err != nil {
				feedbackErr(w, feedbackStatus(err), err.Error())
				return
			}
			siteFound = true
			for _, it := range items {
				wsName := filepath.Base(d)
				link := fmt.Sprintf("/%s/%s/%s.html#%s", wsName, it.Site, it.Page, render.Anchor(it.Kind, it.ID))
				out = append(out, feedbackListItem{Workspace: wsName, URL: link, FeedbackItem: it})
			}
		}
		if fq.Site != "" && !siteFound {
			feedbackErr(w, http.StatusNotFound, fmt.Sprintf("no site %q in any served workspace", fq.Site))
			return
		}
		slices.SortStableFunc(out, func(x, y feedbackListItem) int { return strings.Compare(y.At, x.At) })
		if limit > 0 && len(out) > limit {
			out = out[:limit]
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"count": len(out), "feedback": out})
	}
}

// servedDir is the folder of the served workspace called name, or "" when none is.
func servedDir(root, only, name string) string {
	for _, d := range workspaces(root, only) {
		if filepath.Base(d) == name {
			return d
		}
	}
	return ""
}

// allowedHost reports whether a request's Host names this server: a loopback
// name, or one given with --public-host. Host is checked, not only Origin, since
// a request can carry any Host it likes.
func allowedHost(hostport string, public []string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	switch {
	case strings.EqualFold(host, "localhost"), host == "127.0.0.1", host == "::1":
		return true
	}
	for _, p := range public {
		if strings.EqualFold(host, p) {
			return true
		}
	}
	return false
}

// feedbackStatus maps an api error kind to an HTTP status.
func feedbackStatus(err error) int {
	switch {
	case errors.Is(err, api.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, api.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, api.ErrInvalid), errors.Is(err, api.ErrAmbiguous):
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

// jsonPostOK is the check every POST from a page must pass: the Host names this
// server, the body is JSON, and any Origin is this server. what names the endpoint
// in the refusal.
func jsonPostOK(w http.ResponseWriter, r *http.Request, publicHosts []string, what string) bool {
	if !allowedHost(r.Host, publicHosts) {
		feedbackErr(w, http.StatusForbidden, what+" is accepted only under this server's host names")
		return false
	}
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		feedbackErr(w, http.StatusForbidden, "Content-Type must be application/json")
		return false
	}
	if o := r.Header.Get("Origin"); o != "" {
		if u, err := url.Parse(o); err != nil || !strings.EqualFold(u.Host, r.Host) {
			feedbackErr(w, http.StatusForbidden, what+" from another origin is refused")
			return false
		}
	}
	return true
}

// feedbackErr answers with JSON {"error": msg}, which the page shows inline.
func feedbackErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func strs(diags diag.List) []string {
	out := make([]string, len(diags))
	for i, d := range diags {
		out[i] = d.String()
	}
	return out
}

// fingerprint hashes path, size and mtime of every source file in the shared
// themes and the served workspaces, and the workspace folders themselves, so a
// new workspace also reloads. Only those folders are walked: root may be a home folder.
func fingerprint(root string, dirs []string) string {
	h := fnv.New64a()
	for _, dir := range dirs {
		fmt.Fprintln(h, dir)
	}
	for _, top := range append([]string{filepath.Join(root, "themes")}, dirs...) {
		_ = filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() && p != top && (d.Name() == "out" || d.Name() == ".git" || d.Name() == ".pipi") {
				return filepath.SkipDir
			}
			if info, err := d.Info(); err == nil && !d.IsDir() {
				fmt.Fprintf(h, "%s %d %d\n", p, info.Size(), info.ModTime().UnixNano())
			}
			return nil
		})
	}
	return fmt.Sprintf("%x", h.Sum64())
}
