/* Inbound settings and system controls. */
let xportPanelListenHostV6=''
let xportSettingsAdminV6=''
function parsePanelListenV6(value){
 const v=String(value||'').trim()
 if(/^\d+$/.test(v))return{host:'',port:v}
 let m=v.match(/^:(\d+)$/);if(m)return{host:'',port:m[1]}
 m=v.match(/^(\[[^\]]+\]|[^:]+):(\d+)$/);if(m)return{host:m[1],port:m[2]}
 return{host:'',port:v.replace(/^:/,'')}
}
function joinPanelListenV6(host,port){return host?`${host}:${port}`:`:${port}`}
function settingsCredentialChangedV6(f){
 return String(formValue(f,'adminUsername')).trim()!==xportSettingsAdminV6||String(formValue(f,'newPassword')).length>0
}
function syncAdminReauthV6(){
 const f=$('#credentials-form'),changed=Boolean(f.dataset.ready)&&settingsCredentialChangedV6(f)
 const wrap=$('#settings-current-password-wrap'),current=f.elements.namedItem('currentPassword')
 wrap.hidden=!changed
 current.disabled=!changed
 current.required=changed
 if(!changed)current.value=''
 f.querySelector('button[type="submit"]').disabled=!changed||f.dataset.submitting==='1'
}
async function loadSettingsV6({networkOnly=false}={}){
 const f=$('#settings-form'),credentials=$('#credentials-form')
 try{
  const d=await api('/api/settings'),listen=parsePanelListenV6(d.panelListen)
  xportPanelListenHostV6=listen.host
  xportPortRangeV6={min:Number(d.portMin)||20000,max:Number(d.portMax)||60000}
  for(const [k,v] of Object.entries(d)){
   if(k==='panelListen')continue
   const el=f.elements.namedItem(k);if(el)el.value=v??''
  }
  f.elements.namedItem('panelListen').value=listen.port
  f.elements.namedItem('xrayApiPort').readOnly=Boolean(d.xrayApiPortOverridden)
  $('#xray-api-port-override').hidden=!d.xrayApiPortOverridden
  f.dataset.ready='1'
  f.querySelector('button[type="submit"]').disabled=false
  if(!networkOnly){
   xportSettingsAdminV6=String(d.adminUsername||'')
   credentials.reset()
   credentials.elements.namedItem('adminUsername').value=xportSettingsAdminV6
   credentials.dataset.ready='1'
   syncAdminReauthV6()
  }
 }catch(e){toast(e.message,true)}
}
async function saveSettingsV6(e){
 e.preventDefault()
 const f=e.currentTarget
 if(!f.dataset.ready||f.dataset.submitting==='1')return
 const port=String(formValue(f,'panelListen')||'').trim()
 if(!/^\d+$/.test(port)||Number(port)<1||Number(port)>65535){
  toast('面板端口必须是 1–65535',true);return
 }
 const body={panelListen:joinPanelListenV6(xportPanelListenHostV6,String(Number(port))),
  panelBasePath:formValue(f,'panelBasePath'),panelDomain:formValue(f,'panelDomain'),
  panelCertFile:formValue(f,'panelCertFile'),panelKeyFile:formValue(f,'panelKeyFile'),
  xrayApiPort:Number(formValue(f,'xrayApiPort')),
  portMin:Number(formValue(f,'portMin')),portMax:Number(formValue(f,'portMax')),
  defaultRealitySni:formValue(f,'defaultRealitySni'),
  defaultRealityDest:formValue(f,'defaultRealityDest')}
 const readMatches=async()=>{
  const d=await api('/api/settings')
  return Object.keys(body).every(key=>String(d[key]??'')===String(body[key]??''))
 }
 f.dataset.submitting='1'
 const button=f.querySelector('button[type="submit"]')
 button.disabled=true
 try{
  const result=await XportOperation.run({
   title:'正在保存系统设置',detail:'提交面板参数并核对最新配置',
   perform:()=>applyConfirmedMutationV3(
    ()=>api('/api/settings',{method:'PUT',body:JSON.stringify(body)}),readMatches,
    {requireXray:false}),
   verify:async()=>{if(!await readMatches())throw uncertainMutationV3('系统设置未在最新配置中确认')}
  })
  await loadSettingsV6({networkOnly:true})
  toast(result.value?.restartRequired||result.restartRequired?'设置已保存，重启 X-port 后生效':'设置已保存')
 }catch(err){toast((err.applied||err.uncertain?'设置结果未确认：':'')+err.message,true)}
 finally{f.dataset.submitting='0';button.disabled=false}
}
async function saveCredentialsV6(e){
 e.preventDefault()
 const f=e.currentTarget
 if(!f.dataset.ready||f.dataset.submitting==='1'||!settingsCredentialChangedV6(f))return
 const body={adminUsername:String(formValue(f,'adminUsername')).trim(),
  currentPassword:String(formValue(f,'currentPassword')),newPassword:String(formValue(f,'newPassword'))}
 if(!body.adminUsername||!body.currentPassword){
  syncAdminReauthV6()
  f.elements.namedItem(body.adminUsername?'currentPassword':'adminUsername').focus()
  toast('请填写管理员用户名和当前密码',true);return
 }
 if(body.newPassword){
  const n=new TextEncoder().encode(body.newPassword).length
  if(!body.newPassword.trim()||n<12||n>72){
   toast('新密码不能为空白，长度须为 12–72 字节',true);return
  }
 }
 f.dataset.submitting='1'
 syncAdminReauthV6()
 try{
  await XportOperation.run({
   title:'正在更新登录凭据',detail:'验证当前密码并更新管理员登录',
   perform:()=>api('/api/settings/credentials',{method:'PUT',body:JSON.stringify(body)})
  })
  xportSettingsAdminV6=body.adminUsername
  f.reset()
  f.elements.namedItem('adminUsername').value=xportSettingsAdminV6
  toast('登录凭据已更新')
 }catch(err){
  toast((err.status&&err.status<500?'':'未确认凭据更新结果，请先核对登录状态：')+err.message,true)
 }finally{f.dataset.submitting='0';syncAdminReauthV6()}
}
function initV6(){
 $('#settings-form').onsubmit=saveSettingsV6
 const credentials=$('#credentials-form')
 credentials.onsubmit=saveCredentialsV6
 for(const name of ['adminUsername','newPassword'])credentials.elements.namedItem(name).addEventListener('input',syncAdminReauthV6)
}
document.addEventListener('DOMContentLoaded',initV6)
