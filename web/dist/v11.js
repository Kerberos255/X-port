/* Show XHTTP runtime defaults without saving them. */
function applyXHTTPDefaultHints(root){
 const hints=[
  ['#expert-xhttp-padding','100-1000（默认）'],
  ['#expert-xhttp-postbytes','1000000（默认）'],
  ['#expert-xhttp-buffered','30（默认）'],
  ['#expert-xhttp-streamsecs','20-80（默认）'],
  ['#expert-xhttp-method','POST（默认）'],
 ]
 for(const [selector,placeholder] of hints){
  const input=root.querySelector(selector)
  if(!input)continue
  const current=String(input.getAttribute('value')||'').trim()
  if(current===''||(selector==='#expert-xhttp-buffered'&&current==='0')){
   input.setAttribute('value','')
   input.setAttribute('placeholder',placeholder)
   input.classList.add('xhttp-default-hint')
  }
 }
}

/* Structured fallbacks and editable global Xray sections. */
const fallbackKnownKeysV11=new Set(['name','alpn','path','dest','xver'])

function fallbackRuleHTMLV11(rule={}){
 const extras={}
 for(const [k,v] of Object.entries(rule||{}))if(!fallbackKnownKeysV11.has(k))extras[k]=v
 const dest=rule?.dest??''
 return `<div class="fallback-rule" data-extra="${esc(encodeURIComponent(JSON.stringify(extras)))}">
  <label>Name<input data-fallback-key="name" value="${esc(String(rule?.name??''))}" placeholder="可选"></label>
  <label>ALPN<input data-fallback-key="alpn" value="${esc(String(rule?.alpn??''))}" placeholder="例如 h2"></label>
  <label>Path<input data-fallback-key="path" value="${esc(String(rule?.path??''))}" placeholder="例如 /ws"></label>
  <label>Dest <span class="required-mark">*</span><input data-fallback-key="dest" value="${esc(String(dest))}" placeholder="80 / 127.0.0.1:8080 / @socket" required></label>
  <label>xver<input data-fallback-key="xver" type="number" min="0" max="2" step="1" value="${Number(rule?.xver||0)}"></label>
  <button type="button" class="icon-btn danger-icon fallback-remove" title="删除 Fallback">×</button>
 </div>`
}

function fallbackSectionHTMLV11(raw){
 let rules=[]
 try{const parsed=JSON.parse(raw||'[]');if(Array.isArray(parsed))rules=parsed}catch{}
 return `<div class="expert-section fallback-section"><div class="expert-section-title">Fallbacks <small>RAW/TCP + TLS</small></div>
  <textarea id="expert-fallbacks" class="fallback-json-source" spellcheck="false">${esc(raw||'[]')}</textarea>
  <p class="muted tiny full expert-note">按顺序匹配；Dest 必填。xver=1/2 仅在下游支持 PROXY Protocol 时开启。</p>
  <div class="fallback-rules">${rules.map(fallbackRuleHTMLV11).join('')}</div>
  <div class="fallback-actions"><button type="button" class="btn ghost fallback-add">＋ 添加 Fallback</button></div>
 </div>`
}

function upgradeFallbackEditor(root){
 const source=root.querySelector('#expert-fallbacks')
 if(!source)return
 const raw=source.value||source.textContent||'[]'
 const oldContainer=source.closest('label')||source
 oldContainer.remove()
 const sections=[...root.querySelectorAll('.expert-section')]
 const tls=sections.find(s=>String(s.querySelector('.expert-section-title')?.textContent||'').trim().startsWith('TLS'))
 const common=sections.find(s=>String(s.querySelector('.expert-section-title')?.textContent||'').trim().startsWith('通用'))
 const holder=document.createElement('template')
 holder.innerHTML=fallbackSectionHTMLV11(raw)
 const node=holder.content.firstElementChild
 if(tls)tls.after(node)
 else if(common)common.after(node)
 else root.append(node)
}

function fallbackExtraV11(row){
 try{return JSON.parse(decodeURIComponent(row.dataset.extra||'%7B%7D'))||{}}catch{return {}}
}
function fallbackValueV11(row,key){return String(row.querySelector(`[data-fallback-key="${key}"]`)?.value||'').trim()}
function collectFallbacksV11(section){
 const rows=[...section.querySelectorAll('.fallback-rule')]
 if(rows.length>64)throw new Error('Fallback 最多 64 条')
 return rows.map((row,index)=>{
  const rule=fallbackExtraV11(row)
  for(const key of ['name','alpn','path']){
   const value=fallbackValueV11(row,key)
   if(value)rule[key]=value;else delete rule[key]
  }
  const dest=fallbackValueV11(row,'dest')
  if(!dest)throw new Error(`第 ${index+1} 条 Fallback 的 Dest 不能为空`)
  if(/^\d+$/.test(dest)){
   const port=Number(dest)
   if(port<1||port>65535)throw new Error(`第 ${index+1} 条 Fallback 的端口必须在 1-65535`)
   rule.dest=port
  }else rule.dest=dest
  const xverText=fallbackValueV11(row,'xver')
  const xver=xverText===''?0:Number(xverText)
  if(!Number.isInteger(xver)||xver<0||xver>2)throw new Error(`第 ${index+1} 条 Fallback 的 xver 只能是 0、1、2`)
  if(xver)rule.xver=xver;else delete rule.xver
  return rule
 })
}
function syncFallbackSourceV11(section,showError=false){
 const source=section?.querySelector('#expert-fallbacks')
 if(!source)return true
 try{
  const next=JSON.stringify(collectFallbacksV11(section),null,2)
  if(source.value!==next){
   source.value=next
   // The account editor saves only explicitly modified expert controls.
   // Structured add/remove/input actions must notify that editor too.
   source.dispatchEvent(new Event('change',{bubbles:true}))
  }
  return true
 }catch(err){if(showError)toast(err.message,true);return false}
}

document.addEventListener('click',e=>{
 const add=e.target.closest('.fallback-add')
 if(add){
  const section=add.closest('.fallback-section'),list=section?.querySelector('.fallback-rules')
  if(!list)return
  if(list.querySelectorAll('.fallback-rule').length>=64){toast('Fallback 最多 64 条',true);return}
  list.insertAdjacentHTML('beforeend',fallbackRuleHTMLV11({xver:0}));syncFallbackSourceV11(section);return
 }
 const remove=e.target.closest('.fallback-remove')
 if(remove){const section=remove.closest('.fallback-section');remove.closest('.fallback-rule')?.remove();syncFallbackSourceV11(section)}
})
document.addEventListener('input',e=>{const section=e.target.closest?.('.fallback-section');if(section)syncFallbackSourceV11(section)})
let xrayGlobalLoadedV11=false
let globalReadIDV11=0,globalDraftRevisionV11=0,globalSavingV11=false
function injectGlobalXrayEditorV11(){
 if(document.querySelector('#xray-global-config-panel'))return
 const page=document.querySelector('#page-xray'),log=page?.querySelector('.log-panel')
 if(!page||!log)return
 const panel=document.createElement('article')
 panel.className='panel global-xray-panel'
 panel.id='xray-global-config-panel'
 panel.innerHTML=`<div class="panel-head"><div><span class="kicker">ADVANCED CONFIG</span><h2>全局 Xray 高级配置</h2></div><div class="button-row compact xray-editor-tools"><span id="xray-global-state" class="status"><i></i>未读取</span><button id="format-xray-global" class="btn ghost" type="button">格式化</button></div></div>
  <p class="muted tiny" id="xray-global-help">仅编辑 routing / dns / outbounds / policy，入站和端口在「账号」页管理。</p>
  <textarea id="xray-global-config" class="global-config-editor" aria-label="全局 Xray 高级配置 JSON" aria-describedby="xray-global-help xray-global-apply-note" spellcheck="false" placeholder='{"routing":{},"dns":{},"outbounds":[],"policy":{}}'></textarea>
  <div class="global-config-actions"><p class="muted tiny" id="xray-global-apply-note">未保留的区段会被移除；校验通过后重启 Xray。</p><div class="global-config-buttons"><button id="reload-xray-global" class="btn ghost" type="button">重新读取</button><button id="save-xray-global" class="btn primary" type="button" aria-describedby="xray-global-apply-note">验证并应用</button></div></div>`
 log.parentNode.insertBefore(panel,log)
 panel.querySelector('#xray-global-config').addEventListener('input',()=>{
  globalDraftRevisionV11++
  globalStateV11('未保存')
 })
 panel.querySelector('#format-xray-global').onclick=()=>{
  const editor=panel.querySelector('#xray-global-config')
  if(!editor.value.trim())return
  try{
   const before=editor.value
   editor.value=JSON.stringify(parseGlobalXrayEditorV11(),null,2)
   if(editor.value!==before){globalDraftRevisionV11++;globalStateV11('未保存')}
  }
  catch(err){toast(err.message,true)}
 }
 panel.querySelector('#reload-xray-global').onclick=()=>loadGlobalXrayConfigV11(true)
 panel.querySelector('#save-xray-global').onclick=saveGlobalXrayConfigV11
}
function globalStateV11(text,ok=false){
 const el=document.querySelector('#xray-global-state');if(!el)return
 el.className=`status ${ok?'ok':''}`;el.innerHTML=`<i></i>${esc(text)}`
}
async function loadGlobalXrayConfigV11(force=false){
 injectGlobalXrayEditorV11()
 if(globalSavingV11||(!force&&(xrayGlobalLoadedV11||globalDraftRevisionV11)))return
 const editor=document.querySelector('#xray-global-config');if(!editor)return
 const id=++globalReadIDV11,revision=globalDraftRevisionV11,before=editor.value
 globalStateV11('读取中')
 try{
  const d=await api('/api/xray/config')
  if(id!==globalReadIDV11)return
  if(revision!==globalDraftRevisionV11||editor.value!==before){globalStateV11('未保存');return}
  editor.value=JSON.stringify(d.config||{},null,2)
  xrayGlobalLoadedV11=true;globalStateV11('已读取',true)
 }catch(err){
  if(id!==globalReadIDV11)return
  if(revision!==globalDraftRevisionV11||editor.value!==before){globalStateV11('未保存');return}
  globalStateV11('读取失败');toast(err.message,true)
 }
}
function parseGlobalXrayEditorV11(){
 const raw=document.querySelector('#xray-global-config')?.value||'{}'
 let value
 try{value=JSON.parse(raw)}catch(err){throw new Error(`JSON 格式错误：${err.message}`)}
 if(!value||Array.isArray(value)||typeof value!=='object')throw new Error('全局 Xray 高级配置必须是 JSON 对象')
 const allowed=new Set(['routing','dns','outbounds','policy'])
 for(const key of Object.keys(value))if(!allowed.has(key))throw new Error(`${key} 不允许在这里编辑；仅支持 routing / dns / outbounds / policy`)
 return value
}
async function saveGlobalXrayConfigV11(){
 const button=document.querySelector('#save-xray-global')
 const editor=document.querySelector('#xray-global-config')
 if(globalSavingV11)return
 const revision=globalDraftRevisionV11,before=editor.value
 const draftChanged=()=>revision!==globalDraftRevisionV11||editor.value!==before
 let config
 try{config=parseGlobalXrayEditorV11()}
 catch(err){toast(err.message,true);return}
 if(!await XportOperation.ask({
  title:'确认应用 Xray 高级配置',
  detail:'先校验配置，通过后将重启 Xray。若新配置启动失败，会尝试恢复旧配置。',
  confirmText:'验证并应用'
 }))return
 if(draftChanged()){toast('草稿已更改，请重新确认应用',true);return}
 globalSavingV11=true
 globalReadIDV11++
 button.disabled=true
 globalStateV11('验证中')
 try{
  await XportOperation.run({
   title:'正在应用 Xray 高级配置',detail:'校验 JSON、执行 Xray 配置测试并重启',
   perform:()=>applyConfirmedMutationV3(
    ()=>api('/api/xray/config',{method:'PUT',body:JSON.stringify({config})}),
    async()=>{
     const fresh=await api('/api/xray/config')
     return sameJSONV3(fresh.config,config)
    }),
   verify:async()=>{
    const fresh=await api('/api/xray/config')
    if(!sameJSONV3(fresh.config,config))
     throw uncertainMutationV3('最新 Xray 高级配置与提交内容不一致')
    await confirmXrayReadyV3()
    const changed=draftChanged()
    if(!changed)editor.value=JSON.stringify(fresh.config||{},null,2)
    globalStateV11(changed?'未保存':'已应用',!changed)
    xrayGlobalLoadedV11=true
   }
  })
  toast('全局 Xray 高级配置已应用')
 }catch(err){globalStateV11('应用结果待核对');toast(err.message,true)}
 finally{globalSavingV11=false;button.disabled=false}
}

function initV11(){
 injectGlobalXrayEditorV11()
 document.addEventListener('click',e=>{
  if(e.target.closest?.('#nav [data-page="xray"]'))setTimeout(()=>loadGlobalXrayConfigV11(false),0)
 })
 if(window.state?.page==='xray')void loadGlobalXrayConfigV11(false)
}
initV11()
