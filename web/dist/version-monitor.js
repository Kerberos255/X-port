/* Live version handoff. The HTML meta is stamped by the server, never
   inferred from the newest API response (which may already be a new build). */
(() => {
  'use strict'
  const loaded = document.querySelector('meta[name="xport-build-version"]')?.content || ''
  const state = {checking:false, waiting:false, seen:'', banner:null, dirty:false, handoff:null}
  const loggedIn = () => !document.getElementById('app')?.classList.contains('hidden')
  // A blurred but unsaved settings field is still unsaved. Track changes
  // conservatively rather than silently reloading after input loses focus.
  document.addEventListener('input',event=>{
    const target=event.target
    // Logging in is not an unsaved edit to the running control panel.
    if(!loggedIn()||!target?.closest?.('#app'))return
    if(!target.matches?.('input,select,textarea,[contenteditable="true"]'))return
    if(target.id==='fw-search'||target.type==='search')return
    state.dirty=true
  },true)
  // Once navigation leaves an editor, that page has already been dismissed.
  // Do not let a previously edited inline note block later self-updates.
  document.addEventListener('click',event=>{
    if(event.target?.closest?.('#nav [data-page]'))state.dirty=false
  },true)
  function editing() {
    if(state.dirty)return true
    if (document.querySelector('dialog[open]:not(#operation-progress), #modal:not(.hidden), .fw-edit-input')) return true
    // Only an explicitly confirmed panel handoff may ignore its own progress
    // dialog; all other operations must still prevent an automatic reload.
    if(!state.handoff && document.querySelector('#operation-progress[open]'))return true
    const active=document.activeElement
    return Boolean(active?.closest?.('#app')&&
      active.matches?.('input:not([type="checkbox"]), textarea, select, [contenteditable="true"]'))
  }
  function decision(info, isEditing=editing()) {
    if (!loaded || !info?.version || loaded.includes('__XPORT_VERSION__')) return 'unknown'
    if (info.version===loaded) return 'same'
    if (info.firewallPending) return 'pending'
    if (isEditing) return 'editing'
    return 'reload'
  }
  function banner() {
    if (state.banner) return state.banner
    const node = document.createElement('div')
    node.id = 'xport-version-banner'
    node.className = 'xport-version-banner'
    node.hidden = true
    node.setAttribute('role','status')
    node.innerHTML = '<div class="xport-version-copy"><strong>新版 X-port 已就绪</strong>'+
      '<small id="xport-version-reason"></small></div>'+
      '<button class="btn ghost" type="button" id="xport-version-refresh">刷新页面</button>'
    document.body.appendChild(node)
    node.querySelector('#xport-version-refresh').addEventListener('click',()=>{void check(true,true)})
    state.banner = node
    return node
  }
  function notice(reason) {
    const node=banner()
    node.hidden=false
    node.querySelector('#xport-version-reason').textContent=reason
  }
  function hideNotice() {if(state.banner)state.banner.hidden=true}
  function reloadTo(version) {
    const next=new URL(location.href)
    next.searchParams.set('_xport_ui',version)
    location.replace(next.toString())
  }
  // Bound each probe to both a short request timeout and the remaining
  // handoff deadline. A stalled fetch/response body must not trap the
  // progress dialog beyond its 120-second recovery window.
  async function probe(path) {
    const controller=new AbortController()
    const remaining=state.handoff?.deadline
      ? Math.max(1,state.handoff.deadline-Date.now()) : 8000
    const timer=setTimeout(()=>controller.abort(),Math.min(8000,remaining))
    try{
      const response=await fetch(path,{
        method:'GET',credentials:'same-origin',cache:'no-store',
        headers:{'Accept':'application/json'},signal:controller.signal
      })
      return {ok:response.ok,status:response.status,data:response.ok?await response.json():null}
    }finally{clearTimeout(timer)}
  }
  async function check(force=false,manual=false) {
    if(state.handoff?.reloading || state.checking || (!force && !loggedIn())) return null
    state.checking=true
    try {
      const update=state.handoff?.mode==='update'?state.handoff:null
      const suffix=update?.operationId?'?update='+encodeURIComponent(update.operationId):''
      const response=await probe('/api/xport/version'+suffix)
      if(!response.ok)return null
      const info=response.data
      if(update&&info){
        if(info.updateResult==='rolled_back'||info.updateResult==='rollback_failed')return info
        // Do not reload as soon as a candidate answers: it still has to
        // survive the supervisor's health checks.
        if(info.updateResult==='pending'||(update.requireOutcome&&info.updateResult!=='updated'))return info
      }
      // A restart invalidates all in-memory login sessions. The version
      // endpoint remains public (version only); firewall pending metadata
      // remains authenticated and is fetched only when a build changed.
      if(info?.version && info.version!==loaded){
        const guard=await probe('/api/xport/update-state')
        if(guard.ok){
          const stateInfo=guard.data
          info.firewallPending=Boolean(stateInfo.firewallPending)
        }else if(guard.status===401){
          // The browser needs a fresh login after restart. Its old session
          // cannot confirm pending rules; native recovery stays independent.
          info.sessionExpired=true
        }else{
          notice('无法确认防火墙待处理状态；暂缓自动刷新。')
          return info
        }
      }
      let result=decision(info)
      const handoff=state.handoff
      if(handoff){
        const normalized=v=>String(v||'').replace(/^v/i,'')
        const instanceChanged=Boolean(info.instance&&info.instance!==handoff.previousInstance)
        if(handoff.mode==='restart'){
          // Restarting the panel does not change the binary version.
          result=instanceChanged
            ? (editing()?'editing':'reload')
            : 'same'
        }else if(normalized(info.version)!==normalized(handoff.expectedVersion)){
          // A concurrent/rolled-back version must never count as this update.
          result='same'
        }
        info.handoffDecision=result
      }
      state.seen=String(info.version||'')
      if(result==='reload'){
        if(handoff){
          handoff.reloading=true
          window.XportOperation?.setStage?.('已确认新进程运行，正在刷新面板…')
        }
        reloadTo(info.version)
      }
      else if(result==='pending')notice('防火墙还有未确认的恢复任务；确认完成后自动刷新。')
      else if(result==='editing'){
        let accepted=false
        if(manual && !handoff && window.XportOperation && !window.XportOperation.busy &&
           !window.XportOperation.confirming){
          try{
            accepted=await window.XportOperation.ask({
              title:'确认刷新面板',
              detail:'页面存在未保存的输入。放弃更改并重新加载最新版本？',
              confirmText:'放弃并刷新',danger:true
            })
          }catch{}
        }
        if(accepted)reloadTo(info.version)
        else notice('检测到正在编辑或尚未保存的输入，请确认后手动刷新。')
      }
      else if(result==='same'&&!handoff)hideNotice()
      return info
    } catch {
      // A brief connection refusal is normal while systemd restarts X-port.
      return null
    } finally {state.checking=false}
  }
  async function waitFor(version,{mode='update',previousInstance='',operationId='',requireOutcome=false,timeoutMs=120000,pollMs=1100,navigationTimeoutMs=12000}={}) {
    if(state.waiting)throw new Error('已有面板更新或重启正在等待完成')
    if(mode!=='restart'&&mode!=='update')throw new Error('无效的面板等待模式')
    if(mode==='restart'&&!previousInstance)throw new Error('缺少重启前的进程标识，无法确认重启完成')
    if(!version)throw new Error('缺少目标版本，无法确认更新完成')
    state.waiting=true
    state.handoff={mode,expectedVersion:version,previousInstance,operationId,requireOutcome,reloading:false,deadline:Date.now()+timeoutMs}
    // The user explicitly confirmed that this operation will reload the UI.
    // Other dialogs, inline editors and pending native firewall recovery still
    // block navigation; only the handoff progress dialog is exempted.
    state.dirty=false
    let resolveNavigation
    const navigated=new Promise(resolve=>{resolveNavigation=resolve})
    const onPageHide=()=>resolveNavigation(true)
    window.addEventListener('pagehide',onPageHide,{once:true})
    const delay=ms=>new Promise(resolve=>setTimeout(resolve,ms))
    const deadline=state.handoff.deadline
    try {
      window.XportOperation?.setStage?.(
        mode==='restart'?'已安排面板重启，正在等待新进程响应…':'已安排面板更新，正在等待新版本启动…'
      )
      while(Date.now()<deadline){
        const info=await check(true)
        if(mode==='update'&&info?.updateResult==='rolled_back')
          throw new Error('更新未成功，已恢复旧版本并确认面板运行。')
        if(mode==='update'&&info?.updateResult==='rollback_failed')
          throw new Error('更新失败，回滚未确认。请通过 SSH 检查服务，不要重复提交更新。')
        if(state.handoff.reloading){
          const replaced=await Promise.race([navigated,delay(navigationTimeoutMs).then(()=>false)])
          if(!replaced)throw new Error('新进程已确认，但页面未能自动刷新，请检查浏览器连接')
          return
        }
        if(info?.handoffDecision==='pending')
          throw new Error('防火墙出现待确认的恢复任务，已暂停自动刷新；请先确认防火墙规则')
        if(info?.handoffDecision==='editing')
          throw new Error('仍有未关闭的编辑界面，自动刷新已暂停以免丢失内容')
        await delay(Math.min(pollMs,Math.max(1,deadline-Date.now())))
      }
      throw new Error('等待面板新进程超时，请检查服务状态后再手动刷新；不要重复提交更新')
    } finally {
      window.removeEventListener('pagehide',onPageHide)
      state.handoff=null
      state.waiting=false
    }
  }
  window.XportVersionMonitor=Object.freeze({check,waitFor,decision,loaded})
  // Other tabs detect a new server version without paying the cost of
  // full firewall process/Docker inspection on every poll.
  setInterval(()=>{if(!document.hidden)void check()},20000)
  document.addEventListener('visibilitychange',()=>{if(!document.hidden)void check()})
})()
