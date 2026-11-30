/* Account editor: form, transport selection and save flow. */
let xportPortRangeV6={min:20000,max:60000}

function editorPolicyV5(name,label,checked,{id}={}){
 return `<span class="editor-policy"><label class="editor-policy-control"><input ${id?`id="${id}"`:`name="${name}"`} type="checkbox" role="switch" aria-label="${label}" ${checked?'checked':''}><span class="editor-policy-track" aria-hidden="true"><i></i></span></label><span class="editor-policy-copy">${label}</span></span>`
}

function expertCapabilitiesV3(protocol,network,security){
 const method=network==='tcp'?'raw':network==='ws'?'websocket':network
 return {protocol,method,security,supportsFallbacks:(protocol==='vless'||protocol==='trojan')&&method==='raw'&&security==='tls',
  supportsHttpHeader:method==='raw',supportsReality:security==='reality',supportsTls:security==='tls',supportsXhttp:method==='xhttp'}
}

function accountQuotaCardV6(a){
 const quota=Number(a.quotaBytes||0)
 const monthly=quota>0&&Boolean(a.monthlyReset)
 const expiry=a.expiryTime?new Date(Number(a.expiryTime)-new Date().getTimezoneOffset()*60000).toISOString().slice(0,16):''
 return `<section class="quota-card full" aria-labelledby="account-quota-title">
 <div class="quota-card-heading"><h3 id="account-quota-title">配额与有效期</h3><span class="quota-mode" id="account-quota-mode"></span></div>
 <div class="quota-controls">
 <label>流量上限 / GB<input name="quota" type="number" min="0" step="any" value="${quota?quota/1073741824:''}" placeholder="0 = 不限"></label>
 <label>到期时间<input name="expiry" type="datetime-local" value="${expiry}"></label>
 </div>
 <div class="quota-reset-control">${editorPolicyV5('monthlyReset','每月 1 日重置配额',monthly)}</div>
 </section>`
}
function bindAccountQuotaV6(form){
 const card=form.querySelector('.quota-card')
 const quota=form.elements.namedItem('quota'),monthly=form.elements.namedItem('monthlyReset')
 const badge=card.querySelector('.quota-mode')
 const sync=()=>{
  monthly.disabled=!(Number(quota.value)>0)
  if(monthly.disabled)monthly.checked=false
  const mode=monthly.disabled?'unlimited':monthly.checked?'monthly':'manual'
  if(card.dataset.mode===mode)return
  card.dataset.mode=mode
  badge.textContent={unlimited:'不限流量',monthly:'月度配额',manual:'不自动重置'}[mode]
 }
 quota.addEventListener('input',sync)
 monthly.addEventListener('change',sync)
 sync()
}
function editorNetworkV9(value){
 const v=String(value||'').trim().toLowerCase()
 if(v===''||v==='tcp'||v==='raw')return'tcp'
 if(v==='ws'||v==='websocket')return'ws'
 if(v==='xhttp'||v==='splithttp')return'xhttp'
 return v
}
function editorSecurityChoicesV9(protocol,network){
 const p=String(protocol||'').toLowerCase(),n=editorNetworkV9(network)
 if(!['vless','trojan'].includes(p))return['none','tls']
 return['ws','httpupgrade'].includes(n)?['none','tls']:['none','tls','reality']
}
function editorVisionCompatibleV9(protocol,network,security){
 return String(protocol||'').toLowerCase()==='vless'&&editorNetworkV9(network)==='tcp'&&['tls','reality'].includes(String(security||'').toLowerCase())
}
function editorLabelV9(text,control,cls=''){
 return `<label${cls?` class="${cls}"`:''}>${text}${control}</label>`
}
function setTransportFieldVisibleV9(box,selector,visible){
 $$(selector,box).forEach(el=>{
  el.style.display=visible?'grid':'none'
  $$('input,select,textarea',el).forEach(control=>control.disabled=!visible)
 })
}
function resetExistingAdvancedAfterTransportChangeV9(details,full){
 if(!full.id||!details)return
 const c=$('#expert-content')
 // Only explicitly edited controls belong in the draft; copying the
 // entire old form also copies hidden/inactive defaults into the next mode.
 // Input/change events retain edited values (including structured Fallbacks).
 details._expertEpoch=(details._expertEpoch||0)+1
 delete details.dataset.loaded
 delete details.dataset.loading
 details._expertData=null
 if(c){c.className='advanced-loading muted tiny';c.textContent=''}
 // Keep an already expanded editor open and replace its mode-specific fields,
 // rather than waiting for it to be manually collapsed and reopened.
 if(details.open){
  details.dataset.loaded='1'
  void loadExpertV3(full.id,details,full)
 }
}
function renderNewAccountAdvancedV9(details){
 if(!details||(!details.open&&!details.dataset.loaded))return
 const protocol=String($('#protocol-select')?.value||'vless').toLowerCase()
 const network=editorNetworkV9($('#network-select')?.value||'tcp')
 const security=String($('#security-select')?.value||'none').toLowerCase()
 const d=expertCapabilitiesV3(protocol,network,security),old=details._expertData
 if(old?.protocol===d.protocol&&old.method===d.method&&old.security===d.security)return
 if(old&&old.protocol!==d.protocol)details._expertDraft=null
 mountExpertEditorV3(details,{xhttpMode:'auto',...d},{submitDefaults:true})
}
function bindNewAccountAdvanced(details,full){
 if(full.id||!details)return
 if(!details._newAccountAdvancedBound){
  details._newAccountAdvancedBound=true
  details.addEventListener('toggle',()=>renderNewAccountAdvancedV9(details))
 }
 renderNewAccountAdvancedV9(details)
}
function randomUUIDV10(){
 const c=globalThis.crypto
 if(c?.randomUUID)return c.randomUUID()
 const bytes=new Uint8Array(16)
 if(c?.getRandomValues)c.getRandomValues(bytes)
 else for(let i=0;i<bytes.length;i++)bytes[i]=Math.floor(Math.random()*256)
 bytes[6]=(bytes[6]&0x0f)|0x40
 bytes[8]=(bytes[8]&0x3f)|0x80
 const h=[...bytes].map(x=>x.toString(16).padStart(2,'0')).join('')
 return `${h.slice(0,8)}-${h.slice(8,12)}-${h.slice(12,16)}-${h.slice(16,20)}-${h.slice(20)}`
}
function uuidProtocolV10(p){return['vless','vmess'].includes(String(p||'').toLowerCase())}
function renderUUIDFieldV10(p,a={}){
 const box=$('#proto-credential-fields');if(!box)return
 if(!uuidProtocolV10(p)){box.innerHTML='';box.classList.add('hidden-field');return}
 let value=String(a.credential||'')
 if(!value&&!a.id){value=randomUUIDV10();a.credential=value}
 box.classList.remove('hidden-field')
 box.innerHTML=`<label class="uuid-field">${reqLabelV3('UUID')}<div class="uuid-control"><input name="credential" value="${esc(value)}" required autocomplete="off" spellcheck="false"><button type="button" class="uuid-regen" title="重新生成 UUID" aria-label="重新生成 UUID"><svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 12a9 9 0 1 1-2.64-6.36L21 8"/><path d="M21 3v5h-5"/></svg></button></div></label>`
 const input=box.querySelector('input[name="credential"]')
 box.querySelector('.uuid-regen')?.addEventListener('click',()=>{const v=randomUUIDV10();input.value=v;a.credential=v})
}
function accountProtocolFields(p,a={}){
 p=String(p||'vless').toLowerCase()
 const transport=!['socks','http'].includes(p)
 const network=editorNetworkV9(a.network||'tcp')
 const requestedSecurity=String(a.security||(p==='vless'||p==='trojan'?'reality':'none')).toLowerCase()
 let auth=''
 if(p==='vless'){
  const choices=editorSecurityChoicesV9(p,network),security=choices.includes(requestedSecurity)?requestedSecurity:choices[0]
  const canVision=editorVisionCompatibleV9(p,network,security)
  const flow=canVision?(a.flow||(a.id?'':'xtls-rprx-vision')):String(a.flow||'')
  auth=editorLabelV9('Flow',`<select name="flow"><option value="" ${flow===''?'selected':''}>无</option><option value="xtls-rprx-vision" ${flow==='xtls-rprx-vision'?'selected':''}>xtls-rprx-vision</option></select>`,'vless-flow')
 }
 if(p==='vmess')auth=editorLabelV9('VMess Security',`<select name="clientSecurity">${['auto','aes-128-gcm','chacha20-poly1305','none','zero'].map(x=>option(x,x,a.clientSecurity||'auto')).join('')}</select>`)
 if(p==='trojan')auth=editorLabelV9('Trojan 密码',`<input name="password" value="${esc(a.password||'')}" placeholder="留空自动生成">`)
 if(p==='shadowsocks'){
  const preferred='2022-blake3-aes-256-gcm'
  const methods=[preferred,'2022-blake3-aes-128-gcm','chacha20-ietf-poly1305','aes-256-gcm']
  if(a.shadowsocksSingle)methods.push('2022-blake3-chacha20-poly1305')
  if(a.method&&!methods.includes(a.method))methods.push(a.method)
  const placeholder=a.id?'留空保留；更换加密方式时自动生成':'留空自动生成'
  auth=editorLabelV9('加密方式',`<select name="method">${methods.map(x=>option(x,x,a.method||preferred)).join('')}</select>`)+editorLabelV9('服务器密码',`<input name="serverPassword" value="${esc(a.serverPassword||'')}" placeholder="${placeholder}">`)+(a.shadowsocksSingle?'':editorLabelV9('客户端密码',`<input name="password" value="${esc(a.password||'')}" placeholder="${placeholder}">`))
 }
 if(p==='socks'||p==='http'){
  auth=editorLabelV9('用户名',`<input name="username" value="${esc(a.username||'')}">`)+editorLabelV9('密码',`<input name="password" value="${esc(a.password||'')}" placeholder="留空自动生成">`)
  return `<div class="protocol-auth-only-grid">${auth}</div>`
 }
 if(!transport)return `<div class="protocol-auth-only-grid">${auth}</div>`
 const secChoices=editorSecurityChoicesV9(p,network),safeSecurity=secChoices.includes(requestedSecurity)?requestedSecurity:secChoices[0]
 const transportControls=editorLabelV9('传输',`<select name="network" id="network-select">${[['tcp','RAW'],['xhttp','XHTTP'],['grpc','gRPC'],['ws','WebSocket'],['httpupgrade','HTTPUpgrade']].map(([v,l])=>option(v,l,network)).join('')}</select>`)+editorLabelV9('传输安全',`<select name="security" id="security-select">${secChoices.map(x=>option(x,x.toUpperCase(),safeSecurity)).join('')}</select>`)
 const extras=editorLabelV9('Host',`<input name="host" value="${esc(a.host||'')}">`,'transport-host')+editorLabelV9('Path',`<input name="path" value="${esc(a.path||'')}" placeholder="/">`,'transport-path')+editorLabelV9('gRPC Service',`<input name="serviceName" value="${esc(a.serviceName||'')}">`,'transport-service')
 return `<div class="protocol-config-grid">${transportControls}${p==='vless'?auth:''}${extras}</div>${p!=='vless'&&auth?`<div class="protocol-auth-only-grid ${p==='shadowsocks'?'auth-three':''}">${auth}</div>`: ''}`
}
function refreshProtocolFields(full){
 const p=$('#protocol-select')?.value||full.protocol||'vless',box=$('#proto-fields');if(!box)return
 renderUUIDFieldV10(p,full)
 box.innerHTML=accountProtocolFields(p,full)
 const net=$('#network-select'),sec=$('#security-select'),details=$('#account-advanced')
 if(!net||!sec){box.classList.remove('has-vision-flow');bindNewAccountAdvanced(details,full);return}
 let preferredSecurity=String(sec.value||'none').toLowerCase()
 const flow=box.querySelector('.vless-flow'),flowSelect=flow?.querySelector('select[name="flow"]')
 let initial=true
 const renderSecurity=()=>{
  const n=editorNetworkV9(net.value),allowed=editorSecurityChoicesV9(p,n)
  let next=allowed.includes(preferredSecurity)?preferredSecurity:''
  if(!next&&preferredSecurity==='reality'&&allowed.includes('tls'))next='tls'
  if(!next)next=allowed[0]
  sec.innerHTML=allowed.map(x=>option(x,x.toUpperCase(),next)).join('')
  sec.value=next
 }
 const tune=(transportChanged=false)=>{
  renderSecurity()
  const n=editorNetworkV9(net.value),security=String(sec.value||'none').toLowerCase()
  setTransportFieldVisibleV9(box,'.transport-host',['ws','httpupgrade','xhttp'].includes(n))
  setTransportFieldVisibleV9(box,'.transport-path',['ws','httpupgrade','xhttp'].includes(n))
  setTransportFieldVisibleV9(box,'.transport-service',n==='grpc')
  const canVision=editorVisionCompatibleV9(p,n,security)
  box.classList.toggle('has-vision-flow',canVision)
  if(flow){
   flow.classList.toggle('hidden-field',!canVision)
   flow.style.display=canVision?'grid':'none'
   if(flowSelect)flowSelect.disabled=!canVision
  }
  if(transportChanged&&!initial)resetExistingAdvancedAfterTransportChangeV9(details,full)
  if(!full.id)renderNewAccountAdvancedV9(details)
  initial=false
 }
 net.addEventListener('change',()=>tune(true))
 sec.addEventListener('change',()=>{preferredSecurity=String(sec.value||'none').toLowerCase();tune(true)})
 tune(false)
 if(!full.id&&details)bindNewAccountAdvanced(details,full)
}
function accountFormHTML(a={}){
 const p=String(a.protocol||'vless').toLowerCase(),editing=Boolean(a.id)
 if(editing&&!a.editable)return `<div class="modal-title"><span>IMPORTED ACCOUNT</span><h2>${esc(a.name)}</h2></div><div class="readonly-note"><p>该账号包含当前内置编辑器不支持的配置，X-port 会保持原始 Xray 配置不变。</p></div>`
 const enabled=editing?Boolean(a.enabled):true
 const range=a._portMin&&a._portMax?`${a._portMin}–${a._portMax}`:`${xportPortRangeV6.min}–${xportPortRangeV6.max}`
 return `<form id="account-form" class="account-editor-form"><div class="account-editor-scroll"><div class="modal-title"><span>${editing?'EDIT ACCOUNT':'NEW ACCOUNT'}</span><h2>${editing?'编辑账号':'新增账号'}</h2></div><div class="form-grid account-editor-grid"><label class="protocol-first full">${reqLabelV3('协议')}<select name="protocol" id="protocol-select" ${editing?'disabled':''}>${protocols.map(x=>option(x,x.toUpperCase(),p)).join('')}</select>${editing?'<small class="field-hint">创建后不可修改</small>':''}</label><label>${reqLabelV3('账号')}<input name="name" value="${esc(a.name||'')}" required maxlength="80"></label><label><span class="field-label-line">${reqLabelV3('端口')} <span class="field-inline-note">（自动分配范围 ${esc(range)}）</span></span><input name="port" type="number" min="1" max="65535" value="${a.port||''}" required placeholder="请输入端口"></label><div class="full proto-credential-fields" id="proto-credential-fields"></div>${accountQuotaCardV6(a)}<div class="full proto-fields" id="proto-fields"></div><details id="account-advanced" class="advanced account-advanced full"><summary><span>高级</span><svg class="advanced-chevron" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m6 9 6 6 6-6"/></svg></summary><div id="expert-content" class="advanced-loading muted tiny"></div></details></div></div><div class="account-editor-footer"><div class="editor-policies">${editorPolicyV5('enabled','启用账号',enabled)}</div><div class="editor-actions"><button type="button" class="btn ghost" id="cancel-form">取消</button><button type="submit" class="btn primary">${editing?'保存并应用':'创建并应用'}</button></div></div></form>`
}
function accountSaveMatchesV3(body,saved,id,{privateFields=false}={}){
 if(!saved||Number(saved.id)!==Number(id))return false
 const clean=value=>String(value??'').trim(),lower=value=>clean(value).toLowerCase()
 const protocol=lower(body.protocol),network=editorNetworkV9(body.network),security=lower(body.security)||'none'
 const directs=protocol==='socks'||protocol==='http'
 if(clean(saved.name)!==clean(body.name)||lower(saved.protocol)!==protocol||
    (body.port&&Number(saved.port)!==body.port)||Boolean(saved.enabled)!==body.enabled||
    Boolean(saved.monthlyReset)!==body.monthlyReset||Number(saved.quotaBytes||0)!==body.quotaBytes||
    Number(saved.expiryTime||0)!==body.expiryTime)return false
 if(!directs&&(editorNetworkV9(saved.network)!==network||(lower(saved.security)||'none')!==security))return false
 if(protocol==='vless'&&clean(saved.flow)!==clean(body.flow))return false
 if(protocol==='shadowsocks'&&clean(body.method)&&lower(saved.method)!==lower(body.method))return false
 if(protocol==='vmess'&&clean(body.clientSecurity)&&lower(saved.clientSecurity)!==lower(body.clientSecurity))return false
 if(!directs&&['ws','httpupgrade','xhttp'].includes(network)&&
    (clean(saved.host)!==clean(body.host)||clean(saved.path)!==clean(body.path)))return false
 if(!directs&&network==='grpc'&&clean(saved.serviceName)!==clean(body.serviceName))return false
 if(security==='reality'&&['serverName','dest','shortId'].some(k=>clean(body[k])&&clean(saved[k])!==clean(body[k])))return false
 // List responses intentionally omit secret fields. A detail read after a lost
 // response can verify explicitly submitted values; blanks use server defaults.
 return !privateFields||(
  ['credential','username','privateKey'].every(k=>!clean(body[k])||clean(saved[k])===clean(body[k]))&&
  ['password','serverPassword'].every(k=>!body[k]||saved[k]===body[k])
 )
}
async function openAccountModalV3(a=null,opener){
 let full=a||{}
 if(a?.id){
  try{
   full=await api(`/api/accounts/${a.id}`)
   if(!sameAccountIdentityV3(a,full))throw accountIdentityChangedV3()
  }catch(e){toast(e.message,true);return}
  try{const d=await api('/api/settings');full={...full,_portMin:d.portMin,_portMax:d.portMax}}catch{}
 }
 else{
  try{const d=await api('/api/accounts/port-suggestion');full={...full,port:d.port,_portMin:d.min,_portMax:d.max};xportPortRangeV6={min:d.min,max:d.max}}
  catch{try{const d=await api('/api/settings');xportPortRangeV6={min:Number(d.portMin)||20000,max:Number(d.portMax)||60000};full={...full,_portMin:xportPortRangeV6.min,_portMax:xportPortRangeV6.max}}catch{}}
 }
 openModal(accountFormHTML(full),opener);if(full.id&&!full.editable)return
 $('#cancel-form').onclick=closeModal
 bindAccountQuotaV6($('#account-form'))
 refreshProtocolFields(full)
 const details=$('#account-advanced')
 if(full.id)details?.addEventListener('toggle',()=>{if(details.open&&!details.dataset.loaded){details.dataset.loaded='1';void loadExpertV3(full.id,details,full)}})
 $('#protocol-select')?.addEventListener('change',()=>{const p=$('#protocol-select').value;full={...full,protocol:p,credential:'',username:'',password:'',serverPassword:'',method:'',privateKey:'',shortId:'',serverName:'',dest:'',host:'',path:'',serviceName:'',network:'tcp',security:(p==='vless'||p==='trojan')?'reality':'none',flow:''};refreshProtocolFields(full)})
 $('#account-form').addEventListener('change',e=>{
  if(e.target.name!=='method')return
  for(const name of ['serverPassword','password']){
   const input=e.currentTarget.elements.namedItem(name)
   if(input)input.value=''
  }
 })
 $('#account-form').onsubmit=async e=>{
  e.preventDefault()
  const f=e.currentTarget
  // Even programmatic submit events must never issue a second write.
  if(f.dataset.submitting==='1')return
  if(details?.dataset.loading==='1'){toast('高级配置仍在读取，请稍后保存',true);return}
  f.dataset.submitting='1'
  const data=new FormData(f)
  const value=name=>data.get(name)??''
  const p=full.id?full.protocol:value('protocol')
  const port=Number(value('port')||0)
  const expiry=value('expiry')
  const body={name:value('name'),enabled:data.get('enabled')==='on',monthlyReset:data.get('monthlyReset')==='on',port,protocol:p,credential:value('credential'),username:value('username'),password:value('password'),serverPassword:value('serverPassword'),clientSecurity:value('clientSecurity'),method:value('method'),flow:value('flow'),network:value('network'),security:value('security'),serverName:value('serverName'),dest:value('dest'),privateKey:value('privateKey'),shortId:value('shortId'),host:value('host'),path:value('path'),serviceName:value('serviceName'),quotaBytes:Math.round(Number(value('quota')||0)*1073741824),expiryTime:expiry?new Date(expiry).getTime():0}
  const expertData=(details?.dataset.loaded==='1'&&details._expertData)?expertBodyFromFormV3(details._expertData):null
  // Advanced REALITY fields use IDs, not form names. Send their current values
  // in the base write too, since Xray validates SNI/key before expert PUT.
  if(body.security==='reality'&&expertData?.security==='reality'){
   if(expertData.realityServerNames.length)body.serverName=expertData.realityServerNames[0]
   if(expertData.realityTarget)body.dest=expertData.realityTarget
   if(expertData.realityPrivateKey)body.privateKey=expertData.realityPrivateKey
   if(expertData.realityShortIds.length)body.shortId=expertData.realityShortIds[0]
  }
  if(expertData)body.expert=expertData
  const b=f.querySelector('button[type=submit]')
  b.disabled=true;b.textContent='应用中…'
  let savedID=Number(full.id||0)
  const expertMatches=async id=>!expertData||expertConfigMatchesV3(
   expertData,await api(`/api/accounts/${id}/expert`,accountIdentityOptionsV3(full)),{creating:!full.id})
  const readMatches=async id=>{
   const saved=await api(`/api/accounts/${id}`)
   return sameAccountIdentityV3(full,saved)&&accountSaveMatchesV3(
    {...body,port:body.port||Number(full.port||0)},saved,id,{privateFields:true}
   )&&await expertMatches(id)
  }
  try{
   // Snapshot the authoritative IDs before the write. A stale rendered list
   // cannot distinguish an existing port conflict from a newly created row.
   let before=new Set()
   if(!full.id){
    const snapshot=await api('/api/accounts')
    before=new Set((snapshot.accounts||[]).map(x=>Number(x.id)))
   }
   const outcome=await XportOperation.run({
    title:full.id?'正在保存账号':'正在创建账号',
    detail:(body.name||'账号')+' · '+(body.port||'自动端口')+' / '+String(p).toUpperCase(),
    perform:async()=>{
     const result=full.id
      ?await mutationWithRecoveryV3(()=>accountWriteAfterMaintenanceV3(()=>api(`/api/accounts/${full.id}`,accountIdentityOptionsV3(full,{method:'PUT',body:JSON.stringify(body)}))),()=>readMatches(full.id))
      :await createAccountWithRecoveryV3(body,before,undefined,created=>readMatches(created.id))
     savedID=Number(full.id||result.value?.id||0)
     if(!savedID){
      const uncertain=new Error('创建请求结果尚未确认；请刷新账号列表，不要重复创建')
      uncertain.uncertain=true
      throw uncertain
     }
     return result
    },
    verify:async()=>{
     const rows=await XportOperation.refreshAccounts()
     const saved=rows.find(x=>Number(x.id)===savedID)
     if(!sameAccountIdentityV3(full,saved)||!accountSaveMatchesV3(body,saved,savedID)||!await expertMatches(savedID))
      throw uncertainMutationV3('账号配置与提交内容不一致')
    }
   })
   closeModal()
   void loadOnlineConnectionsV3(false).catch(()=>{})
   const action=full.id?'账号已更新':'账号已创建'
   const delayed=outcome?.xrayReady===false
   toast(delayed?action+'；Xray 尚未确认恢复，请检查核心状态':action,delayed)
  }catch(err){
   const uncertain=Boolean(err.applied||err.uncertain)
   if(err?.status===412){b.textContent='账号已变更，请重新打开'}
   else if(!uncertain){f.dataset.submitting='0';b.disabled=false;b.textContent=full.id?'保存并应用':'创建并应用'}
   toast(err.message,true)
  }
 }
}
