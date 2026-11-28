let xportGeodata=null
let xportSelfUpdate=null
let xrayRollback=null
const xportThemeKey='xport-theme'

function applyTheme(theme){
 const value=theme==='light'?'light':'dark'
 document.documentElement.dataset.theme=value
 document.documentElement.style.colorScheme=value
 localStorage.setItem(xportThemeKey,value)
 const meta=document.querySelector('meta[name="theme-color"]');if(meta)meta.content=value==='light'?'#f4f7fb':'#070b12'
 const b=$('#theme-toggle');if(b){b.querySelector('.theme-icon').textContent=value==='light'?'☾':'☀';b.querySelector('.theme-label').textContent=value==='light'?'夜间模式':'白天模式';b.title=value==='light'?'切换到夜间模式':'切换到白天模式'}
}
applyTheme(localStorage.getItem(xportThemeKey)||'dark')

async function exportAccounts(){
 let host
 try{
  host=await XportOperation.input({
   title:'批量导出账号',
   detail:'请输入导出链接使用的服务器域名或 IP。',
   defaultValue:location.hostname||'',placeholder:'example.com',
   confirmText:'开始导出'
  })
 }catch(err){toast(err.message,true);return}
 if(host===null)return
 if(!host.trim()){toast('服务器域名 / IP 不能为空',true);return}
 location.href='/api/accounts/export?host='+encodeURIComponent(host.trim())
}

async function checkGeodata(manual=false){
 const cur=$('#geodata-current'),latest=$('#geodata-latest'),stateEl=$('#geodata-state'),btn=$('#update-geodata')
 if(!cur||!latest||!stateEl||!btn)return
 latest.textContent='检查中';btn.disabled=true
 try{
  const d=await api('/api/xray/geodata');xportGeodata=d
  cur.textContent=d.current||'未由 X-port 管理';latest.textContent=d.latest||'—'
  stateEl.className=`status ${d.available?'update-available':'ok'}`;stateEl.innerHTML=`<i></i>${d.available?'可更新':'已是最新'}`
  btn.disabled=!d.available;btn.textContent=d.available?'更新 GeoData':'已是最新'
  if(manual)toast(d.available?'发现 GeoData 更新':'GeoData 已是最新')
 }catch(e){xportGeodata=null;latest.textContent='检查失败';stateEl.className='status bad';stateEl.innerHTML='<i></i>检查失败';if(manual)toast(e.message,true)}
}

async function updateGeodata(){
 if(!xportGeodata?.available){await checkGeodata(true);if(!xportGeodata?.available)return}
 const target=String(xportGeodata.latest||'')
 if(!await XportOperation.ask({
  title:'确认更新 GeoData',
  detail:'将 geoip.dat / geosite.dat 更新到 '+target+'？\n两个文件会一起替换，Xray 重启失败自动回滚。',
  confirmText:'确认更新'
 }))return
 const b=$('#update-geodata')
 if(b)b.disabled=true
 try{
  const result=await XportOperation.run({
   title:'正在更新 GeoData',detail:'替换规则文件并验证 Xray 启动状态',
   perform:()=>applyConfirmedMutationV3(
    ()=>api('/api/xray/geodata',{method:'POST',body:'{}'}),
    async()=>{
     const d=await api('/api/xray/geodata')
     return Boolean(target&&String(d.current)===target)
    }),
   verify:async()=>{await confirmXrayReadyV3()}
  })
  await checkGeodata(false)
  toast('GeoData 已更新到 '+target+(result.xrayReady===false?'（Xray 状态已重新核对）':'')) 
 }catch(err){toast('GeoData 更新结果未确认：'+err.message,true)}
 finally{if(b){b.disabled=!xportGeodata?.available;b.textContent=xportGeodata?.available?'更新 GeoData':'已是最新'}}
}

function renderXrayUpdateState(d,error=''){
 const stateEl=$('#xray-page-update-state'),cur=$('#xray-page-update-current'),latest=$('#xray-page-update-latest'),note=$('#xray-page-update-note'),btn=$('#xray-page-do-update')
 if(!stateEl||!cur||!latest||!note||!btn)return
 if(error){stateEl.className='status bad';stateEl.innerHTML='<i></i>检查失败';latest.textContent='—';note.textContent=error;note.hidden=false;btn.disabled=true;btn.textContent='更新 Xray';return}
 if(!d){btn.disabled=true;btn.textContent='更新 Xray';stateEl.className='status';stateEl.innerHTML='<i></i>检查中';note.textContent='';note.hidden=true;return}
 cur.textContent=d.current?`v${String(d.current).replace(/^v/,'')}`:'未安装'
 latest.textContent=d.latest?`v${String(d.latest).replace(/^v/,'')}`:'—'
 stateEl.className=`status ${d.available?'update-available':'ok'}`;stateEl.innerHTML=`<i></i>${d.available?'可更新':'已是最新'}`
 note.textContent='';note.hidden=true
 btn.disabled=!d.available;btn.textContent=d.available?'更新 Xray':'已是最新'
}

function hasXrayRollbackTarget(info){
 const normalize=value=>String(value||'').trim().replace(/^v(?=\d)/i,'')
 const target=normalize(info?.previous)
 return Boolean(info?.available&&target&&target!==normalize(info.current))
}

async function checkXrayRollback(){
 try{xrayRollback=await api('/api/xray/rollback')}catch{xrayRollback=null}
 const b=$('#xray-page-rollback'), available=hasXrayRollbackTarget(xrayRollback)
 if(b){b.hidden=!available;b.disabled=!available;b.textContent=available?`回退到 ${xrayRollback.previous}`:'暂无上一版'}
}

async function rollbackXray(){
 if(!hasXrayRollbackTarget(xrayRollback)){await checkXrayRollback();if(!hasXrayRollbackTarget(xrayRollback))return}
 const target=String(xrayRollback.previous||'')
 if(!await XportOperation.ask({
  title:'确认回退 Xray',
  detail:'将 Xray 从 '+xrayRollback.current+' 回退到 '+target+'？\n旧核心会先验证当前配置，失败时保持当前版本。',
  confirmText:'确认回退',danger:true
 }))return
 const b=$('#xray-page-rollback')
 if(b)b.disabled=true
 try{
  await XportOperation.run({
   title:'正在回退 Xray',detail:'验证旧核心、应用配置并核对运行版本',
   perform:()=>applyConfirmedMutationV3(
    ()=>api('/api/xray/rollback',{method:'POST',body:'{}'}),
    async()=>{
     const d=await api('/api/overview')
     return Boolean(d?.system?.xrayActive&&
      String(d.system.xrayVersion||'').replace(/^v/i,'')===target.replace(/^v/i,''))
    }),
   verify:async()=>{await confirmXrayVersionV3(target);await loadOverview(false,true)}
  })
  toast('Xray 已回退并确认运行：'+target)
 }catch(err){toast('Xray 回退结果未确认：'+err.message,true)}
 finally{if(b)b.disabled=false;await checkXrayRollback()}
}

async function checkUpdate(manual=false){
 renderXrayUpdateState(null)
 try{
  const d=await api('/api/xray/update');state.update=d
  renderXrayUpdateState(d)
  if(manual)toast(d.available?'发现可用更新':'Xray 已是最新')
 }catch(e){
  state.update=null
  renderXrayUpdateState(null,e.message)
  if(manual)toast(e.message,true)
 }
 await checkXrayRollback()
}

async function updateXray(){
 if(!state.update?.available){await checkUpdate(true);if(!state.update?.available)return}
 const target=String(state.update.latest||'')
 if(!await XportOperation.ask({
  title:'确认更新 Xray',
  detail:'将 Xray 从 '+(state.update.current||'当前版本')+' 更新到 '+target+'？\n更新失败会恢复旧版本。',
  confirmText:'确认更新'
 }))return
 const button=$('#xray-page-do-update')
 button.disabled=true
 try{
  await XportOperation.run({
   title:'正在更新 Xray',detail:'下载核心、校验并确认运行版本',
   perform:()=>applyConfirmedMutationV3(
    ()=>api('/api/xray/update',{method:'POST',body:'{}'}),
    async()=>{
     const d=await api('/api/overview')
     return Boolean(d?.system?.xrayActive&&
      String(d.system.xrayVersion||'').replace(/^v/i,'')===target.replace(/^v/i,''))
    }),
   verify:async()=>{await confirmXrayVersionV3(target);await loadOverview(false,true)}
  })
  toast('Xray 已更新并确认运行：'+target)
  await checkUpdate()
 }catch(err){toast('Xray 更新结果未确认：'+err.message,true);renderXrayUpdateState(state.update)}
 finally{button.disabled=!state.update?.available}
}

async function importBackupFile(file){
 if(!file)return
 if(file.size>64*1024*1024){toast('备份文件不能超过 64 MiB',true);return}
 try{
  const before=new Set((await readBackupsStrict()).map(item=>item.name))
  let importedName=''
  await XportOperation.run({
   title:'正在导入备份',detail:'上传备份文件并核对备份列表',
   perform:()=>applyConfirmedMutationV3(
    async()=>{
     const res=await fetch('/api/backups/import',{
      method:'POST',credentials:'same-origin',
      headers:{'Content-Type':'application/gzip'},body:file
     })
     let d=null;try{d=await res.json()}catch{}
     if(!res.ok){
      const err=new Error(d?.error||'HTTP '+res.status)
      err.status=res.status;err.serverError=Boolean(d?.error)
      throw err
     }
     importedName=String(d?.name||'')
     return d
    },
    async()=>{
     const rows=await readBackupsStrict()
     const matches=rows.filter(item=>importedName?item.name===importedName:!before.has(item.name))
     if(matches.length!==1)return false
     importedName=matches[0].name
     return true
    },{requireXray:false}),
   verify:async()=>{
    if(!(await readBackupsStrict()).some(item=>item.name===importedName))
     throw uncertainMutationV3('导入备份尚未在最新列表确认')
    await loadBackups()
   }
  })
  toast('备份已导入并确认，请核对内容后再恢复')
 }catch(err){toast('备份导入结果未确认：'+err.message,true)}
 finally{$('#backup-file').value=''}
}

async function restartXport(){
 if(!await XportOperation.ask({
  title:'确认重启 X-port',
  detail:'面板将重启，并在新进程就绪后自动刷新；正在编辑的未保存内容将丢失。Xray 代理核心不会因此停止。',
  confirmText:'确认重启'
 }))return
 try{
  if(!window.XportVersionMonitor)throw new Error('面板版本监控组件未加载，已取消本次重启')
  await XportOperation.run({
   title:'正在重启 X-port',detail:'等待服务器确认并自动恢复管理页面',
   failureAck:true,
   perform:async()=>{
    const baseline=await api('/api/xport/version')
    if(!baseline?.version||!baseline?.instance)
     throw new Error('无法读取当前面板进程标识，尚未发送重启请求')
    let result
    try{result=await api('/api/xport/restart',{method:'POST',body:'{}'})}
    catch(err){
     if(!isTransientNetworkErrorV3(err))throw err
     // The restart may have applied before its response was lost.
     // Observe a new process generation; never replay the POST.
     XportOperation.setStage('连接暂时中断，正在核对新进程是否已经启动…')
     await window.XportVersionMonitor.waitFor(baseline.version,{
      mode:'restart',previousInstance:baseline.instance
     })
     return {scheduled:true,recovered:true}
    }
    if(result?.scheduled!==true)
     throw uncertainMutationV3('服务器未明确确认已安排重启，请检查运行状态，不要重复点击')
    await window.XportVersionMonitor.waitFor(baseline.version,{
     mode:'restart',previousInstance:baseline.instance
    })
    return result
   }
  })
 }catch(err){if(!err?.progressAcknowledged)toast('面板重启结果未确认：'+err.message,true)}
}

function ensureSelfUpdateCard(){
 if($('#xport-self-update'))return
 const credentials=$('#page-system .system-credentials');if(!credentials)return
 credentials.insertAdjacentHTML('beforebegin',`<article id="xport-self-update" class="panel xport-update-panel"><div class="panel-head"><div><span class="kicker">X-PORT UPDATE</span><h2>面板更新</h2></div><span id="xport-update-state" class="status"><i></i>未检查</span></div><div class="version-line"><div><small>当前版本</small><b id="xport-update-current">${esc(state.overview?.xportVersion||'0.1.0-alpha')}</b></div><div><small>最新版本</small><b id="xport-update-latest">—</b></div></div><p id="xport-update-note" class="muted tiny">从 GitHub Release 更新 X-port，更新失败自动恢复旧版本。</p><div class="button-row"><button id="check-xport-update" class="btn ghost">检查 X-port</button><button id="do-xport-update" class="btn primary" disabled>更新 X-port</button></div></article>`)
 $('#check-xport-update').onclick=()=>checkXportUpdate(true)
 $('#do-xport-update').onclick=updateXport
}

async function checkXportUpdate(manual=false){
 ensureSelfUpdateCard();const cur=$('#xport-update-current'),latest=$('#xport-update-latest'),stateEl=$('#xport-update-state'),note=$('#xport-update-note'),btn=$('#do-xport-update');if(!btn)return
 latest.textContent='检查中';btn.disabled=true
 try{
  const d=await api('/api/xport/update');xportSelfUpdate=d;cur.textContent=d.current||'—';latest.textContent=d.latest||'—';stateEl.className=`status ${d.available?'':'ok'}`;stateEl.innerHTML=`<i></i>${d.available?'可更新':'已是最新'}`;note.textContent='从 GitHub Release 更新 X-port，更新失败自动恢复旧版本。';btn.disabled=!d.available;btn.textContent=d.available?'更新 X-port':'已是最新';if(manual)toast(d.available?'发现 X-port 更新':'X-port 已是最新')
 }catch(e){xportSelfUpdate=null;latest.textContent='暂不可用';stateEl.className='status';stateEl.innerHTML='<i></i>不可用';note.textContent=e.message;btn.disabled=true;btn.textContent='更新 X-port';if(manual)toast(e.message,true)}
}

async function updateXport(){
 if(!xportSelfUpdate?.available){await checkXportUpdate(true);if(!xportSelfUpdate?.available)return}
 try{
  const guard=await api('/api/xport/update-state')
  if(guard.firewallPending){
   toast('防火墙仍有待确认操作，请先确认连接或等待恢复',true)
   return
  }
 }catch(err){toast('无法确认防火墙待处理状态：'+err.message,true);return}
 if(!await XportOperation.ask({
  title:'确认更新 X-port',
  detail:'将 X-port 从 '+xportSelfUpdate.current+' 更新到 '+xportSelfUpdate.latest+'？\n面板将保持进度弹窗，直到新版本启动并自动刷新；未保存的输入会被放弃。更新失败会恢复旧版本。',
  confirmText:'确认更新'
 }))return
 const button=$('#do-xport-update')
 if(button)button.disabled=true
 let failed=false
 try{
  if(!window.XportVersionMonitor)throw new Error('面板版本监控组件未加载，已取消本次更新')
  const d=await XportOperation.run({
   title:'正在更新 X-port',detail:'下载、校验、安装并等待新版管理面板启动',
   failureAck:true,
   perform:async()=>{
    let response
    try{response=await api('/api/xport/update',{method:'POST',body:'{}'})}
    catch(err){
     if(!isTransientNetworkErrorV3(err))throw err
     // The binary may have been staged even though the HTTP response was
     // interrupted by the server restart. Verify only; do not submit again.
     XportOperation.setStage('连接暂时中断，正在等待目标版本启动并恢复连接…')
     await window.XportVersionMonitor.waitFor(xportSelfUpdate.latest,{mode:'update'})
     return {scheduled:true,recovered:true}
    }
    const info=response?.update||response
    const alreadyLatest=response?.scheduled!==true&&response?.available===false&&
     Boolean(response.current)&&String(response.current)===String(response.latest)
    if(response?.scheduled!==true&&!alreadyLatest)
     throw uncertainMutationV3('服务器未明确确认安排更新或已经是最新版本，请核对状态，不要重复提交')
    if(response.scheduled){
     if(!info?.latest)throw new Error('无法识别本次更新的目标版本，请核对面板状态')
     await window.XportVersionMonitor.waitFor(info.latest,{mode:'update'})
    }
    return response
   }
  })
  if(!d.scheduled){toast('X-port 已是最新');await checkXportUpdate()}
 }catch(err){
  failed=true
  if(!err?.progressAcknowledged)toast('更新结果未确认：'+err.message,true)
 }finally{
  if(button){
   button.disabled=failed||!xportSelfUpdate?.available
   button.textContent=failed?'请先检查更新状态':xportSelfUpdate?.available?'更新 X-port':'已是最新'
  }
 }
}

function bindMetricRings(){
 for(const id of ['cpu','memory','disk']){
  const el=$(`#${id}`);if(!el)continue
  const sync=()=>{const pct=Math.max(0,Math.min(100,Number.parseFloat(el.textContent)||0));el.style.setProperty('--metric-pct',`${pct}%`)}
  sync();new MutationObserver(sync).observe(el,{childList:true,subtree:true,characterData:true})
 }
}

function initThemeControl(){
 const foot=$('.side-foot');if(!foot)return
 foot.innerHTML=`<button id="theme-toggle" class="theme-toggle" type="button"><span class="theme-icon">☀</span><span class="theme-label">白天模式</span></button><div class="node-badge"><span class="pulse-dot"></span><span>PRIVATE NODE</span></div>`
 $('#theme-toggle').onclick=()=>applyTheme(document.documentElement.dataset.theme==='light'?'dark':'light')
 applyTheme(localStorage.getItem(xportThemeKey)||'dark')
}

async function enhanceAccountEditor(a){
 const form=$('#account-form');if(!form)return
 const protocol=$('#protocol-select')?.closest('label')
 if(protocol){protocol.classList.add('protocol-first','full');form.prepend(protocol);if(a?.id&&!protocol.querySelector('.field-hint'))protocol.insertAdjacentHTML('beforeend','<small class="field-hint">创建后不可修改</small>')}
 const proto=$('#proto-fields');if(!proto||$('#account-advanced'))return
 const details=document.createElement('details');details.id='account-advanced';details.className='advanced account-advanced full'
 details.innerHTML=`<summary><span>高级</span><small>Fallbacks · PROXY Protocol · HTTP 伪装</small></summary><div class="advanced-loading muted tiny">${a?.id?'正在读取高级配置…':'创建账号后可配置高级选项。'}</div>`
 proto.insertAdjacentElement('afterend',details)
 if(!a?.id)return
 try{
  const d=await api(`/api/accounts/${a.id}/advanced`)
  const fallback=d.supportsFallbacks?`<label class="full advanced-fallbacks">Fallbacks JSON<textarea id="advanced-fallbacks" spellcheck="false" placeholder='[{"dest":80}]'>${esc(d.fallbacksJson||'[]')}</textarea><small class="field-hint">仅 VLESS/Trojan + TCP/RAW + TLS 生效</small></label>`:''
  const httpHeader=d.supportsHttpHeader?`<label class="full advanced-http-header">HTTP 伪装 Header JSON<textarea id="advanced-http-header" spellcheck="false" placeholder='{"type":"http","request":{},"response":{}}'>${esc(d.httpHeaderJson||'')}</textarea><small class="field-hint">留空表示不使用；TCP/RAW 客户端需保持一致</small></label>`:''
  details.innerHTML=`<summary><span>高级</span><small>Fallbacks · PROXY Protocol · HTTP 伪装</small></summary><div class="advanced-body"><span class="checkline advanced-proxy"><input id="advanced-proxy" type="checkbox" ${d.acceptProxyProtocol?'checked':''} aria-label="接收 PROXY Protocol">接收 PROXY Protocol</span>${fallback}${httpHeader}<p class="muted tiny full">未列出的迁移参数继续原样保留；以后新增的 Xray 高级项也放在这里。</p><div class="advanced-actions full"><button id="save-advanced" type="button" class="btn ghost">保存高级设置</button></div></div>`
  $('#save-advanced').onclick=async()=>{
   const b=$('#save-advanced');b.disabled=true;b.textContent='应用中…'
   try{
    await api(`/api/accounts/${a.id}/advanced`,{method:'PUT',body:JSON.stringify({acceptProxyProtocol:$('#advanced-proxy')?.checked||false,fallbacksJson:$('#advanced-fallbacks')?.value||'',httpHeaderJson:$('#advanced-http-header')?.value||''})})
    toast('高级设置已应用');b.textContent='已保存';setTimeout(()=>{if(b.isConnected){b.disabled=false;b.textContent='保存高级设置'}},900)
   }catch(e){toast(e.message,true);b.disabled=false;b.textContent='保存高级设置'}
  }
 }catch(e){details.innerHTML=`<summary><span>高级</span></summary><p class="error tiny">${esc(e.message)}</p>`}
}

function bindAdvancedControls(){
 initThemeControl()
 $('#xray-page-check').onclick=()=>checkUpdate(true)
 $('#xray-page-do-update').onclick=updateXray
 $('#xray-page-rollback').onclick=rollbackXray
 const baseOpen=openAccountModal;openAccountModal=async function(a=null){await baseOpen(a);await enhanceAccountEditor(a)}
 $('#export-accounts')?.addEventListener('click',exportAccounts)
 $('#check-geodata')?.addEventListener('click',()=>checkGeodata(true))
 $('#update-geodata')?.addEventListener('click',updateGeodata)
 $('#restart-xport')?.addEventListener('click',restartXport)
 $('#import-backup')?.addEventListener('click',()=>$('#backup-file')?.click())
 $('#backup-file')?.addEventListener('change',e=>importBackupFile(e.target.files?.[0]))
 const xrayNav=$('#nav button[data-page="xray"]');xrayNav?.addEventListener('click',()=>{renderXrayUpdateState(state.update);if(!xportGeodata)void checkGeodata(false);if(!xrayRollback)void checkXrayRollback()})
 const systemNav=$('#nav button[data-page="system"]');systemNav?.addEventListener('click',()=>{ensureSelfUpdateCard();if(!xportSelfUpdate)void checkXportUpdate(false)})
 bindMetricRings();ensureSelfUpdateCard()
}

document.addEventListener('DOMContentLoaded',bindAdvancedControls)