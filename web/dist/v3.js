let xportOnlineConnections={}
let xportOnlineTimer=null

function isTransientNetworkErrorV3(err){
 // Reverse proxies may turn a short disconnect into HTTP 502/503/504.
 // Never replay the write; only inspect its final state after reconnecting.
 if([502,503,504].includes(Number(err?.status)))return !err?.serverError
 return !err?.status && /NetworkError|Failed to fetch|Load failed|network request|connection refused|connection reset|ERR_CONNECTION_REFUSED|ECONNREFUSED/i.test(String(err?.message||err||''))
}
function sleepV3(ms){return new Promise(r=>setTimeout(r,ms))}
async function waitForPanelV3(timeoutMs=20000){
 const deadline=Date.now()+timeoutMs
 while(Date.now()<deadline){
  try{if((await api('/api/health'))?.ok)return true}catch{}
  await sleepV3(650)
 }
 return false
}
async function waitForXrayV3(timeoutMs=6500){
 const deadline=Date.now()+timeoutMs
 while(Date.now()<deadline){
  try{if((await api('/api/overview'))?.system?.xrayActive)return true}catch(e){if(e?.status===401)throw e}
  await sleepV3(750)
 }
 return false
}
// A 409 with this exact server message is returned before any mutation,
// when the privileged maintenance mutex is held. It is safe to retry this
// specific rejection, but NEVER replay timeouts, lost responses or arbitrary
// 409s (which can mean a write was already applied).
function definiteMaintenanceBusyV3(err){
 return Number(err?.status)===409&&err?.serverError===true&&
  String(err?.message||'').trim()==='another maintenance operation is in progress'
}
async function accountWriteAfterMaintenanceV3(write,{attempts=8,delayMs=800}={}){
 for(let attempt=0;attempt<attempts;attempt++){
  try{return await write()}
  catch(err){
   if(!definiteMaintenanceBusyV3(err))throw err
   if(attempt===attempts-1){
    const blocked=new Error('另一项维护操作仍在进行，本次账号写入未执行；请稍后再保存')
    blocked.status=409
    blocked.serverError=true
    throw blocked
   }
   if(typeof XportOperation!=='undefined'&&XportOperation.busy)
    XportOperation.setStage?.('检测到其他维护操作，正在等待释放…')
   await sleepV3(delayMs)
  }
 }
}
async function mutationWithRecoveryV3(run,verify,requireXray=true){
 try{return {value:await run(),recovered:false}}
 catch(err){
  if(!isTransientNetworkErrorV3(err))throw err
  // The native progress dialog is above ordinary toasts. Keep users
  // informed there while we verify a write that may already have applied.
  if(typeof XportOperation!=='undefined'&&XportOperation.busy)
   XportOperation.setStage?.('连接暂时中断，正在核实操作结果…')
  else toast('连接暂时中断，正在核实操作结果…')
  if(!await waitForPanelV3()){
   const uncertain=new Error('面板仍无法连接，账号操作结果尚未确认；恢复连接后请先刷新列表')
   uncertain.uncertain=true
   throw uncertain
  }
  let applied=false
  for(let attempt=0;attempt<5;attempt++){
   try{applied=Boolean(await verify())}catch{}
   if(applied)break
   if(attempt<4)await sleepV3(650)
  }
  if(applied){
   // The persisted account change and Xray readiness are independent.
   // Never report an applied write as failed solely because Xray is restarting.
   let xrayReady=true
   if(requireXray){try{xrayReady=await waitForXrayV3()}catch{xrayReady=false}}
   return {value:null,recovered:true,xrayReady}
  }
  const uncertain=new Error('连接已恢复，但账号状态尚未确认；请刷新列表核对，不要直接重试')
  uncertain.uncertain=true
  throw uncertain
 }
}


function uncertainMutationV3(message){
 const err=new Error(message||'操作已提交，但最终状态尚未确认；请刷新页面核对后再操作')
 err.applied=true
 err.uncertain=true
 return err
}
// Verify an authoritative state, not merely HTTP 200. On a lost write response,
// inspect state after reconnection and never replay a non-idempotent request.
async function readConfirmedStateV3(read,{attempts=6,delayMs=650}={}){
 let lastError=null
 for(let i=0;i<attempts;i++){
  try{
   const state=await read()
   if(state)return state
  }catch(err){lastError=err;if(err?.status===401)throw err}
  if(i<attempts-1)await sleepV3(delayMs)
 }
 throw uncertainMutationV3('写入结果无法通过最新状态确认；请刷新页面核对，不要重复提交'+
  (lastError?.message?'（'+lastError.message+'）':''))
}
async function applyConfirmedMutationV3(write,read,{requireXray=false,attempts=6,delayMs=650}={}){
 const result=await mutationWithRecoveryV3(write,async()=>Boolean(await read()),requireXray)
 if(!result.recovered)await readConfirmedStateV3(read,{attempts,delayMs})
 return result
}
async function readXrayReadyV3(){
 const d=await api('/api/overview')
 return Boolean(d?.system?.xrayActive)
}
async function confirmXrayReadyV3(){
 await readConfirmedStateV3(readXrayReadyV3,{attempts:8,delayMs:750})
}
async function confirmXrayVersionV3(expected){
 const target=String(expected||'').replace(/^v/i,'')
 await readConfirmedStateV3(async()=>{
  const d=await api('/api/overview')
  return target&&Boolean(d?.system?.xrayActive)&&
   String(d?.system?.xrayVersion||'').replace(/^v/i,'')===target
 },{attempts:9,delayMs:750})
}
function sameJSONV3(a,b){
 if(a===b)return true
 if(a==null||b==null||typeof a!==typeof b)return false
 if(typeof a!=='object')return false
 if(Array.isArray(a)!==Array.isArray(b))return false
 const keysA=Object.keys(a).sort(),keysB=Object.keys(b).sort()
 return keysA.length===keysB.length&&
  keysA.every((k,i)=>k===keysB[i]&&sameJSONV3(a[k],b[k]))
}


function expertConfigMatchesV3(input,actual){
 if(!actual)return false
 const equalJSON=(a,b)=>{
  try{return sameJSONV3(JSON.parse(a||'null'),JSON.parse(b||'null'))}
  catch{return String(a||'')===String(b||'')}
 }
 const basic=['acceptProxyProtocol','realityTarget','realityServerNames','realityShortIds',
  'realityXver','realityMinClientVer','realityMaxClientVer','realityMaxTimeDiff',
  'realityShow','tlsAlpn','tlsMinVersion','tlsMaxVersion','tlsCipherSuites',
  'tlsRejectUnknownSni','xhttpMode','xhttpXPaddingBytes','xhttpNoSseHeader',
  'xhttpScMaxBufferedPosts','xhttpScMaxEachPostBytes','xhttpScStreamUpServerSecs',
  'xhttpUplinkHttpMethod']
 const supported=k=> !((k.startsWith('reality')&&!actual.supportsReality)||
  (k.startsWith('tls')&&!actual.supportsTls)||
  (k.startsWith('xhttp')&&!actual.supportsXhttp))
 return basic.every(k=>!supported(k)||sameJSONV3(input[k],actual[k]))&&
  (!actual.supportsFallbacks||equalJSON(input.fallbacksJson,actual.fallbacksJson))&&
  (!actual.supportsHttpHeader||equalJSON(input.httpHeaderJson,actual.httpHeaderJson))&&
  (!actual.supportsTls||equalJSON(input.tlsCertificatesJson,actual.tlsCertificatesJson))
}

function matchingCreatedAccountV3(accounts,before,body){
 const matches=(accounts||[]).filter(a=>
  Number(a.id)>0&&!before.has(Number(a.id))&&
  String(a.name||'').trim()===String(body.name||'').trim()&&
  String(a.protocol||'').toLowerCase()===String(body.protocol||'').toLowerCase()&&
  (!Number(body.port)||Number(a.port)===Number(body.port)))
 return matches.length===1?matches[0]:null
}
async function readCreatedAccountV3(before,body){
 const data=await api('/api/accounts')
 return matchingCreatedAccountV3(data.accounts,before,body)
}
async function createAccountWithRecoveryV3(body,before,submit){
 let result,confirmedCreated=null
 try{
  result=await mutationWithRecoveryV3(
   ()=>accountWriteAfterMaintenanceV3(()=>submit?submit():api('/api/accounts',{method:'POST',body:JSON.stringify(body)})),
   async()=>{
    confirmedCreated=await readCreatedAccountV3(before,body)
    return Boolean(confirmedCreated)
   })
 }catch(err){
  // A port conflict can follow a lost successful response. Accept it only
  // when a fresh read shows exactly one matching ID absent before the write.
  // Existing port conflicts and unrelated new accounts remain real errors.
  if(Number(err?.status)!==400||
     !/port\s+\d+\s+is\s+already\s+used|port\s+\d+\s+is\s+already\s+in\s+use|端口.*(已使用|已占用)/i.test(String(err.message||'')))throw err
  let created=null,readFailed=false
  try{created=await readCreatedAccountV3(before,body)}catch{readFailed=true}
  if(!created){
   // When read-back is unavailable, a 400 alone does not establish whether
   // a preceding write was applied. Never enable a blind repeat.
   if(readFailed)err.uncertain=true
   throw err
  }
  let xrayReady=true
  try{xrayReady=await waitForXrayV3()}catch{xrayReady=false}
  return {value:{id:created.id},recovered:true,xrayReady,matchedAfterConflict:true}
 }
 if(result.recovered&&!result.value?.id&&confirmedCreated){
  // Reuse the exact already-verified new ID; no second read can race recovery.
  result.value={id:confirmedCreated.id}
 }
 return result
}



async function loadOnlineConnectionsV3(render=true){
 if(state.page!=='accounts')return
 try{
  const d=await api('/api/accounts/online')
  xportOnlineConnections=d.connections||{}
  if(render)renderAccountsV3()
 }catch{}
}
function onlinePillV3(a){
 const n=Number(xportOnlineConnections[String(a.id)]??0)
 return `<span class="online-pill ${n>0?'on':''}" title="当前 ESTABLISHED TCP 连接数；XHTTP 单个客户端可能同时建立多条连接"><i></i>${n>0?`在线 ${n}`:'离线'}</span>`
}
let accountTrafficPeriod='month'
function renderAccountTrafficSummary(accounts){
 const lifetime=accountTrafficPeriod==='all'
 let up=0,down=0,total=0,unclassified=0
 for(const a of accounts){
  const u=Number((lifetime?a.lifetimeUpBytes:a.monthUpBytes)||0)
  const d=Number((lifetime?a.lifetimeDownBytes:a.monthDownBytes)||0)
  const sum=lifetime?Number(a.allTimeBytes||0):u+d
  up+=u;down+=d;total+=sum
  if(lifetime)unclassified+=Math.max(0,sum-u-d)
 }
 const label=lifetime?'累计':'本月'
 $('#sum-traffic-direction-label').textContent=label+'上传 / 下载'
 $('#sum-traffic-up').textContent=`↑ ${fmtBytes(up)}`
 $('#sum-traffic-down').textContent=`↓ ${fmtBytes(down)}`
 $('#sum-traffic-label').textContent=label+'流量'
 $('#sum-monthly').textContent=fmtBytes(total)
 const coverage=$('#sum-traffic-coverage')
 coverage.hidden=!unclassified
 coverage.textContent=unclassified?`累计总量含 ${fmtBytes(unclassified)} 无法区分上传和下载的旧记录。`:''
 $$('#traffic-period button').forEach(b=>{
  b.setAttribute('aria-pressed',String(b.dataset.period===accountTrafficPeriod))
  b.onclick=()=>{accountTrafficPeriod=b.dataset.period;renderAccountTrafficSummary(state.accounts)}
 })
}
function accountUsageV3(a){
 const used=Number(a.upBytes||0)+Number(a.downBytes||0),quota=Number(a.quotaBytes||0)
 const month=Number(a.monthUpBytes||0)+Number(a.monthDownBytes||0)
 const pct=quota?Math.min(100,used/quota*100):0
 const sub=`累计 ${fmtBytes(a.allTimeBytes||0)}`
 return `<button type="button" class="usage-cell traffic-account" data-act="traffic" aria-label="${esc(a.name)} · 月度流量明细"><small>${quota?'配额'+(a.monthlyReset?' · 每月 1 日重置':''):'本月'}</small><b>${fmtBytes(quota?used:month)}${quota?` / ${fmtBytes(quota)}`:''}</b><span class="mini-bar" aria-hidden="true"${quota?'':' style="visibility:hidden"'}>${quota?`<i style="width:${pct}%"></i>`:''}</span><small>${sub}</small></button>`
}
async function openAccountTrafficV3(a){
 openModal(`<div class="modal-title"><span>TRAFFIC</span><h2>${esc(a.name)} · 月度流量</h2></div><div id="account-traffic-detail" role="status">正在读取…</div>`)
 const target=$('#account-traffic-detail')
 try{
  const history=await api(`/api/accounts/${a.id}/traffic`)
  if(!target.isConnected)return
  target.removeAttribute('role')
  const rows=history.months.map(m=>`<tr><th scope="row">${esc(m.month)}${m.status==='partial'?'<small> · 自启用统计起</small>':''}</th>${m.status==='unrecorded'?'<td colspan="3">未记录</td>':`<td>${fmtBytes(m.up)}</td><td>${fmtBytes(m.down)}</td><td>${fmtBytes(m.up+m.down)}</td>`}</tr>`).join('')
  target.innerHTML=`<p class="muted">自 ${esc(history.since)} 开始记录。这里显示完整月度记录，不受手动重置影响。</p><table class="traffic-history"><thead><tr><th scope="col">月份</th><th scope="col">上传</th><th scope="col">下载</th><th scope="col">合计</th></tr></thead><tbody>${rows}</tbody></table>`
 }catch(e){if(target.isConnected)target.textContent=e.message}
}
const accountActionIconsV3={
 edit:'<path d="m14 5 5 5M4 20l4.5-1 11-11a2.1 2.1 0 0 0-3-3l-11 11L4 20Z"/>',
 clone:'<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/>',
 share:'<circle cx="18" cy="5" r="3"/><circle cx="6" cy="12" r="3"/><circle cx="18" cy="19" r="3"/><path d="m8.7 10.5 6.6-4m-6.6 7 6.6 4"/>',
 reset:'<path d="M4 11a8 8 0 1 1 1.8 6M4 6v5h5"/>',
 delete:'<path d="M4 7h16M9 7V4h6v3m3 0-1 13H7L6 7m4 4v5m4-5v5"/>'
}
function accountActionV3(action,label,disabled=false){
 return `<button type="button" class="account-action" data-act="${action}" aria-label="${label}" ${disabled?'disabled':''}><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${accountActionIconsV3[action]}</svg></button>`
}
function accountActionsV3(a){
 const toggleTitle=a.enabled?'停用账号':a.disabledReason==='quota'?'额度已用完':a.disabledReason==='expiry'?'账号已到期':'启用账号'
 return `<div class="row-actions account-actions" role="group" aria-label="${esc(a.name)} · 账号操作">
  <div class="account-switch-slot"><button type="button" class="account-toggle ${a.enabled?'on':''}" data-act="toggle" role="switch" aria-checked="${a.enabled?'true':'false'}" title="${toggleTitle}" aria-label="${toggleTitle}"><i></i></button></div>
  <div class="account-action-buttons">${accountActionV3('edit','编辑账号')}${accountActionV3('clone','复制账号',!a.editable)}${accountActionV3('share','分享账号',!a.editable)}${accountActionV3('reset',a.quotaBytes?'重置配额':'重置本月流量')}${accountActionV3('delete','删除账号')}</div>
 </div>`
}
function renderAccountsV3(){
 const arr=state.accounts,list=$('#accounts-list');if(!list)return
 $('#sum-total').textContent=arr.length;$('#sum-active').textContent=arr.filter(a=>a.enabled).length
 renderAccountTrafficSummary(arr)
 if(!arr.length){list.innerHTML='<div class="empty"><b>还没有账号</b><span>新增账号，或通过迁移脚本导入 X-Panel / 3x-ui。</span></div>';return}
 list.innerHTML=arr.map(a=>{
  return `<article class="account-row" data-id="${a.id}"><div class="account-name"><i class="state ${a.enabled?'on':''}"></i><div><b>${esc(a.name)}</b><small>${esc(reasonText(a))} · ID ${a.id}</small></div></div><div class="online-cell">${onlinePillV3(a)}</div><div class="port-cell"><span class="tag">${a.port}</span></div><div class="protocol-cell hide-mid"><span class="tag">${esc(String(a.protocol||'').toUpperCase())}${a.security?` · ${esc(String(a.security).toUpperCase())}`:''}</span></div>${accountUsageV3(a)}<div class="hide-mid"><small class="muted tiny">${a.expiryTime?new Date(a.expiryTime).toLocaleDateString():'永久'}</small></div>${accountActionsV3(a)}</article>`
 }).join('')
 $$('.account-row').forEach(row=>row.onclick=e=>{
  const b=e.target.closest('button[data-act]');if(!b||b.disabled)return
  const id=Number(row.dataset.id),a=state.accounts.find(x=>x.id===id)
  ;({edit:()=>openAccountModalV3(a),clone:()=>openCloneModalV3(id),delete:()=>deleteAccountV3(id),share:()=>openShareModal(id),reset:()=>resetTrafficV3(id),traffic:()=>openAccountTrafficV3(a),toggle:()=>toggleAccountV3(id,!a.enabled,b)})[b.dataset.act]?.()
 })
}

function reqLabelV3(text){return `${text}<span class="required-mark">*</span>`}
function commonAccountFieldsV3(a){
 const expiry=a.expiryTime?new Date(Number(a.expiryTime)-new Date().getTimezoneOffset()*60000).toISOString().slice(0,16):'',qgb=a.quotaBytes?(Number(a.quotaBytes)/1073741824).toFixed(2):''
 return `<label>${reqLabelV3('账号')}<input name="name" value="${esc(a.name||'')}" required maxlength="80"></label><label>${reqLabelV3('端口')}<input name="port" type="number" min="1" max="65535" value="${a.port||''}" required placeholder="1 - 65535"></label><label>流量上限 / GB<input name="quota" type="number" min="0" step="0.1" value="${qgb}" placeholder="0 = 不限"></label><label>到期时间<input name="expiry" type="datetime-local" value="${expiry}"></label><span class="checkline"><input name="enabled" type="checkbox" ${a.id?(a.enabled?'checked':''):'checked'} aria-label="启用账号">启用账号</span><span class="checkline"><input name="monthlyReset" type="checkbox" ${a.monthlyReset?'checked':''} aria-label="每月 1 日自动清零本期流量">每月 1 日自动清零本期流量</span><p class="muted tiny full">月初清零只重置本期上下行，累计总流量保留；额度耗尽导致的停用会在清零后自动恢复。</p>`
}
function createAdvancedV3(p,a,network,security){
 let body='<p class="muted tiny expert-note">低频参数放在这里。未填写的项目使用 Xray 默认值；创建后还能继续编辑更完整的高级设置。</p>'
 if(security==='reality'){
  body+=`<div class="expert-section"><div class="expert-section-title">REALITY <small>服务端</small></div><label>Target<input name="dest" value="${esc(a.dest||'')}" placeholder="example.com:443"></label><label>Server Name / SNI<input name="serverName" value="${esc(a.serverName||'')}" placeholder="example.com"></label><label>Private Key<input name="privateKey" value="${esc(a.privateKey||'')}" placeholder="留空自动生成"></label><label>Short ID<input name="shortId" value="${esc(a.shortId||'')}" placeholder="留空自动生成"></label><p class="muted tiny full expert-note">Public Key 会由 Private Key 自动派生，创建后在这里显示。</p></div>`
 }
 if(network==='xhttp')body+=`<div class="expert-section"><div class="expert-section-title">XHTTP <small>创建后可配置 mode / padding / stream 参数</small></div><p class="muted tiny full expert-note">新账号默认交给 Xray 使用 auto；packet-up、stream-up 等低频项可创建后再调整。</p></div>`
 return body
}
function protocolFieldsV3(p,a){
 const transport=!['socks','http'].includes(p),network=a.network||'tcp',security=a.security||(p==='vless'||p==='trojan'?'reality':'none');let cred=''
 if(p==='vless')cred=`<label>UUID<input name="credential" value="${esc(a.credential||'')}" placeholder="留空自动生成"></label><label>Flow<input name="flow" value="${esc(a.flow||'xtls-rprx-vision')}"></label>`
 if(p==='vmess')cred=`<label>UUID<input name="credential" value="${esc(a.credential||'')}" placeholder="留空自动生成"></label><label>VMess Security<select name="clientSecurity">${['auto','aes-128-gcm','chacha20-poly1305','none','zero'].map(x=>option(x,x,a.clientSecurity||'auto')).join('')}</select></label>`
 if(p==='trojan')cred=`<label>Trojan 密码<input name="password" value="${esc(a.password||'')}" placeholder="留空自动生成"></label>`
 if(p==='shadowsocks')cred=`<label>加密方式<select name="method">${['chacha20-ietf-poly1305','aes-256-gcm','2022-blake3-aes-256-gcm','2022-blake3-chacha20-poly1305'].map(x=>option(x,x,a.method||'chacha20-ietf-poly1305')).join('')}</select></label><label>服务器密码<input name="serverPassword" value="${esc(a.serverPassword||'')}" placeholder="留空自动生成"></label><label>客户端密码<input name="password" value="${esc(a.password||'')}" placeholder="留空自动生成"></label>`
 if(p==='socks'||p==='http')cred=`<label>用户名<input name="username" value="${esc(a.username||'')}"></label><label>密码<input name="password" value="${esc(a.password||'')}" placeholder="留空自动生成"></label>`
 if(!transport)return `<div class="advanced-grid">${cred}</div>`
 const allowedSecurity=(p==='vless'||p==='trojan')?['none','tls','reality']:['none','tls']
 return `<div class="advanced-grid">${cred}<label>传输<select name="network" id="network-select">${[['tcp','RAW'],['xhttp','XHTTP'],['grpc','gRPC'],['ws','WebSocket'],['httpupgrade','HTTPUpgrade']].map(([v,l])=>option(v,l,network)).join('')}</select></label><label>传输安全<select name="security" id="security-select">${allowedSecurity.map(x=>option(x,x.toUpperCase(),security)).join('')}</select></label><label class="transport-host">Host<input name="host" value="${esc(a.host||'')}"></label><label class="transport-path">Path<input name="path" value="${esc(a.path||'')}" placeholder="/"></label><label class="transport-service">gRPC Service<input name="serviceName" value="${esc(a.serviceName||'')}"></label></div>`
}
function accountFormHTMLV3(a={}){
 const p=String(a.protocol||'vless').toLowerCase(),editing=Boolean(a.id)
 if(editing&&!a.editable)return `<div class="modal-title"><span>IMPORTED ACCOUNT</span><h2>${esc(a.name)}</h2></div><div class="readonly-note"><p>该账号使用 ${esc(p.toUpperCase())}，X-port 会继续原样运行它。</p><p class="muted tiny">当前没有专用编辑器；原始 Xray 配置保持不变。</p></div>`
 return `<div class="modal-title"><span>${editing?'EDIT ACCOUNT':'NEW ACCOUNT'}</span><h2>${editing?'编辑账号':'新增账号'}</h2></div><form id="account-form" class="form-grid"><label class="protocol-first full">${reqLabelV3('协议')}<select name="protocol" id="protocol-select" ${editing?'disabled':''}>${protocols.map(x=>option(x,x.toUpperCase(),p)).join('')}</select>${editing?'<small class="field-hint">创建后不可修改</small>':''}</label>${commonAccountFieldsV3(a)}<div class="full proto-fields" id="proto-fields"></div><details id="account-advanced" class="advanced account-advanced full"><summary><span>高级</span></summary><div id="expert-content" class="advanced-loading muted tiny">${editing?'展开后读取高级配置。':'低频配置，可按需展开。'}</div></details><div class="form-actions full"><button type="button" class="btn ghost" id="cancel-form">取消</button><button type="submit" class="btn primary">${editing?'保存并应用':'创建并应用'}</button></div></form>`
}
function refreshProtocolFieldsV3(full){
 const p=$('#protocol-select')?.value||full.protocol||'vless',box=$('#proto-fields');if(!box)return
 box.innerHTML=protocolFieldsV3(p,full);const net=$('#network-select'),sec=$('#security-select')
 const tune=()=>{const n=net?.value||'tcp';$$('.transport-host',box).forEach(e=>e.style.display=['ws','httpupgrade','xhttp'].includes(n)?'grid':'none');$$('.transport-path',box).forEach(e=>e.style.display=['ws','httpupgrade','xhttp'].includes(n)?'grid':'none');$$('.transport-service',box).forEach(e=>e.style.display=n==='grpc'?'grid':'none');if(!full.id){const c=$('#expert-content');if(c)c.innerHTML=createAdvancedV3(p,full,n,sec?.value||'none')}}
 net?.addEventListener('change',tune);sec?.addEventListener('change',tune);tune()
}
function commaListV3(a){return Array.isArray(a)?a.join(', '):''}
function expertSectionV3(title,sub,body){return `<div class="expert-section"><div class="expert-section-title">${title}<small>${sub||''}</small></div>${body}</div>`}
function renderExpertV3(d){
 let html=''
 let common=`<span class="expert-check full proxy-protocol-row"><span class="proxy-protocol-copy"><b>接收 PROXY Protocol</b></span><input id="expert-proxy" type="checkbox" ${d.acceptProxyProtocol?'checked':''} aria-label="接收 PROXY Protocol"></span>`
 if(d.supportsFallbacks)common+=`<label class="full">Fallbacks JSON<textarea id="expert-fallbacks" spellcheck="false">${esc(d.fallbacksJson||'[]')}</textarea><small class="field-hint">Xray 当前要求 RAW/TCP + TLS；通常还需 ALPN http/1.1。</small></label>`
 if(d.supportsHttpHeader)common+=`<label class="full">HTTP 伪装 Header JSON<textarea id="expert-http-header" spellcheck="false" placeholder='{"type":"http","request":{},"response":{}}'>${esc(d.httpHeaderJson||'')}</textarea></label>`
 html+=expertSectionV3('通用','Xray 低频项',common)
 if(d.supportsReality){
  html+=expertSectionV3('REALITY','当前 Xray 服务端字段',`<label>Target<input id="expert-reality-target" value="${esc(d.realityTarget||'')}"></label><label>Server Names<input id="expert-reality-names" value="${esc(commaListV3(d.realityServerNames))}" placeholder="example.com"></label><label class="full">Private Key<input id="expert-reality-private" value="${esc(d.realityPrivateKey||'')}" placeholder="留空自动生成"></label><label class="full">Public Key（只读）<input id="expert-reality-public" value="${esc(d.realityPublicKey||'')}" placeholder="创建后自动派生（只读）" readonly></label><label>Short IDs<input id="expert-reality-shortids" value="${esc(commaListV3(d.realityShortIds))}" placeholder="留空自动生成"></label><label>xver<input id="expert-reality-xver" type="number" min="0" max="2" value="${Number(d.realityXver||0)}"></label><label>Min Client Ver<input id="expert-reality-minver" value="${esc(d.realityMinClientVer||'')}"></label><label>Max Client Ver<input id="expert-reality-maxver" value="${esc(d.realityMaxClientVer||'')}"></label><label>Max Time Diff / ms<input id="expert-reality-timediff" type="number" min="0" value="${Number(d.realityMaxTimeDiff||0)}"></label><label>ML-DSA-65 Seed<input id="expert-reality-mldsa" value="${esc(d.realityMldsa65Seed||'')}"></label><span class="expert-check full"><input id="expert-reality-show" type="checkbox" ${d.realityShow?'checked':''} aria-label="Show debug">Show debug</span>`)
 }
 if(d.supportsTls){
  html+=expertSectionV3('TLS','服务端安全参数',`<label>ALPN<input id="expert-tls-alpn" value="${esc(commaListV3(d.tlsAlpn))}" placeholder="h2, http/1.1"></label><label>Min Version<input id="expert-tls-min" value="${esc(d.tlsMinVersion||'')}"></label><label>Max Version<input id="expert-tls-max" value="${esc(d.tlsMaxVersion||'')}"></label><label>Cipher Suites<input id="expert-tls-ciphers" value="${esc(d.tlsCipherSuites||'')}"></label><span class="expert-check full"><input id="expert-tls-reject" type="checkbox" ${d.tlsRejectUnknownSni?'checked':''} aria-label="Reject Unknown SNI">Reject Unknown SNI</span><label class="full">Certificates JSON<textarea id="expert-tls-certs" spellcheck="false">${esc(d.tlsCertificatesJson||'[]')}</textarea></label>`)
 }
 if(d.supportsXhttp){
  html+=expertSectionV3('XHTTP','当前 Xray transport 参数',`<label>Mode<select id="expert-xhttp-mode">${['','auto','packet-up','stream-up','stream-one'].map(x=>option(x,x||'默认 / auto',d.xhttpMode||'')).join('')}</select></label><label>xPaddingBytes<input id="expert-xhttp-padding" value="${esc(d.xhttpXPaddingBytes||'')}"></label><label>scMaxEachPostBytes<input id="expert-xhttp-postbytes" value="${esc(d.xhttpScMaxEachPostBytes||'')}"></label><label>scMaxBufferedPosts<input id="expert-xhttp-buffered" type="number" min="0" value="${Number(d.xhttpScMaxBufferedPosts||0)}"></label><label>scStreamUpServerSecs<input id="expert-xhttp-streamsecs" value="${esc(d.xhttpScStreamUpServerSecs||'')}"></label><label>uplinkHTTPMethod<input id="expert-xhttp-method" value="${esc(d.xhttpUplinkHttpMethod||'')}"></label><span class="expert-check full"><input id="expert-xhttp-nosse" type="checkbox" ${d.xhttpNoSseHeader?'checked':''} aria-label="noSSEHeader">noSSEHeader</span>`)
 }
 html+=`<p class="muted tiny expert-note">未展示的迁移字段不会被清空；保存只修改本页明确列出的高级项。</p><div class="expert-actions"><button id="save-expert" type="button" class="btn ghost">保存高级设置</button></div>`
 return `<div class="expert-body">${html}</div>`
}
function splitListV3(v){return String(v||'').split(',').map(s=>s.trim()).filter(Boolean)}
function expertBodyFromFormV3(d){
 return {protocol:d.protocol,method:d.method,security:d.security,fallbacksJson:$('#expert-fallbacks')?.value||'',acceptProxyProtocol:$('#expert-proxy')?.checked||false,httpHeaderJson:$('#expert-http-header')?.value||'',realityTarget:$('#expert-reality-target')?.value||'',realityServerNames:splitListV3($('#expert-reality-names')?.value),realityPrivateKey:$('#expert-reality-private')?.value||'',realityPublicKey:d.realityPublicKey||'',realityShortIds:splitListV3($('#expert-reality-shortids')?.value),realityXver:Number($('#expert-reality-xver')?.value||0),realityMinClientVer:$('#expert-reality-minver')?.value||'',realityMaxClientVer:$('#expert-reality-maxver')?.value||'',realityMaxTimeDiff:Number($('#expert-reality-timediff')?.value||0),realityShow:$('#expert-reality-show')?.checked||false,realityMldsa65Seed:$('#expert-reality-mldsa')?.value||'',tlsAlpn:splitListV3($('#expert-tls-alpn')?.value),tlsMinVersion:$('#expert-tls-min')?.value||'',tlsMaxVersion:$('#expert-tls-max')?.value||'',tlsCipherSuites:$('#expert-tls-ciphers')?.value||'',tlsRejectUnknownSni:$('#expert-tls-reject')?.checked||false,tlsCertificatesJson:$('#expert-tls-certs')?.value||'',xhttpMode:$('#expert-xhttp-mode')?.value||'',xhttpXPaddingBytes:$('#expert-xhttp-padding')?.value||'',xhttpNoSseHeader:$('#expert-xhttp-nosse')?.checked||false,xhttpScMaxBufferedPosts:Number($('#expert-xhttp-buffered')?.value||0),xhttpScMaxEachPostBytes:$('#expert-xhttp-postbytes')?.value||'',xhttpScStreamUpServerSecs:$('#expert-xhttp-streamsecs')?.value||'',xhttpUplinkHttpMethod:$('#expert-xhttp-method')?.value||''}
}
async function loadExpertV3(id,details){
 const c=$('#expert-content');if(!c)return
 const epoch=details._expertEpoch||0
 c.textContent='正在读取高级配置…'
 try{
  const stored=await api(`/api/accounts/${id}/expert`)
  // An earlier request must not repaint a newly selected security mode.
  if($('#account-advanced')!==details||(details._expertEpoch||0)!==epoch)return
  if(!details.open){
   // Closing Advanced during a fetch must not cache an unrendered response.
   delete details.dataset.loaded
   return
  }
  const network=editorNetworkV9($('#network-select')?.value||'tcp')
  const security=String($('#security-select')?.value||'none').toLowerCase()
  const preview=syntheticExpertV6(stored.protocol,network==='ws'?'websocket':network,security)
  const changed=preview.method!==stored.method||preview.security!==stored.security
  const d=changed?{
   ...stored,...preview,
   fallbacksJson:preview.supportsFallbacks?stored.fallbacksJson:'[]'
  }:stored
  c.innerHTML=renderExpertV3(d)
  details.dataset.loaded='1'
  details._expertData=null
  let restored=false
  for(const [id,saved] of Object.entries(details._expertDraft||{})){
   const node=document.getElementById(id)
   if(!node||node.readOnly)continue
   if(node.type==='checkbox')node.checked=Boolean(saved)
   else node.value=String(saved)
   restored=true
  }
  // Restored draft values do not emit input events; the selector must
  // always match the actual Target and Server Names.
  if(typeof syncRealityPresetSelectionV1==='function')syncRealityPresetSelectionV1()
  if(restored)details._expertData=d
  const markDraft=e=>{
   const el=e.target
   if(!el?.id||el.id==='expert-reality-template'||el.readOnly||!el.matches('input,select,textarea'))return
   if(!details._expertDraft)details._expertDraft={}
   details._expertDraft[el.id]=el.type==='checkbox'?el.checked:el.value
   details._expertData=d
  }
  c.oninput=markDraft
  c.onchange=markDraft
  const save=$('#save-expert')
  if(changed){
   // The only supported write while the transport is unsaved is the bottom
   // account Save button. Legacy versions hide the standalone expert button.
   if(save){
    save.disabled=true
    save.textContent='请使用底部「保存并应用」'
   }
   return
  }
  if(!save)return
  save.onclick=async()=>{
   const body=expertBodyFromFormV3(d);save.disabled=true;save.textContent='应用中…'
   try{
    await XportOperation.run({
     title:'正在保存高级设置',detail:'账号 '+id+' · Xray 配置',
     perform:()=>mutationWithRecoveryV3(()=>api(`/api/accounts/${id}/expert`,{method:'PUT',body:JSON.stringify(body)}),async()=>Boolean(await api(`/api/accounts/${id}/expert`))),
     verify:()=>XportOperation.refreshAccounts()
    })
    details._expertDraft=null
    details._expertData=null
    toast('高级设置已应用');await loadAccounts();await loadOverview();await loadOnlineConnectionsV3(false);await loadExpertV3(id,details)
   }catch(e){toast(e.message,true);save.disabled=false;save.textContent='保存高级设置'}
  }
 }catch(e){
  if((details._expertEpoch||0)===epoch){
   // A transient GET error must be retryable after closing/reopening Advanced.
   delete details.dataset.loaded
   details._expertData=null
   c.innerHTML=`<p class="error tiny">${esc(e.message)}（收起并重新展开可重试）</p>`
  }
 }
}
async function openAccountModalV3(a=null){
 let full=a||{};if(a?.id){try{full=await api(`/api/accounts/${a.id}`)}catch(e){toast(e.message,true);return}}
 openModal(accountFormHTMLV3(full));if(full.id&&!full.editable)return
 $('#cancel-form').onclick=closeModal;refreshProtocolFieldsV3(full)
 const details=$('#account-advanced');if(full.id)details?.addEventListener('toggle',()=>{if(details.open&&!details.dataset.loaded){details.dataset.loaded='1';void loadExpertV3(full.id,details)}})
 $('#protocol-select')?.addEventListener('change',()=>{const p=$('#protocol-select').value;full={...full,protocol:p,credential:'',username:'',password:'',serverPassword:'',privateKey:'',shortId:'',serverName:'',dest:'',host:'',path:'',serviceName:'',network:'tcp',security:(p==='vless'||p==='trojan')?'reality':'none'};refreshProtocolFieldsV3(full)})
 $('#account-form').onsubmit=async e=>{
  e.preventDefault();const f=e.currentTarget,p=full.id?full.protocol:formValue(f,'protocol'),port=Number(formValue(f,'port'))
  if(!port){toast('端口不能为空',true);return}
  const body={name:formValue(f,'name'),enabled:new FormData(f).get('enabled')==='on',monthlyReset:new FormData(f).get('monthlyReset')==='on',port,protocol:p,credential:formValue(f,'credential'),username:formValue(f,'username'),password:formValue(f,'password'),serverPassword:formValue(f,'serverPassword'),clientSecurity:formValue(f,'clientSecurity'),method:formValue(f,'method'),flow:formValue(f,'flow'),network:formValue(f,'network'),security:formValue(f,'security'),serverName:formValue(f,'serverName'),dest:formValue(f,'dest'),privateKey:formValue(f,'privateKey'),shortId:formValue(f,'shortId'),host:formValue(f,'host'),path:formValue(f,'path'),serviceName:formValue(f,'serviceName'),quotaBytes:Math.round(Number(formValue(f,'quota')||0)*1073741824),expiryTime:formValue(f,'expiry')?new Date(formValue(f,'expiry')).getTime():0}
  const b=f.querySelector('button[type=submit]');b.disabled=true;b.textContent='应用中…';const before=new Set(state.accounts.map(x=>Number(x.id)))
  try{
   await mutationWithRecoveryV3(()=>full.id?api(`/api/accounts/${full.id}`,{method:'PUT',body:JSON.stringify(body)}):api('/api/accounts',{method:'POST',body:JSON.stringify(body)}),async()=>{if(full.id){const cur=await api(`/api/accounts/${full.id}`);return cur.name===body.name&&Number(cur.port)===body.port&&String(cur.protocol).toLowerCase()===String(body.protocol).toLowerCase()}const d=await api('/api/accounts');return (d.accounts||[]).some(x=>!before.has(Number(x.id))&&x.name===body.name&&Number(x.port)===body.port)})
   closeModal();await loadAccounts();await loadOverview();await loadOnlineConnectionsV3(false);toast(full.id?'账号已更新':'账号已创建')
  }catch(x){toast(x.message,true);b.disabled=false;b.textContent=full.id?'保存并应用':'创建并应用'}
 }
}

async function toggleAccountV3(id,enabled,button){
 if(button.disabled)return
 button.disabled=true
 try{
  const result=await XportOperation.run({
   title:enabled?'正在启用账号':'正在停用账号',detail:'账号 '+id,
   perform:()=>applyConfirmedMutationV3(
    ()=>api(`/api/accounts/${id}/enabled`,{method:'PATCH',body:JSON.stringify({enabled})}),
    async()=>{const cur=await api(`/api/accounts/${id}`);return Boolean(cur.enabled)===enabled}),
   verify:async()=>{
    const rows=await XportOperation.refreshAccounts()
    if(!rows.some(a=>Number(a.id)===id&&Boolean(a.enabled)===enabled))
     throw uncertainMutationV3('账号启停状态未在最新列表中确认')
   }
  })
  void loadOnlineConnectionsV3(false)
  toast((enabled?'账号已启用':'账号已停用')+(result.xrayReady===false?'；Xray 尚未确认恢复':''),result.xrayReady===false)
 }catch(err){
  toast(err.message,true)
  if(!err.applied&&!err.uncertain)button.disabled=false
 }
}
function openCloneModalV3(id){
 const a=state.accounts.find(x=>x.id===id);openModal(`<div class="modal-title"><span>CLONE ACCOUNT</span><h2>克隆 ${esc(a?.name||'账号')}</h2></div><form id="clone-form" class="form-grid"><label>${reqLabelV3('新账号')}<input name="name" value="${esc((a?.name||'account')+' copy')}" required></label><label>${reqLabelV3('新端口')}<input name="port" type="number" min="1" max="65535" required></label><p class="muted tiny full">协议与传输参数会复制；UUID/密码自动重新生成，本期与累计流量清零。</p><div class="form-actions full"><button type="button" class="btn ghost" id="clone-cancel">取消</button><button class="btn primary" type="submit">克隆并应用</button></div></form>`)
 $('#clone-cancel').onclick=closeModal;$('#clone-form').onsubmit=async e=>{e.preventDefault();const f=new FormData(e.currentTarget),name=String(f.get('name')||''),port=Number(f.get('port')||0),before=new Set(state.accounts.map(x=>Number(x.id)));try{await mutationWithRecoveryV3(()=>api(`/api/accounts/${id}/clone`,{method:'POST',body:JSON.stringify({name,port})}),async()=>{const d=await api('/api/accounts');return(d.accounts||[]).some(x=>!before.has(Number(x.id))&&x.name===name&&Number(x.port)===port)});closeModal();await loadAccounts();await loadOverview();await loadOnlineConnectionsV3(false);toast('账号已克隆')}catch(x){toast(x.message,true)}}
}
async function resetTrafficV3(id){
 const a=state.accounts.find(x=>Number(x.id)===id)
 if(!a)return
 const monthly=!Number(a.quotaBytes)
 const target=monthly?'本月流量':'配额'
 const scope=monthly?'本月显示的上传和下载':'配额已用'
 const retained=monthly?'历史明细和累计总量':'本月流量、历史明细和累计总量'
 if(!await XportOperation.ask({title:'确认重置'+target,
   detail:'账号「'+a.name+'」的'+scope+'将清零；'+retained+'保留。',
   confirmText:'确认清零',danger:true}))return
 const found=rows=>rows.find(x=>Number(x.id)===id)
 const cleared=cur=>Boolean(cur&&(monthly
  ?Number(cur.monthUpBytes)===0&&Number(cur.monthDownBytes)===0
  :Number(cur.upBytes||0)===0&&Number(cur.downBytes||0)===0))
 const recover=async()=>cleared(found((await api('/api/accounts')).accounts||[]))
 const write=()=>api(`/api/accounts/${id}/traffic/reset`,{method:'POST',body:'{}'})
 try{
  await XportOperation.run({
   title:'正在重置'+target,detail:a.name,
   perform:()=>monthly?mutationWithRecoveryV3(write,recover):applyConfirmedMutationV3(write,recover),
   verify:async()=>{
    const rows=await XportOperation.refreshAccounts()
    const cur=found(rows)
    if(!cur||(!monthly&&!cleared(cur))) throw uncertainMutationV3('流量清零状态未在最新列表确认')
   }
  })
  toast(target+'已重置')
 }catch(err){toast(err.message,true)}
}
async function refreshAccountsAfterDeleteV3(id){
  for(let attempt=0;attempt<6;attempt++){
   try{
    const d=await api('/api/accounts')
    state.accounts=d.accounts||[]
    renderAccountsV3()
    if(!state.accounts.some(a=>Number(a.id)===Number(id)))return true
   }catch{}
   if(attempt<5)await sleepV3(700)
  }
  return false
}
async function deleteAccountV3(id){
  const a=state.accounts.find(x=>x.id===id)
  if(!await XportOperation.ask({title:'确认删除账号',
    detail:'删除账号「'+(a?.name||id)+'」？\n对应 inbound 会从 Xray 配置移除，该账号的流量记录也会删除。',
    confirmText:'确认删除',danger:true}))return
  try{
   const outcome=await XportOperation.run({
    title:'正在删除账号',detail:a?.name||String(id),
    perform:()=>mutationWithRecoveryV3(()=>api(`/api/accounts/${id}`,{method:'DELETE'}),async()=>{const d=await api('/api/accounts');return!(d.accounts||[]).some(x=>Number(x.id)===id)}),
    verify:async()=>{if(!await refreshAccountsAfterDeleteV3(id))throw new Error('账号仍在列表中或列表暂时无法读取')}
   })
   toast(outcome?.xrayReady===false?'账号已删除；Xray 尚未确认恢复，请检查核心状态':'账号已删除',outcome?.xrayReady===false)
   void loadOverview(false,true).catch(()=>{})
   void loadOnlineConnectionsV3(false)
  }catch(e){
   // Never replay DELETE. Read the account list before declaring uncertainty.
   const absent=await refreshAccountsAfterDeleteV3(id)
   if(absent){
    toast('账号已从列表删除；Xray 状态请在概览中核对')
   }else{
    toast('删除结果未确认：'+e.message,true)
   }
  }
}


async function loadSettingsV3(){
 try{const d=await api('/api/settings'),f=$('#settings-form');for(const [k,v0] of Object.entries(d)){const el=f.elements.namedItem(k);if(!el)continue;let v=v0??'';if(k==='panelListen'&&/^:\d+$/.test(String(v)))v=String(v).slice(1);el.value=v}f.elements.currentPassword.value='';f.elements.newPassword.value='';const input=f.elements.namedItem('panelListen');if(input&&!input.parentElement.querySelector('.listen-hint'))input.insertAdjacentHTML('afterend','<small class="listen-hint">只填端口表示监听所有地址；需要限制地址时可填 127.0.0.1:8080。</small>')}catch(e){toast(e.message,true)}
}
async function saveSettingsV3(e){
 e.preventDefault();const f=e.currentTarget;let listen=String(formValue(f,'panelListen')||'').trim();if(/^\d+$/.test(listen))listen=':'+listen
 const body={panelListen:listen,panelBasePath:formValue(f,'panelBasePath'),panelDomain:formValue(f,'panelDomain'),panelCertFile:formValue(f,'panelCertFile'),panelKeyFile:formValue(f,'panelKeyFile'),xrayApiPort:Number(formValue(f,'xrayApiPort')),portMin:Number(formValue(f,'portMin')),portMax:Number(formValue(f,'portMax')),defaultRealitySni:formValue(f,'defaultRealitySni'),defaultRealityDest:formValue(f,'defaultRealityDest'),adminUsername:formValue(f,'adminUsername'),currentPassword:formValue(f,'currentPassword'),newPassword:formValue(f,'newPassword')}
 try{const d=await api('/api/settings',{method:'PUT',body:JSON.stringify(body)});f.elements.currentPassword.value='';f.elements.newPassword.value='';await loadSettingsV3();toast(d.restartRequired?'设置已保存；重启 X-port 后生效':'设置已保存')}catch(x){toast(x.message,true)}
}

let accountPollBusy=false
function canPollAccountsV3(){
 return !document.hidden&&state.page==='accounts'&&!$('#app').classList.contains('hidden')&&
  $('#modal').classList.contains('hidden')&&!XportOperation.busy&&!XportOperation.confirming&&
  !document.activeElement?.closest('#accounts-list')
}
async function pollAccountsV3(){
 if(accountPollBusy||!canPollAccountsV3())return
 accountPollBusy=true
 const previous=state.accounts
 try{
  const [data]=await Promise.all([api('/api/accounts'),loadOnlineConnectionsV3(false)])
  if(canPollAccountsV3()&&state.accounts===previous){
   state.accounts=data.accounts||[]
   renderAccountsV3()
  }
 }catch{}finally{accountPollBusy=false}
}

function initV3(){
 renderAccounts=renderAccountsV3;openAccountModal=openAccountModalV3;loadSettings=loadSettingsV3
 const add=$('#add-account');if(add)add.onclick=()=>openAccountModalV3()
 const settings=$('#settings-form');if(settings)settings.onsubmit=saveSettingsV3
 const dayUnit=$('#uptime-days')?.nextElementSibling;if(dayUnit)dayUnit.textContent='天'
 if(state.page==='accounts'){renderAccountsV3();void loadOnlineConnectionsV3(true)}
 if(xportOnlineTimer)clearInterval(xportOnlineTimer)
 xportOnlineTimer=setInterval(pollAccountsV3,10000)
 document.addEventListener('visibilitychange',pollAccountsV3)
}
document.addEventListener('DOMContentLoaded',initV3)

/* Display transport fields before security fields in Advanced. */
function reorderExpertSectionsV10(html){
 const template=document.createElement('template')
 template.innerHTML=html
 const body=template.content.querySelector('.expert-body')||template.content
 const sections=[...body.querySelectorAll('.expert-section')]
 const byTitle=title=>sections.find(section=>section.querySelector('.expert-section-title')?.textContent?.trim().startsWith(title))
 const xhttp=body.querySelector('#expert-xhttp-mode')?.closest('.expert-section')||byTitle('XHTTP')
 if(xhttp){
  const reality=body.querySelector('#expert-reality-target')?.closest('.expert-section')||byTitle('REALITY')
  const tls=body.querySelector('#expert-tls-alpn')?.closest('.expert-section')||byTitle('TLS')
  const security=reality||tls
  if(security)body.insertBefore(xhttp,security)
 }
 return template.innerHTML
}
const createAdvancedV3BeforeV10=createAdvancedV3
createAdvancedV3=(...args)=>reorderExpertSectionsV10(createAdvancedV3BeforeV10(...args))
const renderExpertV3BeforeV10=renderExpertV3
renderExpertV3=(...args)=>reorderExpertSectionsV10(renderExpertV3BeforeV10(...args))
