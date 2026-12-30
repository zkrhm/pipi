(function(){
var t=document.getElementById("navtoggle"),n=document.getElementById("nav");
if(t&&n)t.addEventListener("click",function(){t.setAttribute("aria-expanded",n.classList.toggle("open"))});
document.querySelectorAll(".copy").forEach(function(b){b.addEventListener("click",function(){
var c=b.parentNode.querySelector("code");if(!c||!navigator.clipboard)return;
navigator.clipboard.writeText(c.textContent).then(function(){var l=b.textContent;b.textContent="✓";setTimeout(function(){b.textContent=l},1200)})})});
// slug turns a filter value into a file-name part: accents folded, then lowercase a-z0-9 joined by "-".
function slug(v){return v.normalize("NFD").replace(/[̀-ͯ]/g,"").toLowerCase().replace(/[^a-z0-9]+/g,"-").replace(/^-|-$/g,"")}
// part names a filter dimension: "all" when nothing is selected, "none" for a selected value with no name (tanpa owner).
function part(vs){if(!vs||!vs.length)return "all";return vs.map(function(v){return slug(v)||"none"}).join("-")}
function pad(n){return (n<10?"0":"")+n}
// The export converts the rendered card back to Markdown.
var BLOCK=/^(P|DIV|UL|OL|PRE|TABLE|BLOCKQUOTE|H[1-6]|DETAILS|FIGURE|FIGCAPTION|SECTION|DL|DD|DT)$/;
function hashes(n){return new Array(n+1).join("#")}
function ownText(n){var s="";n.childNodes.forEach(function(c){if(c.nodeType===3)s+=c.nodeValue});return s.replace(/\s+/g," ").trim()}
// wrap puts a emphasis marker around s, outside any surrounding space.
function wrap(m,s){var t=s.trim();if(!t)return s;return s.match(/^\s*/)[0]+m+t+m+s.match(/\s*$/)[0]}
function inl(n){var s="";n.childNodes.forEach(function(c){s+=inlNode(c)});return s}
function inlNode(c){
if(c.nodeType===3)return c.nodeValue.replace(/\s+/g," ");
if(c.nodeType!==1)return "";
var t=c.tagName,k=c.getAttribute("class")||"";
if(t==="BR")return "  \n";
if(t==="STRONG"||t==="B")return wrap("**",inl(c));
if(t==="EM"||(t==="I"&&!c.hasAttribute("aria-hidden")))return wrap("*",inl(c));
if(t==="CODE")return "`"+c.textContent+"`";
// [[ID]] renders as a link with a status chip; the chip's symbol is not part of the reference.
if(t==="A"&&/(^|\s)ref(\s|$)/.test(k))return "[["+ownText(c)+"]]";
if(t==="A")return "["+inl(c)+"]("+c.getAttribute("href")+")";
// A status chip is `*symbol*Label`, the source form of a table status cell.
if(t==="SPAN"&&/(^|\s)chip(\s|$)/.test(k)){var i=c.querySelector("i");return i?"*"+i.textContent+"*"+ownText(c):ownText(c)}
return inl(c);
}
// blocks converts the children of n: runs of inline nodes become one paragraph; the card's own
// header parts and the details summary (a UI label) are left out.
function blocks(n){var out=[],run="";
function flush(){var s=run.trim();if(s)out.push(s);run=""}
n.childNodes.forEach(function(c){
if(c.nodeType===1&&(c.tagName==="SUMMARY"||c.matches(".chead,.head,.who,.fb")))return;
if(c.nodeType===1&&BLOCK.test(c.tagName)){flush();var b=block(c);if(b)out.push(b);return}
run+=inlNode(c)});
flush();return out.join("\n\n")}
function hasBlock(el){return Array.from(el.children).some(function(c){return BLOCK.test(c.tagName)})}
function block(el){var t=el.tagName;
// Body headings go one level below the card title (###), so the item nests under its ## ID.
if(/^H[1-6]$/.test(t))return hashes(Math.min(Number(t.charAt(1))+1,6))+" "+inl(el).trim();
if(t==="P")return inl(el).trim();
if(t==="UL"||t==="OL")return listMd(el);
if(t==="BLOCKQUOTE")return blocks(el).split("\n").map(function(l){return l?"> "+l:">"}).join("\n");
if(t==="PRE")return fence(el,"");
if(t==="TABLE")return table(el);
if(t==="DL"){var kv=[],key="";Array.from(el.children).forEach(function(c){if(c.tagName==="DT")key=inl(c).trim();else if(c.tagName==="DD")kv.push("- **"+key+":** "+inl(c).trim())});return kv.join("\n")}
if(t==="DETAILS"){
// A ```details block renders as a summary and a code block; its source fence is kept.
var pre=el.querySelector("pre");
if(pre)return fence(pre,"details");
// A table's fold keeps its caption in the summary; other folds keep no summary text.
if(el.classList.contains("tblfold")){var sm=el.querySelector("summary");return [sm?inl(sm).trim():"",blocks(el)].filter(Boolean).join("\n\n")}
return blocks(el)}
// An option is one line: title, what happens, risk and the recommended mark, separated by spaces.
if(el.classList.contains("opt"))return Array.from(el.childNodes).map(function(c){return inlNode(c).trim()}).filter(Boolean).join(" ");
// A callout keeps its kind and title as `> [!kind] Title`, its body quoted below.
if(el.classList.contains("callout")){
var kind=Array.from(el.classList).filter(function(k){return k!=="callout"})[0]||"note",cl=el.cloneNode(true),tt=cl.querySelector(":scope > b");
var title=tt?inl(tt).trim():"";if(tt)tt.remove();
var body=blocks(cl),lines=["> [!"+kind+"] "+title];
if(body)lines.push(">",body.split("\n").map(function(l){return l?"> "+l:">"}).join("\n"));
return lines.join("\n")}
if(hasBlock(el))return blocks(el);
return inl(el).trim();
}
function listMd(el){var ord=el.tagName==="OL",n=0;
return Array.from(el.children).filter(function(c){return c.tagName==="LI"}).map(function(li){n++;
var m=ord?n+". ":"- ",ind=new Array(m.length+1).join(" "),cb=li.querySelector(":scope>input[type=checkbox]"),body=(cb?(cb.checked?"[x] ":"[ ] "):"")+blocks(li);
return body.split("\n").map(function(l,i){return i===0?m+l:(l?ind+l:"")}).join("\n")}).join("\n")}
// fence writes a code block; prefix is "details" for a ```details block, the language follows it.
function fence(pre,prefix){var code=pre.querySelector("code"),txt=(code||pre).textContent.replace(/\n$/,""),m=code&&code.className.match(/language-(\S+)/);
var info=prefix+(m?(prefix?" ":"")+m[1]:""),f=txt.indexOf("```")>=0?"````":"```";
return f+info+"\n"+txt+"\n"+f}
function table(t){var rows=Array.from(t.querySelectorAll("tr")).map(function(tr){return Array.from(tr.children).map(function(c){return inl(c).replace(/\s+/g," ").trim().replace(/\|/g,"\\|")})});
if(!rows.length)return "";
var w=Math.max.apply(null,rows.map(function(r){return r.length}));
rows=rows.map(function(r){while(r.length<w)r.push("");return r});
var row=function(r){return "| "+r.join(" | ")+" |"};
return [row(rows[0]),row(rows[0].map(function(){return "---"}))].concat(rows.slice(1).map(row)).join("\n")}
// item is one card as a Markdown item: IDs and metadata from the card's labels and data-f-* values,
// then the title and body.
function item(c){
var id=c.querySelector(".cid").textContent.trim(),eid=c.querySelector(".eid"),ext="-",upd="-";
if(eid){var p=eid.textContent.split(" · ");ext=p[0];upd=p.slice(1).join(" · ")||"-"}
var chips=c.querySelectorAll(".chead > .chip"),chip=chips[chips.length-1],kind=c.id.charAt(0)==="d"?"decision":(c.getAttribute("data-f-type")||"").split("|").filter(Boolean)[0]||"work",sys=c.querySelector(".sys"),owners=(c.getAttribute("data-f-owner")||"").split("|").filter(Boolean),head=c.querySelector(".head");
var body=blocks(c);
return "## "+id+"\n\n- **External ID:** "+ext+"\n- **Internal ID:** "+id+"\n- **Kind:** "+kind+
"\n- **Status:** "+(chip?ownText(chip):"-")+"\n- **System:** "+(sys?sys.textContent.trim():"-")+"\n- **Owner:** "+(owners.length?owners.join(", "):"-")+
"\n- **Update:** "+upd+"\n\n### "+(head?inl(head).trim():"")+(body?"\n\n"+body:"")}
function save(text,name){var u=URL.createObjectURL(new Blob([text],{type:"text/markdown;charset=utf-8"})),a=document.createElement("a");
a.href=u;a.download=name;document.body.appendChild(a);a.click();a.remove();setTimeout(function(){URL.revokeObjectURL(u)},1000)}
// cardByID is the card whose ID is k, ignoring case.
function cardByID(k){k=k.toUpperCase();return Array.prototype.find.call(document.querySelectorAll("article.card"),function(c){return c.querySelector(".cid").textContent.trim().toUpperCase()===k})||null}
// jump shows the card named in the search box (a leading # is optional). A card hidden by its block's filter gets that
// filter cleared first; then the card is scrolled to and flashed. A key with no card says so in the message line.
function jump(inp,msg){var k=inp.value.replace(/^\s*#/,"").trim();msg.textContent="";if(!k)return;
var c=cardByID(k);if(!c){msg.textContent=inp.getAttribute("data-nf")+": #"+k;return}
if(c.hidden)F.forEach(function(f){if(f.blk.contains(c))f.clear()});
c.scrollIntoView({block:"center",behavior:"instant"});c.classList.add("hit");setTimeout(function(){c.classList.remove("hit")},1500)}
var fab=document.getElementById("ffab"),badge=fab&&fab.querySelector(".fbadge"),F=[],cur=-1,open=false,busy=false;
document.querySelectorAll(".fblock").forEach(function(blk,i){
var panel=blk.querySelector(".fpanel"),opener=blk.querySelector(".fopen"),list=blk.querySelector(".cards"),sels=panel.querySelectorAll("select"),btns=panel.querySelectorAll("button.fbtn"),out=panel.querySelector(".fcount"),reset=panel.querySelector(".freset"),dl=panel.querySelector(".fdl"),close_=panel.querySelector(".fclose");
var cards=list.querySelectorAll(".card");
panel.id="fpanel-"+i;
opener.hidden=false;
// picked maps a dimension to its chosen values: a card matches a dimension if it has any of them (OR),
// and all picked dimensions (AND).
function picked(){var m={};function add(k,v){(m[k]=m[k]||[]).push(v)}
sels.forEach(function(s){if(s.value)add(s.getAttribute("data-f"),s.value)});
btns.forEach(function(b){if(b.getAttribute("aria-pressed")==="true")add(b.getAttribute("data-f"),b.getAttribute("data-v"))});
return m}
// exportFile is the block's cards that pass the filter as Markdown, named {project}-{assignee}-export-YYYYMMDD.md:
// project is the system filter, assignee the owner filter.
function exportFile(){var m=picked(),d=new Date(),iso=d.getFullYear()+"-"+pad(d.getMonth()+1)+"-"+pad(d.getDate()),items=[];
cards.forEach(function(c){if(!c.hidden)items.push(item(c))});
var fl=Object.keys(m).map(function(k){return k+"="+m[k].join(",")}).join(", ");
var text="# "+panel.querySelector("h3").textContent+"\n\nExported "+iso+" · "+items.length+" items\nFilter: "+(fl||"none")+"\n\n"+items.join("\n\n")+"\n";
return {text:text,name:part(m.system)+"-"+part(m.owner)+"-export-"+iso.replace(/-/g,"")+".md"}}
// apply(user): user is true for a change made in the panel; then a block that the change
// shrank out of the viewport is scrolled back to its start (instantly, so place() sees it there),
// and place() keeps this block for that call.
function apply(user){var m=picked(),keys=Object.keys(m),n=0;
cards.forEach(function(c){var ok=keys.every(function(k){var a=c.getAttribute("data-f-"+k)||"";return m[k].some(function(v){return a.indexOf("|"+v+"|")>=0})});c.hidden=!ok;if(ok)n++});
var on=keys.length>0;
out.textContent=on?n+" "+out.getAttribute("data-of")+" "+cards.length:"";reset.hidden=!on;
if(user){var r=blk.getBoundingClientRect();if(r.bottom<=0||r.top>=innerHeight)blk.scrollIntoView({block:"start",behavior:"instant"})}
place(user?i:-1)}
sels.forEach(function(s){s.addEventListener("change",function(){apply(true)})});
btns.forEach(function(b){b.addEventListener("click",function(){b.setAttribute("aria-pressed",b.getAttribute("aria-pressed")==="true"?"false":"true");apply(true)})});
function clearAll(){sels.forEach(function(s){s.value=""});btns.forEach(function(b){b.setAttribute("aria-pressed","false")})}
reset.addEventListener("click",function(){clearAll();apply(true)});
var q=panel.querySelector(".fq"),qm=panel.querySelector(".fqmsg");
q.addEventListener("keydown",function(e){if(e.key==="Enter"){e.preventDefault();jump(q,qm)}});
dl.addEventListener("click",function(){var f=exportFile();save(f.text,f.name)});
close_.addEventListener("click",function(){close(back())});
opener.addEventListener("click",function(){blk.scrollIntoView({block:"start",behavior:"instant"});openPanel(i)});
// Tab or Shift+Tab out of the panel closes it; the browser has already moved focus.
panel.addEventListener("focusout",function(e){var t=e.relatedTarget;if(open&&!busy&&t&&!panel.contains(t)&&!fab.contains(t)&&!(t.closest&&t.closest(".fopen")))close(null)});
F.push({blk:blk,panel:panel,opener:opener,heading:panel.querySelector("h3"),apply:apply,clear:function(){clearAll();apply(false)},
first:function(){return panel.querySelector("select,button.fbtn")||close_},
active:function(){return [].filter.call(sels,function(s){return s.value}).length+[].filter.call(btns,function(b){return b.getAttribute("aria-pressed")==="true"}).length}});
});
// The block in view is the one with the most of its height inside the viewport. A block whose
// cards are all filtered out has no height, so it counts when its top edge is in view. While the
// panel is open it keeps its block as long as that block is still in view.
function inView(f){var r=f.blk.getBoundingClientRect();return r.bottom>0&&r.top<innerHeight}
function pick(){if(open&&cur>=0&&inView(F[cur]))return cur;
var best=-1,bh=-1;F.forEach(function(f,i){if(!inView(f))return;var r=f.blk.getBoundingClientRect();
var h=Math.min(r.bottom,innerHeight)-Math.max(r.top,0);if(h>bh){bh=h;best=i}});return best}
// place shows the button only while a filtered block is in view and points the panel and the
// badge at that block. An open panel follows the block in view; focus moves with it.
// pin, when given, is the block to keep (a change or an explicit open made it the block of interest).
function place(pin){var i=pin>=0?pin:pick();
if(i<0){var to=null,lost=open&&cur>=0&&F[cur].panel.contains(document.activeElement);
// Focus was in the panel: return it to the block's trigger if that is on screen, else drop it
// (a trigger far off screen would make the next Tab jump back to it).
if(lost){var o=F[cur].opener.getBoundingClientRect();if(o.bottom>0&&o.top<innerHeight)to=F[cur].opener;else document.activeElement.blur()}
cur=-1;fab.hidden=true;close(to);return}
fab.hidden=false;
if(i!==cur){var moved=open&&cur>=0&&F[cur].panel.contains(document.activeElement);
busy=true;cur=i;F.forEach(function(f,j){f.panel.hidden=!(open&&j===i)});
fab.setAttribute("aria-controls",F[i].panel.id);
if(moved)F[i].heading.focus({preventScroll:true});busy=false}
var n=F[i].active();badge.textContent=n;badge.hidden=!n}
function back(){return fab.hidden?F[cur].opener:fab}
// openPanel focuses the panel before placing it, and place(i) keeps block i while it is open.
function openPanel(i){if(i===undefined)i=cur;if(i<0)return;busy=true;cur=i;open=true;F.forEach(function(f,j){f.panel.hidden=j!==i});busy=false;
fab.setAttribute("aria-expanded","true");F[i].first().focus({preventScroll:true});place(i)}
// close sets open first, so focus leaving the hidden panel does not re-enter here.
function close(to){if(!open)return;open=false;F.forEach(function(f){f.panel.hidden=true});fab.setAttribute("aria-expanded","false");if(to)to.focus({preventScroll:true})}
if(fab&&F.length){
// Filters restored by the browser (form state on reload or back) are applied once the page is up.
F.forEach(function(f){f.apply(false)});
addEventListener("pageshow",function(){F.forEach(function(f){f.apply(false)})});
fab.addEventListener("click",function(){if(open)close(fab);else openPanel()});
document.addEventListener("click",function(e){if(!open)return;var t=e.target;if(F[cur].panel.contains(t)||fab.contains(t)||(t.closest&&t.closest(".fopen")))return;close(null)});
document.addEventListener("keydown",function(e){if(open&&e.key==="Escape")close(back())});
var queued=false;
function queue(){if(!queued){queued=true;requestAnimationFrame(function(){queued=false;place()})}}
addEventListener("scroll",queue,{passive:true});addEventListener("resize",queue)}
})();
