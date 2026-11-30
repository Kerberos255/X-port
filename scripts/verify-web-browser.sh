#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DIST="$ROOT/web/dist"
TMP="$(mktemp -d -t xport-web-browser.XXXXXXXX)"
PORT="${XPORT_BROWSER_TEST_PORT:-18765}"
SERVER_PID=""
cleanup() {
  if [[ -n "$SERVER_PID" ]]; then kill "$SERVER_PID" 2>/dev/null || true; fi
  rm -rf "$TMP"
}
trap cleanup EXIT

BROWSER=""
for candidate in google-chrome-stable google-chrome chromium chromium-browser; do
  if command -v "$candidate" >/dev/null 2>&1; then BROWSER="$(command -v "$candidate")"; break; fi
done
[[ -n "$BROWSER" ]] || { echo "Chrome/Chromium is required for browser regression checks" >&2; exit 1; }

cp -a "$DIST/." "$TMP/"
python3 - "$TMP/index.html" <<'PY'
from pathlib import Path
import re
import sys
p = Path(sys.argv[1])
s = p.read_text(encoding='utf-8')
pattern = r'(<script src="/app\.js(?:\?[^\"]*)?" defer></script>)'
if not re.search(pattern, s):
    raise SystemExit('app.js script marker not found')
s = re.sub(pattern, r'<script src="/__mock.js"></script>\1', s, count=1)
# Standalone browser tests serve static files, so emulate the Go HTML stamp.
s = s.replace('__XPORT_VERSION__', 'browser-test')
s = s.replace('</body>', '<script src="/__driver.js" defer></script></body>', 1)
p.write_text(s, encoding='utf-8')
PY

cat > "$TMP/__mock.js" <<'JS'
(() => {
  const json = (body, status = 200) => Promise.resolve(new Response(JSON.stringify(body), {
    status,
    headers: {'Content-Type': 'application/json'}
  }))
  const account = {
    id: 1, name: 'alpha', port: 23456, protocol: 'vless', network: 'tcp', security: 'tls',
    credential: '11111111-1111-4111-8111-111111111111', enabled: true, editable: true,
    monthlyReset: false, upBytes: 0, downBytes: 0, quotaBytes: 0, expiryTime: 0
  }
  globalThis.__mockAccount = account
  const expert = {
    protocol:'vless', method:'raw', security:'tls', acceptProxyProtocol:false,
    fallbacksJson:'[{"path":"/legacy","dest":80,"xver":0}]', httpHeaderJson:'',
    supportsFallbacks:true, supportsHttpHeader:true, supportsReality:false, supportsTls:true, supportsXhttp:false,
    tlsAlpn:['http/1.1'], tlsMinVersion:'', tlsMaxVersion:'', tlsCipherSuites:'',
    tlsRejectUnknownSni:false, tlsCertificatesJson:'[]'
  }
  globalThis.__mockExpert = expert
  globalThis.__mockExpertWrites = 0
  globalThis.__mockLastAccountEdit = null
  globalThis.__mockHoldNextExpertRead = false
  globalThis.__mockFailNextExpertRead = false
  globalThis.__releaseHeldExpertRead = null
  globalThis.__fwConfirmCalls = 0
  globalThis.__fwConfirmResult = false
  globalThis.__fwWriteHold = false
  globalThis.__fwReleaseWrite = null
  globalThis.__accountToggleHold = false
  globalThis.__accountReleaseWrite = null
  globalThis.__accountToggleCalls = 0
  globalThis.__accountDeleteCalls = 0
  globalThis.__accountDeleteHold = false
  globalThis.__accountDeleteRelease = null
  globalThis.__mockAccountDeleted = false
  globalThis.__mockCreatedAccount = null
  globalThis.__mockCreateCalls = 0
  globalThis.__mockCreateMaintenanceBusy=0
  globalThis.__mockRejectedMaintenanceWrites=0
  globalThis.__mockCreatedRequest = null
  globalThis.__mockNewExpert = null
  globalThis.__mockEditMaintenanceBusy=0
  globalThis.__mockEditCalls=0
  globalThis.__mockNewExpertWrites=0
  globalThis.__fwExternalRemoveCalls = 0
  globalThis.__fwExternalConfirmCalls = 0
  globalThis.__fwExternalLastRemove = null
  globalThis.__mockCreateMode = 'success'
  globalThis.__mockShareURI='vless://example-token@proxy.example.com:23456'
  globalThis.__mockShareFail=false
  globalThis.__mockClipboardDenied=false
  globalThis.__mockCopiedLink=''
  Object.defineProperty(navigator,'clipboard',{configurable:true,value:{
    writeText:async value=>{
      if(globalThis.__mockClipboardDenied)throw new Error('permission denied')
      globalThis.__mockCopiedLink=String(value)
    }
  }})
  globalThis.__mockCloneCalls = 0
  globalThis.__mockAccountResetCalls = 0
  globalThis.__mockBackupCalls = 0
  globalThis.__mockBackups = []
  globalThis.__mockXrayActive = true
  globalThis.__mockXrayVersion = 'test'
  globalThis.__mockXrayLatest = 'test-next'
  globalThis.__mockXrayAvailable = false
  globalThis.__mockXrayRestartCalls = 0
  globalThis.__mockGeodataCurrent = 'test'
  globalThis.__mockGeodataLatest = 'test-next'
  globalThis.__mockGeodataAvailable = false
  globalThis.__mockGlobalConfig = {routing:{},dns:{},outbounds:[],policy:{}}
  globalThis.__mockSettings = {panelListen:'127.0.0.1:8080',panelBasePath:'/',panelCertFile:'',
    panelKeyFile:'',panelDomain:'',panelTLS:false,xrayApiPort:10085,portMin:20000,
    portMax:60000,defaultRealitySni:'',defaultRealityDest:'',adminUsername:'admin'}
  globalThis.__fwExtraRules = []
  globalThis.__mockFwPending=null
  globalThis.__fwControlPending = false
  globalThis.__pendingConfirmSeenWhileBusy = null
  globalThis.__xportServerVersion = 'browser-test'
  globalThis.__xportPending = false
  globalThis.confirm = message => {
    globalThis.__fwConfirmCalls++
    if(globalThis.__fwControlPending && String(message).includes('规则已临时修改')){
      globalThis.__pendingConfirmSeenWhileBusy=Boolean(document.querySelector('#operation-progress')?.open)
      return false
    }
    return globalThis.__fwConfirmResult
  }
  let fwNote = '主节点 · REALITY'
  let fwPurpose = 'Xray · VLESS'
  let fwExternalPort = 443
  let fwExternalProto = 'tcp'
  globalThis.fetch = (input, init = {}) => {
    const u = new URL(typeof input === 'string' ? input : input.url, location.href)
    const path = u.pathname
    const method = String(init.method || 'GET').toUpperCase()
    if (path === '/api/login' && method === 'POST') {
      globalThis.__mockLoggedIn = true
      return json({ok:true})
    }
    if (path === '/api/accounts' && method === 'GET') globalThis.__mockAccountsCalls = (globalThis.__mockAccountsCalls || 0) + 1
    if (path === '/api/xray/update' && method === 'GET') globalThis.__mockXrayCheckCalls = (globalThis.__mockXrayCheckCalls || 0) + 1
    if (path === '/api/accounts' && !globalThis.__mockLoggedIn) {
      globalThis.__mockAccountsCalledBeforeLogin = true
      return new Promise(()=>{})
    }
    if (path === '/api/overview' && !globalThis.__mockLoggedIn) return json({error:'unauthorized'},401)
    if (path === '/api/overview') return json({
      system: {hostname:'ci-node', os:'Linux', distribution:'Linux', kernelVersion:'test', systemType:'linux', hostAddress:'127.0.0.1',hostIPv6:'2001:db8::1234',cpuCores:4,load5:0.2,load15:0.3, bootTime:0,
        uptimeSeconds:100, cpuPercent:1, load1:0.1, memoryUsed:1, memoryTotal:2, diskUsed:1, diskTotal:2,
        networkRx:0, networkTx:0, xrayVersion:globalThis.__mockXrayVersion, xrayActive:globalThis.__mockXrayActive},
      accounts: {total:1, enabled:1}, xportVersion:'browser-test'
    })
    if (path === '/api/accounts' && method === 'GET') return json({accounts:[
      ...(globalThis.__mockAccountDeleted?[]:[account]),
      ...(globalThis.__mockCreatedAccount?[globalThis.__mockCreatedAccount]:[])
    ]})
    const applyNewExpert=body=>{
      if(!body)return
      globalThis.__mockNewExpertWrites++
      globalThis.__mockNewExpert={
        ...body,supportsReality:body.security==='reality',supportsTls:body.security==='tls',
        supportsXhttp:body.method==='xhttp',supportsFallbacks:false,supportsHttpHeader:false,
        ...(body.security==='reality'?{
          realityPrivateKey:body.realityPrivateKey||'fixture-generated-key',
          realityShortIds:body.realityShortIds?.length?body.realityShortIds:['0123456789abcdef']
        }:{})
      }
    }
    if (path === '/api/accounts' && method === 'POST') {
      if(globalThis.__mockCreateMaintenanceBusy>0){
        globalThis.__mockCreateMaintenanceBusy--
        globalThis.__mockRejectedMaintenanceWrites++
        return json({error:'another maintenance operation is in progress'},409)
      }
      globalThis.__mockCreateCalls++
      const body=JSON.parse(init.body||'{}')
      globalThis.__mockCreatedRequest=body
      if(globalThis.__mockCreateMode==='conflict-recovered'){
        globalThis.__mockCreatedAccount={id:2,name:body.name,port:body.port||23741,
          protocol:body.protocol,credential:body.credential||account.credential,enabled:Boolean(body.enabled),editable:true,upBytes:0,downBytes:0,
          quotaBytes:Number(body.quotaBytes||0),expiryTime:Number(body.expiryTime||0),
          monthlyReset:Boolean(body.monthlyReset),network:body.network,security:body.security,
          serverName:body.serverName,dest:body.dest,privateKey:body.privateKey,shortId:body.shortId,
          flow:body.flow,host:body.host,path:body.path,serviceName:body.serviceName}
        applyNewExpert(body.expert)
        return json({error:'port '+(body.port||23741)+' is already used by "'+body.name+'"'},400)
      }
      if(globalThis.__mockCreateMode==='real-conflict')
        return json({error:'port '+(body.port||23741)+' is already used by "existing"'},400)
      globalThis.__mockCreatedAccount={id:2,name:body.name,port:body.port||23741,
        protocol:body.protocol,credential:body.credential||account.credential,enabled:Boolean(body.enabled),editable:true,upBytes:0,downBytes:0,
          quotaBytes:Number(body.quotaBytes||0),expiryTime:Number(body.expiryTime||0),
          monthlyReset:Boolean(body.monthlyReset),network:body.network,security:body.security,
          serverName:body.serverName,dest:body.dest,privateKey:body.privateKey,shortId:body.shortId,
          flow:body.flow,host:body.host,path:body.path,serviceName:body.serviceName}
      applyNewExpert(body.expert)
      return json(globalThis.__mockCreatedAccount,201)
    }
    if (path === '/api/accounts/1/clone' && method === 'POST') {
      globalThis.__mockCloneCalls++
      const input=JSON.parse(init.body||'{}')
      globalThis.__mockCreatedAccount={id:2,name:input.name,port:input.port||23741,
        protocol:account.protocol,enabled:true,editable:true,upBytes:0,downBytes:0}
      return json(globalThis.__mockCreatedAccount,201)
    }
    if (path === '/api/accounts/1/traffic/reset' && method === 'POST') {
      globalThis.__mockAccountResetCalls++
      if(account.quotaBytes){account.upBytes=0;account.downBytes=0}
      else{account.monthUpBytes=0;account.monthDownBytes=0}
      return json({ok:true})
    }
    if (path === '/api/accounts/1' && method === 'DELETE') {
      globalThis.__accountDeleteCalls++
      if(globalThis.__accountDeleteHold)
        return new Promise(resolve=>{globalThis.__accountDeleteRelease=()=>{globalThis.__mockAccountDeleted=true;resolve(json({ok:true}))}})
      globalThis.__mockAccountDeleted=true
      return json({ok:true})
    }
    if (path === '/api/accounts/1' && method === 'PUT') {
      const body=JSON.parse(init.body||'{}')
      globalThis.__mockLastAccountEdit=body
      Object.assign(account,{name:body.name,port:body.port,enabled:Boolean(body.enabled),
        monthlyReset:Boolean(body.monthlyReset),quotaBytes:Number(body.quotaBytes||0),
        expiryTime:Number(body.expiryTime||0),security:body.security,network:body.network,
        serverName:body.serverName,dest:body.dest,privateKey:body.privateKey,shortId:body.shortId,
          flow:body.flow,host:body.host,path:body.path,serviceName:body.serviceName})
      Object.assign(expert,{security:body.security,method:body.network==='tcp'?'raw':body.network,
        supportsReality:body.security==='reality',supportsTls:body.security==='tls',
        supportsFallbacks:body.security==='tls'&&body.network==='tcp',
        supportsHttpHeader:body.network==='tcp',supportsXhttp:body.network==='xhttp'})
      if(body.expert){globalThis.__mockExpertWrites++;Object.assign(expert,body.expert)}
      return json(account)
    }
    if (path === '/api/accounts/1/traffic' && method === 'GET')
      return json({since:'2026-11-14',monthTotal:globalThis.__mockAccountResetCalls?0:23,lifetimeTotal:990,months:[{month:'2026-11',up:123,down:234,status:'partial'},{month:'2026-10',up:0,down:0,status:'unrecorded'}]})
    if (path === '/api/accounts/1' && method === 'GET') return json(account)
    if (path === '/api/accounts/2' && method === 'PUT') {
      if(globalThis.__mockEditMaintenanceBusy>0){
        globalThis.__mockEditMaintenanceBusy--
        globalThis.__mockRejectedMaintenanceWrites++
        return json({error:'another maintenance operation is in progress'},409)
      }
      globalThis.__mockEditCalls++
      const body=JSON.parse(init.body||'{}')
      if(!globalThis.__mockCreatedAccount)return json({error:'missing account'},404)
      if(globalThis.__mockEditDrop==='before')return Promise.reject(new TypeError('Failed to fetch'))
      Object.assign(globalThis.__mockCreatedAccount,{
        name:body.name,credential:body.credential||globalThis.__mockCreatedAccount.credential,
        port:body.port||globalThis.__mockCreatedAccount.port,
        enabled:Boolean(body.enabled),monthlyReset:Boolean(body.monthlyReset),
        quotaBytes:Number(body.quotaBytes||0),expiryTime:Number(body.expiryTime||0),
        network:body.network,security:body.security,serverName:body.serverName,
        dest:body.dest,privateKey:body.privateKey,shortId:body.shortId,
        flow:body.flow,host:body.host,path:body.path,serviceName:body.serviceName
      })
      applyNewExpert(body.expert)
      if(globalThis.__mockEditDrop==='after')return Promise.reject(new TypeError('Failed to fetch'))
      return json(globalThis.__mockCreatedAccount)
    }
    if (path === '/api/accounts/2' && method === 'GET')
      return json(globalThis.__mockCreatedAccount||{error:'missing newly created account'})
    if (path === '/api/accounts/1/enabled' && method === 'PATCH') {
      globalThis.__accountToggleCalls++
      const next=Boolean(JSON.parse(init.body||'{}').enabled)
      if(globalThis.__accountToggleHold)
        return new Promise(resolve=>{globalThis.__accountReleaseWrite=()=>{account.enabled=next;resolve(json({ok:true}))}})
      account.enabled=next
      return json({ok:true})
    }
    if (path === '/api/accounts/1/share' && method === 'GET')
      return globalThis.__mockShareFail?json({error:'share endpoint unavailable'},503):
        json({uri:globalThis.__mockShareURI})
    if (/^\/api\/accounts\/\d+\/expert$/.test(path) && method === 'PUT')
      return json({error:'the editor must submit expert settings in the account write'},400)
    if (path === '/api/accounts/2/expert' && method === 'GET')
      return json(globalThis.__mockNewExpert||{})
    if (path === '/api/accounts/1/expert' && method === 'GET') {
      if(globalThis.__mockFailNextExpertRead){
        globalThis.__mockFailNextExpertRead=false
        return json({error:'temporary advanced read failure'},503)
      }
      if(globalThis.__mockHoldNextExpertRead){
        globalThis.__mockHoldNextExpertRead=false
        const snapshot=JSON.parse(JSON.stringify(expert))
        return new Promise(resolve=>{globalThis.__releaseHeldExpertRead=()=>resolve(json(snapshot))})
      }
      return json(expert)
    }
    if (path === '/api/accounts/online') {
      if (globalThis.__holdOnline) { globalThis.__holdOnline=false; return new Promise(resolve=>{globalThis.__finishOnline=(sample)=>resolve(json(sample))}) }
      if (globalThis.__failOnline) { globalThis.__failOnline=false; return json({error:'unavailable'},503) }
      return json(globalThis.__mockAccountOnline || {connections:{}})
    }
    if (path === '/api/accounts/port-suggestion') return json({port:23741,min:20000,max:60000})
    if (path === '/api/firewall' && method === 'GET') return json({
      backend:'firewalld',active:true,writable:!globalThis.__fwReadOnly,unsafeReason:globalThis.__fwReadOnly?'独立 INPUT 过滤链需要检查':'',managers:['firewalld'],defaultZone:'public',zones:['public'],services:{public:['ssh']},
      notice:'预览：简单端口规则展示；底层链可能影响结果',
      pending:globalThis.__mockFwPending?[globalThis.__mockFwPending]:[],rules:[
        {id:'firewalld:public:22/tcp',port:22,protocol:'tcp',zone:'public',backend:'firewalld',runtime:true,permanent:true,access:'区域：public',purpose:'未识别',purposeSource:'unknown',usage:'unused',note:'保留规则',protected:true,xray:false},
        {id:'firewalld:public:'+fwExternalPort+'/'+fwExternalProto,port:fwExternalPort,protocol:fwExternalProto,zone:'public',backend:'firewalld',runtime:true,permanent:true,access:'区域：public',purpose:'HTTPS',purposeSource:'manual',note:'网站入口',protected:false,xray:false,kind:'port',action:'allow',managed:false,revision:'111122223333444455556666'},
        {id:'firewalld:public:2053/tcp',port:2053,protocol:'tcp',zone:'public',backend:'firewalld',runtime:true,permanent:true,access:'区域：public',purpose:fwPurpose,purposeSource:'xray',note:fwNote,protected:false,managed:true,xray:true,usage:'used',usageDetails:[{port:2053,protocol:'tcp',pid:1242,name:'xray'}],action:'allow',kind:'port',canToggle:true,accountId:1,accountName:'Alpha inbound',accountEnabled:true},
        {id:'firewalld:public:8443/tcp',port:8443,protocol:'tcp',zone:'public',backend:'firewalld',runtime:true,permanent:false,access:'区域：public',purpose:'Xray · Trojan',purposeSource:'xray',note:'临时放行，需同步',protected:false,xray:true},
        {id:'firewalld:public:rich:443/udp:deny:ipv4',port:443,protocol:'udp',family:'ipv4',zone:'public',backend:'firewalld',runtime:true,permanent:true,action:'deny',kind:'rich',access:'区域：public',purpose:'未识别',protected:true,usage:'unused'},
        {id:'firewalld:public:rich:443/udp:deny:ipv6',port:443,protocol:'udp',family:'ipv6',zone:'public',backend:'firewalld',runtime:true,permanent:true,action:'deny',kind:'rich',access:'区域：public',purpose:'未识别',protected:true,usage:'unused'},
        {id:'firewalld:public:51820/udp',port:51820,protocol:'udp',zone:'public',backend:'firewalld',runtime:true,permanent:true,access:'区域：public',purpose:'未识别',purposeSource:'unknown',note:'WireGuard 站点互联',protected:false,xray:false,usage:'unused',action:'deny'},
        {id:'firewalld:public:22022/tcp',port:22022,protocol:'tcp',zone:'public',backend:'firewalld',runtime:true,permanent:true,access:'区域：public',purpose:'SSH · 管理端口',purposeSource:'ssh',note:'',protected:true,xray:false,usage:'used',usageDetails:[{port:22022,protocol:'tcp',pid:12345,name:'sshd'}],action:'allow',kind:'port',canToggle:false},
        {id:'firewalld:public:39000-40000/tcp',port:0,rangeStart:39000,rangeEnd:40000,protocol:'tcp',zone:'public',backend:'firewalld',runtime:true,permanent:true,access:'区域：public',purpose:'FTP 被动模式 · Pure-FTPd（配置匹配）',purposeSource:'ftp-config',note:'',protected:true,xray:false,usage:'unused',action:'allow',kind:'port',canToggle:false},
        {id:'firewalld:public:8444/tcp',port:8444,protocol:'tcp',zone:'public',backend:'firewalld',runtime:true,permanent:true,access:'区域：public',purpose:'未识别',purposeSource:'unknown',note:'',protected:true,xray:false,usage:'used',usageDetails:[{port:8444,protocol:'tcp',name:'web-svc',container:true}],action:'allow',kind:'port',canToggle:false}
        ,...globalThis.__fwExtraRules
      ]})
    if (path === '/api/firewall/notes' && method === 'PUT') {
      fwNote = JSON.parse(init.body).note
      return json({note:fwNote})
    }
    if (path === '/api/firewall/purpose' && method === 'PUT') {
      fwPurpose=JSON.parse(init.body).purpose
      return json({purpose:fwPurpose})
    }
    if (path === '/api/firewall/raw' && method === 'GET') return json({ruleset:'table inet firewalld {\\n chain INPUT { type filter hook input priority 10; }\\n}'})
    if (path === '/api/firewall/rules' && method === 'POST') {
      globalThis.__fwMutationCalls=(globalThis.__fwMutationCalls||0)+1
      const input=JSON.parse(init.body||'{}')
      const commit=()=>{
        if(input.action==='add')
          globalThis.__fwExtraRules.push({
            id:'firewalld:'+input.zone+':'+input.port+'/'+input.protocol,
            port:input.port,protocol:input.protocol,zone:input.zone,
            backend:'firewalld',runtime:true,permanent:true,managed:true,
            protected:false,kind:'port',action:'allow',purpose:'未识别',note:'',usage:'unused'
          })
        if(input.action==='remove')
          globalThis.__fwExtraRules=globalThis.__fwExtraRules.filter(
            r=>r.port!==input.port||r.protocol!==input.protocol||r.zone!==input.zone)
        return json({ok:true,pending:false})
      }
      if(globalThis.__fwWriteHold)
        return new Promise(resolve=>{globalThis.__fwReleaseWrite=()=>resolve(commit())})
      return commit()
    }
    if (path === '/api/firewall/control' && method === 'POST') {
      globalThis.__fwControlCalls=(globalThis.__fwControlCalls||0)+1
      const req=JSON.parse(init.body||'{}')
      globalThis.__fwLastControl=req
      if(globalThis.__fwControlPending){
        globalThis.__mockFwPending={
          id:req.id,token:'test-token',deadline:Date.now()+120000,kind:req.action
        }
        return json({ok:true,pending:true,id:req.id,token:'test-token'})
      }
      if(req.action==='add-drop'){
        globalThis.__fwExtraRules.push({
          id:req.id,port:req.port,protocol:req.protocol,zone:req.zone,
          backend:'firewalld',runtime:true,permanent:true,managed:true,
          protected:false,kind:'rich',family:'both',action:'deny',
          purpose:'拒绝策略',note:'',usage:'unused'
        })
      }
      return json({ok:true,pending:false,id:req.id})
    }
    if(path==='/api/firewall/external/remove'&&method==='POST'){
      const body=JSON.parse(init.body||'{}')
      globalThis.__fwExternalRemoveCalls++
      globalThis.__fwExternalLastRemove=body
      const found=globalThis.__fwExtraRules.find(r=>r.id===body.id)
      if(!found||body.revision!==found.revision||body.externalAcknowledged!==true)
        return json({error:'missing revision or explicit acknowledgment'},409)
      globalThis.__fwExtraRules=globalThis.__fwExtraRules.filter(r=>r.id!==body.id)
      globalThis.__mockFwPending={
        id:body.id,token:'ci-restore-token'.padEnd(32,'0'),
        deadline:Date.now()+120000,kind:'remove-allow'
      }
      return json({ok:true,pending:true,...globalThis.__mockFwPending})
    }
    if(path==='/api/firewall/rules/confirm'&&method==='POST'){
      const body=JSON.parse(init.body||'{}')
      if(globalThis.__mockFwPending?.kind==='remove-allow'){
        if(body.id!==globalThis.__mockFwPending.id||
           body.token!==globalThis.__mockFwPending.token)
          return json({error:'bad native restore token'},403)
        globalThis.__fwExternalConfirmCalls++
      }
      globalThis.__mockFwPending=null
      return json({ok:true})
    }
    if (path === '/api/firewall/edit' && method === 'POST') {
      globalThis.__fwEditCalls=(globalThis.__fwEditCalls||0)+1
      globalThis.__fwLastEdit=JSON.parse(init.body||'{}')
      fwExternalPort=Number(globalThis.__fwLastEdit.newPort)
      fwExternalProto=String(globalThis.__fwLastEdit.newProtocol)
      return json({ok:true,pending:false})
    }
    if (path === '/api/xport/version' && method === 'GET')
      return json({version:globalThis.__xportServerVersion})
    if (path === '/api/xport/update' && method === 'GET')
      return json({current:globalThis.__xportServerVersion,latest:'browser-test-next',available:false})
    if (path === '/api/xport/update-state' && method === 'GET')
      return json({firewallPending:globalThis.__xportPending})
    if (path === '/api/xray/restart' && method === 'POST') {
      globalThis.__mockXrayRestartCalls++
      return json({ok:true})
    }
    if (path === '/api/xray/update' && method === 'GET') return json({
      current:globalThis.__mockXrayVersion,latest:globalThis.__mockXrayLatest,
      available:globalThis.__mockXrayAvailable
    })
    if (path === '/api/xray/update' && method === 'POST') {
      if (JSON.parse(init.body||'{}').expectedVersion !== globalThis.__mockXrayLatest)
        return json({error:'update target changed; check for updates and confirm again',code:'update_target_changed'},409)
      globalThis.__mockXrayVersion=globalThis.__mockXrayLatest
      globalThis.__mockXrayAvailable=false
      return json({current:globalThis.__mockXrayVersion})
    }
    if (path === '/api/xray/rollback' && method === 'GET') return json({current:globalThis.__mockXrayVersion,previous:globalThis.__mockRollbackPrevious||'test',available:true})
    if (path === '/api/xray/rollback' && method === 'POST') {
      globalThis.__mockXrayVersion='test'
      return json({current:'test'})
    }
    if (path === '/api/xray/geodata' && method === 'GET') return json({
      current:globalThis.__mockGeodataCurrent,latest:globalThis.__mockGeodataLatest,
      available:globalThis.__mockGeodataAvailable
    })
    if (path === '/api/xray/geodata' && method === 'POST') {
      if (JSON.parse(init.body||'{}').expectedVersion !== globalThis.__mockGeodataLatest)
        return json({error:'update target changed; check for updates and confirm again',code:'update_target_changed'},409)
      globalThis.__mockGeodataCurrent=globalThis.__mockGeodataLatest
      globalThis.__mockGeodataAvailable=false
      return json({current:globalThis.__mockGeodataCurrent})
    }
    if (path === '/api/settings' && method === 'PUT') {
      const settingsPayload=JSON.parse(init.body||'{}')
      if(['adminUsername','newPassword','currentPassword'].some(k=>k in settingsPayload))
        return json({error:'credentials must be sent separately'},400)
      Object.assign(globalThis.__mockSettings,settingsPayload)
      return json({restartRequired:false})
    }
    if (path === '/api/settings/credentials' && method === 'PUT') {
      const payload=JSON.parse(init.body||'{}')
      if(Object.keys(payload).sort().join()!=='adminUsername,currentPassword,newPassword')
        return json({error:'unexpected keys'},400)
      if(payload.currentPassword!=='test-current-password')return json({error:'current password is incorrect'},403)
      globalThis.__mockSettings.adminUsername=payload.adminUsername
      return json({ok:true,sessionRotated:true})
    }
    if (path === '/api/settings') return json(globalThis.__mockSettings)
    if (path === '/api/backups/import' && method === 'POST') {
      globalThis.__mockBackupCalls++
      const entry={name:'browser-import-'+globalThis.__mockBackupCalls+'.json.gz',createdAt:Date.now(),size:1024}
      globalThis.__mockBackups.push(entry)
      return json(entry,201)
    }
    if (path === '/api/backups' && method === 'POST') {
      globalThis.__mockBackupCalls++
      const entry={name:'browser-backup-'+globalThis.__mockBackupCalls+'.json.gz',createdAt:Date.now(),size:1024,trafficFresh:true}
      globalThis.__mockBackups.push(entry)
      return json(entry,201)
    }
    if (path === '/api/backups' && method === 'GET') return json({backups:globalThis.__mockBackups})
    if (path.startsWith('/api/backups/') && method === 'DELETE') {
      const name=decodeURIComponent(path.split('/').at(-1))
      globalThis.__mockBackups=globalThis.__mockBackups.filter(x=>x.name!==name)
      return json({ok:true})
    }
    if (path === '/api/logs'){
      const service=u.searchParams.get('service')
      if(u.searchParams.get('lines')!=='300')return json({error:'unexpected log line count'},400)
      const journalUnit=service==='xray'?'managed-xray-fixture.service':'xport.service'
      if(service==='xport'&&globalThis.__mockSlowPanelLogs)
        return new Promise(resolve=>{globalThis.__resolvePanelLogs=()=>resolve(json({logs:'stale panel log',journalUnit},200))})
      if(globalThis.__mockJournalError)return json({error:'journal unavailable',journalUnit},502)
      const logs='browser-log-ok '+service+(globalThis.__mockLongJournal?'\n'+('older\n'.repeat(295))+'newest':'')
      return json({logs,journalUnit})
    }
    if (path === '/api/xray/config' && method === 'PUT') {
      globalThis.__mockGlobalConfig=JSON.parse(init.body||'{}').config
      return json({config:globalThis.__mockGlobalConfig})
    }
    if (path === '/api/xray/config') {
      if(globalThis.__heldConfigReads)
        return new Promise(resolve=>globalThis.__heldConfigReads.push(config=>resolve(json({config}))))
      return json({config:globalThis.__mockGlobalConfig})
    }
    return json({ok:true})
  }
  // Act on the real custom confirmation rather than a browser-native
  // confirm(). This also proves the dialog was actually opened.
  const confirmDialog=document.querySelector('#operation-confirm')
  const nativeShow=confirmDialog.showModal.bind(confirmDialog)
  confirmDialog.showModal=()=>{
    nativeShow()
    globalThis.__fwConfirmCalls++
    // Click-through coverage exercises explicit Confirm/Cancel buttons.
    // The older regression suite keeps its automatic confirmation helper.
    if(globalThis.__manualConfirmationTest)return
    const text=confirmDialog.querySelector('#operation-confirm-detail').textContent
    // An initial risk confirmation may also mention 120 seconds.
    // Only the POST-write recovery prompt is intentionally declined.
    const pending=globalThis.__fwControlPending&&text.includes('规则已临时修改')
    if(pending)globalThis.__pendingConfirmSeenWhileBusy=Boolean(document.querySelector('#operation-progress')?.open)
    const agree=pending?false:Boolean(globalThis.__fwConfirmResult)
    queueMicrotask(()=>confirmDialog.querySelector(agree?'#operation-confirm-apply':'#operation-confirm-cancel').click())
  }
})()
JS

cat > "$TMP/__driver.js" <<'JS'
(() => {
  const mark = (status, detail='') => {
    document.documentElement.dataset.browserRegression = status
    document.documentElement.dataset.browserRegressionDetail = detail
  }
  mark('running','driver initialized')
  window.addEventListener('error',e=>{globalThis.__lastBrowserError=String(e.message||'script error');mark('error',globalThis.__lastBrowserError)})
  window.addEventListener('unhandledrejection',e=>mark('rejection',String(e.reason||'unhandled rejection')))
  const sleep = ms => new Promise(r => setTimeout(r, ms))
  async function waitFor(selector, timeout=3000) {
    const end = Date.now() + timeout
    while (Date.now() < end) {
      const node = document.querySelector(selector)
      if (node) return node
      await sleep(25)
    }
    throw new Error(`timeout waiting for ${selector}`)
  }
  async function waitForValue(selector, want, timeout=3000) {
    const end = Date.now() + timeout
    while (Date.now() < end) {
      const node = document.querySelector(selector)
      if (node && String(node.value || '') === want) return node
      await sleep(25)
    }
    const got = document.querySelector(selector)?.value || ''
    throw new Error(`timeout waiting for ${selector}=${want}; got=${got}`)
  }
  async function waitForValueContains(selector, part, timeout=3000) {
    const end = Date.now() + timeout
    while (Date.now() < end) {
      const node = document.querySelector(selector)
      if (node && String(node.value || '').includes(part)) return node
      await sleep(25)
    }
    throw new Error(`timeout waiting for ${selector} to contain ${part}`)
  }
  async function waitForTextContains(selector,part,timeout=3500) {
    const end=Date.now()+timeout
    while(Date.now()<end) {
      const node=document.querySelector(selector)
      if(node && String(node.textContent||'').includes(part)) return node
      await sleep(25)
    }
    throw new Error('timeout waiting for text '+selector+' to contain '+part)
  }
  function assertContained(container, node, label) {
    const outer = container.getBoundingClientRect()
    const inner = node.getBoundingClientRect()
    if (inner.left < outer.left - 2 || inner.right > outer.right + 2) {
      throw new Error(`${label} overflows horizontally: ${Math.round(inner.left)}..${Math.round(inner.right)} outside ${Math.round(outer.left)}..${Math.round(outer.right)}`)
    }
  }
  window.addEventListener('load', async () => {
    try {
      await waitFor('#login:not(.hidden)')
      if (!document.querySelector('#app').classList.contains('hidden') ||
          globalThis.__mockAccountsCalledBeforeLogin)
        throw new Error('an unauthorized overview opened the app or fetched accounts')
      document.querySelector('#login-user').value = 'fixture'
      document.querySelector('#login-pass').value = 'fixture-password-only'
      document.querySelector('#login-form').requestSubmit()
      await waitFor('#app:not(.hidden)')
      if (globalThis.__mockAccountsCalls || globalThis.__mockXrayCheckCalls)
        throw new Error('opening overview must not fetch accounts or release metadata')
      // Five real navigation button clicks: order, active page, unified
      // SVG sizing, and no missing sections. This must not be a static
      // screenshot-only assertion.
      const navOrder=['overview','accounts','firewall','xray','system']
      const navBtns=[...document.querySelectorAll('#nav > button')]
      if(navBtns.length!==navOrder.length||
         navBtns.some((b,i)=>b.dataset.page!==navOrder[i]))
        throw new Error('navigation buttons are not in the approved order')
      for(const button of navBtns){
        const svg=button.querySelector(':scope > svg.nav-icon')
        if(!svg||svg.getAttribute('viewBox')!=='0 0 24 24'||
           svg.getAttribute('stroke-width')!=='1.8'||
           svg.getAttribute('aria-hidden')!=='true')
          throw new Error('navigation icon is not standardized: '+button.dataset.page)
        const bounds=svg.getBoundingClientRect()
        if(Math.abs(bounds.width-20)>1||Math.abs(bounds.height-20)>1)
          throw new Error('navigation icon has inconsistent dimensions: '+button.dataset.page)
        button.click()
        await waitFor('#page-'+button.dataset.page+'.active')
        if(document.querySelectorAll('#nav button.active').length!==1||
           !button.classList.contains('active'))
          throw new Error('navigation click did not activate requested page: '+button.dataset.page)
      }
      if (!globalThis.__mockAccountsCalls || !globalThis.__mockXrayCheckCalls)
        throw new Error('accounts and Xray pages did not fetch their own data')
      navBtns[0].click()
      await waitFor('#page-overview.active')
      const gauges = document.querySelectorAll('#page-overview .status-gauge-ring')
      if (gauges.length !== 4) throw new Error('expected four overview status gauges, got '+gauges.length)
      if (!document.querySelector('#status-load-value')?.textContent.includes('%')) throw new Error('load gauge did not update')
      const healthLabel = document.querySelector('#page-overview .health-row')
      const healthStatus = document.querySelector('#page-overview .health-row b')
      const serviceSub = document.querySelector('#page-overview .service-row small')
      if (!healthLabel || !healthStatus || !serviceSub) throw new Error('overview readability elements missing')
      for (const [node,minSize] of [[healthLabel,11],[healthStatus,11],[serviceSub,10.5]]) {
        if (parseFloat(getComputedStyle(node).fontSize) < minSize) throw new Error('overview text too small: '+node.className)
      }
      if (!document.querySelector('#server-details .is-ipv6 b')?.textContent.includes('2001:db8::1234')) throw new Error('IPv6 row missing')
      const popup = document.querySelector('body > .status-gauge-floating')
      if (!popup || !popup.hidden) throw new Error('body-level tooltip should start hidden')
      const label = document.querySelector('#page-overview .status-gauge-title')
      label.dispatchEvent(new PointerEvent('pointerenter',{pointerType:'mouse'}))
      if (!popup.hidden) throw new Error('label must not trigger popup')
      gauges[0].dispatchEvent(new PointerEvent('pointerenter',{pointerType:'mouse'}))
      if (popup.hidden || popup.querySelectorAll('.status-gauge-row').length !== 4) throw new Error('ring must trigger compact tooltip')
      if (getComputedStyle(popup).position !== 'fixed') throw new Error('popup is not viewport-level')
      if (Number(getComputedStyle(popup).zIndex) < 60) throw new Error('tooltip must stack above cards')
      const detailNumber = popup.querySelector('.status-gauge-row b')
      const detailStyle = getComputedStyle(detailNumber)
      if (detailNumber.getBoundingClientRect().height > 35 || detailStyle.borderRadius === '50%') throw new Error('legacy ring CSS leaked into popup rows')
      const rect = popup.getBoundingClientRect()
      if (rect.left < 0 || rect.right > innerWidth+1 || rect.top < 0 || rect.bottom > innerHeight+1) throw new Error('tooltip escapes viewport')
      gauges[0].dispatchEvent(new PointerEvent('pointerleave',{pointerType:'mouse'}))
      if (!popup.hidden) throw new Error('hover popup must hide after leaving ring')
      gauges[0].click()
      if (gauges[0].getAttribute('aria-expanded') !== 'true') throw new Error('ring click did not pin details')
      let detailsUpdates=0
      const marker=Symbol('manual overview request'),originalAPI=api,originalFacts=renderOverviewFacts
      try{
        api=async (...args)=>{
          const request=originalAPI(...args)
          api=originalAPI
          const result=await request
          return {...result,system:{...result.system,[marker]:true}}
        }
        renderOverviewFacts=sys=>{if(sys[marker])detailsUpdates++;originalFacts(sys)}
        await loadOverview(false,true)
      }finally{api=originalAPI;renderOverviewFacts=originalFacts}
      if(detailsUpdates!==1)throw new Error('overview refresh should render server details only once, got '+detailsUpdates)
      if (gauges[0].getAttribute('aria-expanded') !== 'true' || popup.hidden) throw new Error('refresh unpinned details')
      document.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape'}))
      if (!popup.hidden) throw new Error('Escape did not close popup')
      gauges[0].click()
      document.querySelector('#page-overview .status-gauge-title').dispatchEvent(new PointerEvent('pointerdown',{bubbles:true}))
      if (!popup.hidden) throw new Error('outside click did not close popup')
      state.overview.system.hostIPv6 = ''
      renderOverviewFacts(state.overview.system)
      if (document.querySelector('#server-details .is-ipv6')) throw new Error('IPv6 row should hide when absent')
      state.overview.system.hostIPv6 = '2001:db8::1234'
      state.overview.system.hostAddress = '2001:db8::1234'
      renderOverviewFacts(state.overview.system)
      if (document.querySelector('#server-details .is-ipv6')) throw new Error('IPv6-only server must not show duplicate address')
      document.querySelector('#nav [data-page="accounts"]').click()

      const mock=globalThis.__mockAccount
      Object.assign(mock,{monthUpBytes:123,monthDownBytes:234,allTimeBytes:890,lifetimeUpBytes:300,lifetimeDownBytes:590,upBytes:80,downBytes:123})
      await loadAccounts()
      const usage=await waitFor('.traffic-account')
      if(!usage.textContent.includes('357 B')||!usage.textContent.includes('累计 890 B')||getComputedStyle(usage.querySelector('.mini-bar')).visibility!=='hidden')
        throw new Error('unlimited account mixes quota with actual month or shows a progress bar')
      const resetMonthButton=document.querySelector('.account-row [data-act="reset"]')
      if(resetMonthButton?.getAttribute('aria-label')!=='重置本月流量')
        throw new Error('unlimited account is missing the monthly display reset')
      const lifetimeOffset=cell=>cell.lastElementChild.getBoundingClientRect().top-cell.getBoundingClientRect().top
      const unlimitedLifetimeOffset=lifetimeOffset(usage)
      const checkSummaryAlignment=()=>{
        const metrics=['sum-total','sum-active','sum-traffic','sum-monthly'].map(id=>document.getElementById(id))
        const expected=metrics[0].getBoundingClientRect().top
        const size=getComputedStyle(metrics[0]).fontSize
        if(metrics.some(n=>Math.abs(n.getBoundingClientRect().top-expected)>1||getComputedStyle(n).fontSize!==size))
          throw new Error('summary values no longer share size and vertical alignment')
      }
      checkSummaryAlignment()
      const accountList=document.querySelector('#accounts-list')
      const groupedAccountRow=accountList.querySelector('.account-row')
      const scrollOwner=document.querySelector('#app>main')
      if(getComputedStyle(accountList).rowGap!=='0px'||getComputedStyle(groupedAccountRow).boxShadow!=='none')
        throw new Error('accounts should use one shared card without per-row shadows or gaps')
      if(getComputedStyle(scrollOwner).overflowY!=='visible'||document.scrollingElement!==document.documentElement)
        throw new Error('the document must own the only page scrollbar')
      const checkTrafficSummary=(period,up,down,total)=>{
        if(document.querySelector('#sum-traffic-direction-label').textContent!==period+'上传 / 下载'||
           document.querySelector('#sum-traffic-label').textContent!==period+'流量'||
           document.querySelector('#sum-traffic-up').textContent!==up||
           document.querySelector('#sum-traffic-down').textContent!==down||
           document.querySelector('#sum-monthly').textContent!==total)
          throw new Error('summary does not show a consistent traffic period')
      }
      checkTrafficSummary('本月','↑ 123 B','↓ 234 B','357 B')
      const allPeriod=document.querySelector('#traffic-period [data-period="all"]')
      allPeriod.click()
      checkTrafficSummary('累计','↑ 300 B','↓ 590 B','890 B')
      const trafficNote=document.querySelector('#traffic-note')
      if(allPeriod.getAttribute('aria-pressed')!=='true'||!trafficNote.hidden)
        throw new Error('cumulative selection or complete coverage is wrong')
      checkSummaryAlignment()
      Object.assign(mock,{allTimeBytes:990})
      await loadAccounts()
      checkTrafficSummary('累计','↑ 300 B','↓ 590 B','990 B')
      if(document.querySelector('#sum-traffic-coverage')||trafficNote.hidden||
         !trafficNote.dataset.tip.includes('100 B')||trafficNote.tabIndex!==0)
        throw new Error('legacy combined traffic gap must be a tooltip only')
      Object.assign(mock,{allTimeBytes:890})
      await loadAccounts()
      document.querySelector('#traffic-period [data-period="month"]').click()
      checkTrafficSummary('本月','↑ 123 B','↓ 234 B','357 B')
      if(!trafficNote.hidden) throw new Error('lifetime gap leaked into monthly summary')
      const trafficButton=document.querySelector('.traffic-account'), editButton=document.querySelector('.account-action[data-act="edit"]')
      if(![trafficButton,editButton].every(b=>b.classList.contains('account-hint'))||
         trafficButton.dataset.tooltip!=='查看月度流量'||editButton.dataset.tooltip!=='编辑账号')
        throw new Error('traffic and edit controls should use one tooltip style')
      async function checkTrafficDetail(monthTotal){
        const opener=document.querySelector('.traffic-account')
        opener.focus()
        opener.click()
        await waitForTextContains('#account-traffic-detail','未记录')
        const modal=document.querySelector('#modal')
        const heading=document.getElementById(modal.getAttribute('aria-labelledby'))
        if(!modal.matches(':modal')||!modal.contains(document.activeElement)||!heading?.textContent.includes('月度流量统计'))
          throw new Error('account dialogs must open as named native modals with focus inside')
        const detail=document.querySelector('#account-traffic-detail')
        if(!detail.textContent.includes('记录不完整')||!detail.textContent.includes('最近 12 个月')||
           detail.querySelector('.traffic-unrecorded')?.getAttribute('colspan')!=='3'||
           detail.querySelector('.traffic-month-badge')?.textContent!=='本月'||
           detail.querySelector('.traffic-current td:last-child')?.textContent!=='357 B'||
           [...detail.querySelectorAll('.traffic-detail-summary dd')].map(x=>x.textContent).join()!==monthTotal+',990 B'||
           detail.querySelector('canvas,svg,[class*="trend"]'))
          throw new Error('history summary must preserve monthly display, lifetime and the raw ledger')
        detail.querySelector('#traffic-detail-close').click()
        if(modal.open||!modal.classList.contains('hidden')||document.activeElement!==opener)
          throw new Error('traffic modal footer must close and restore focus to the opener')
      }
      await checkTrafficDetail('23 B')
      const monthResetBefore=globalThis.__mockAccountResetCalls
      document.querySelector('.account-row [data-act="reset"]').click()
      await new Promise(resolve=>setTimeout(resolve,60))
      if(globalThis.__mockAccountResetCalls!==monthResetBefore) throw new Error('canceling reset wrote traffic')
      globalThis.__fwConfirmResult=true
      document.querySelector('.account-row [data-act="reset"]').click()
      await waitForTextContains('#toast','本月流量已重置')
      globalThis.__fwConfirmResult=false
      if(globalThis.__mockAccountResetCalls!==monthResetBefore+1||mock.allTimeBytes!==890||
         mock.lifetimeUpBytes!==300||mock.lifetimeDownBytes!==590||mock.upBytes!==80||mock.downBytes!==123)
        throw new Error('monthly reset changed cumulative or quota data')
      checkTrafficSummary('本月','↑ 0 B','↓ 0 B','0 B')
      await checkTrafficDetail('0 B')
      Object.assign(mock,{monthUpBytes:123,monthDownBytes:234})
      Object.assign(mock,{quotaBytes:900,monthlyReset:true})
      await loadAccounts()
      const finite=await waitFor('.traffic-account')
      if(!finite.textContent.includes('203 B / 900 B')||!finite.textContent.includes('累计 890 B')||
         getComputedStyle(finite.querySelector('.mini-bar')).visibility!=='visible'||finite.textContent.includes('357 B'))
        throw new Error('monthly quota row must show quota usage and lifetime traffic as separate values')
      const finiteLifetimeOffset=lifetimeOffset(finite)
      Object.assign(mock,{monthlyReset:false})
      await loadAccounts()
      const noAutoReset=await waitFor('.traffic-account')
      if(!noAutoReset.textContent.includes('203 B / 900 B')||!noAutoReset.textContent.includes('累计 890 B')||
         noAutoReset.textContent.includes('每月 1 日重置'))
        throw new Error('non-monthly quota row must show lifetime traffic without a reset schedule')
      if([finiteLifetimeOffset,lifetimeOffset(noAutoReset)].some(offset=>Math.abs(offset-unlimitedLifetimeOffset)>1))
        throw new Error('lifetime line shifts by quota mode')
      const toolbar=document.querySelector('.account-row .account-actions')
      const buttons=[...toolbar.querySelectorAll('button')]
      if(buttons.map(b=>b.dataset.act).join()!=='toggle,edit,clone,share,reset,delete'||
         buttons.some(b=>!b.getAttribute('aria-label'))||
         buttons.slice(1).some(b=>!b.querySelector('svg[aria-hidden="true"]')))
        throw new Error('account actions must be ordered, labeled and grouped with the switch')
      Object.assign(mock,{quotaBytes:0,monthlyReset:false,monthUpBytes:0,monthDownBytes:0,allTimeBytes:0,lifetimeUpBytes:0,lifetimeDownBytes:0,upBytes:0,downBytes:0})
      await loadAccounts()

      globalThis.__mockAccountOnline={peers:{1:2},connections:{1:5}}
      await loadOnlineConnectionsV3()
      let online=await waitFor('.account-row .online-pill')
      if(online.textContent.trim()!=='在线 2'||!online.title.includes('5 条 TCP 连接'))
        throw new Error('online view must distinguish peer count from raw TCP sockets')
      globalThis.__mockAccountOnline={connections:{1:3}}
      await loadOnlineConnectionsV3()
      online=await waitFor('.account-row .online-pill')
      if(online.textContent.trim()!=='在线 3')
        throw new Error('online view must preserve fallback for responses without peer counts')
      globalThis.__mockAccountOnline={peers:{},connections:{}}
      await loadOnlineConnectionsV3()
      online=await waitFor('.account-row .online-pill')
      if(online.textContent.trim()!=='离线')
        throw new Error('online view kept stale peer counts')
      globalThis.__holdOnline=true
      const staleOnline=loadOnlineConnectionsV3()
      await loadOnlineConnectionsV3()
      globalThis.__finishOnline({peers:{1:4},connections:{1:8}})
      await staleOnline
      if(document.querySelector('.account-row .online-pill').textContent.trim()!=='离线')
        throw new Error('late online response overwrote a newer one')
      globalThis.__failOnline=true
      await loadOnlineConnectionsV3()
      if(document.querySelector('.account-row .online-pill').textContent.trim()!=='未检测')
        throw new Error('online read failure was shown as a known connection state')
      globalThis.__holdOnline=true
      const oldPageOnline=loadOnlineConnectionsV3()
      switchPage('overview')
      switchPage('accounts')
      globalThis.__finishOnline({peers:{1:4},connections:{1:8}})
      await oldPageOnline
      if(document.querySelector('.account-row .online-pill')?.textContent.trim()==='在线 4')
        throw new Error('online response from previous page visit was accepted')
      const accountSubtitle = await waitFor('.account-row .account-name small')
      if (parseFloat(getComputedStyle(accountSubtitle).fontSize) < 11) throw new Error('account subtitle too small')
      // Status belongs in the badge, not in an internal implementation note.
      renderXrayUpdateState(null)
      const xrayNote = document.querySelector('#xray-page-update-note')
      if (!xrayNote || !xrayNote.hidden) throw new Error('Xray checking message must not expose internal note')
      renderXrayUpdateState({current:'25.9.11',latest:'25.9.11',available:false})
      if (!xrayNote.hidden || xrayNote.textContent) throw new Error('Xray success note should be hidden')
      renderXrayUpdateState(null,'Test update failure')
      if (xrayNote.hidden || !xrayNote.textContent.includes('Test update failure')) throw new Error('Xray error message should remain visible')
      renderXrayUpdateState({current:'25.9.11',latest:'25.9.11',available:false})
      const clone = await waitFor('.account-row button[data-act="clone"]')
      const clonesBeforeCancel=globalThis.__mockCloneCalls
      clone.click()
      const cloneForm = await waitFor('#clone-form')
      await waitForValue('#clone-port', '23741')
      if ((cloneForm.textContent || '').includes('协议与传输参数会复制')) throw new Error('legacy clone explanation is visible')
      document.querySelector('#clone-cancel').click()
      if(globalThis.__mockCloneCalls!==clonesBeforeCancel||document.querySelector('#clone-form'))
        throw new Error('canceling a clone must close the form without writing')
      // Execute the real clone submit twice and verify one POST + new ID.
      document.querySelector('.account-row button[data-act="clone"]').click()
      const liveClone=await waitFor('#clone-form')
      await waitForValue('#clone-port','23741')
      liveClone.querySelector('input[name="name"]').value='cloned-browser'
      const priorClones=globalThis.__mockCloneCalls
      const cloneEvent={preventDefault(){},currentTarget:liveClone}
      await Promise.all([liveClone.onsubmit(cloneEvent),liveClone.onsubmit(cloneEvent)])
      if(globalThis.__mockCloneCalls!==priorClones+1)
        throw new Error('clone must send exactly one write despite simultaneous submits')
      if(!state.accounts.some(x=>Number(x.id)===2&&x.name==='cloned-browser'&&Number(x.port)===23741))
        throw new Error('clone did not confirm newly created ID, name and port')
      if(XportOperation.busy||!document.querySelector('#modal').classList.contains('hidden'))
        throw new Error('clone operation did not finish and close its editor')
      globalThis.__mockCreatedAccount=null
      await loadAccounts()
      // Share modal, QR URL, clipboard permission denial and empty host.
      const shareButton=await waitFor('.account-row button[data-act="share"]')
      shareButton.click()
      const shareLink=await waitForValueContains('#share-link','vless://')
      if(!document.querySelector('#share-qr')?.src.includes('/api/accounts/1/qr?host='))
        throw new Error('share QR URL did not include authenticated account route')
      document.querySelector('#copy-share').click()
      await sleep(20)
      if(globalThis.__mockCopiedLink!==shareLink.value)
        throw new Error('share link was not copied to clipboard')
      globalThis.__mockClipboardDenied=true
      document.querySelector('#copy-share').click()
      await waitForTextContains('#toast','复制失败')
      globalThis.__mockClipboardDenied=false
      const shareHost=document.querySelector('#share-host')
      shareHost.value=''
      document.querySelector('#reload-share').click()
      await sleep(25)
      if(document.querySelector('#share-link').value!=='')
        throw new Error('invalid share host retained a stale link')
      shareHost.value='proxy.example.com'
      document.querySelector('#reload-share').click()
      await waitForValueContains('#share-link','vless://')
      document.querySelector('#modal-close').click()

      const edit = await waitFor('.account-row button[data-act="edit"]')
      edit.click()
      await waitFor('#account-form')
      const enabledInput=document.querySelector('#account-form input[name="enabled"]')
      const enabledCopy=enabledInput.closest('.editor-policy').lastElementChild
      const enabledTrack=enabledInput.nextElementSibling
      const initiallyEnabled=enabledInput.checked
      enabledCopy.click()
      if(enabledInput.checked!==initiallyEnabled) throw new Error('enable copy toggled the switch')
      enabledTrack.click()
      if(enabledInput.checked===initiallyEnabled) throw new Error('enable track did not toggle')
      enabledTrack.click()
      const monthSwitch=document.querySelector('#account-form input[name="monthlyReset"]')
      if(!monthSwitch.disabled) throw new Error('unlimited account can toggle monthly quota reset')
      const quotaCard=document.querySelector('.quota-card')
      const quotaTestRect=s=>document.querySelector(s).getBoundingClientRect()
      const quotaTestSameRow=(a,b)=>Math.abs(a.top-b.top)<=1&&Math.abs(a.height-b.height)<=1&&a.left<b.left
      const quotaRect=quotaTestRect('.quota-card [name=quota]')
      const expiryRect=quotaTestRect('.quota-card [name=expiry]')
      const resetRect=quotaTestRect('.quota-card .quota-reset-control')
      if(!quotaTestSameRow(quotaRect,expiryRect)||resetRect.top<quotaRect.bottom||!resetRect.height)
        throw new Error('expiry and quota are not aligned above the reset row')
      if(quotaCard.querySelector('.quota-mode').textContent!=='不限流量')
        throw new Error('wrong badge for unlimited quota')
      const quotaTestNetwork=document.querySelector('#network-select'),quotaTestSecurity=document.querySelector('#security-select')
      const quotaTestChange=(el,value)=>{el.value=value;el.dispatchEvent(new Event('change',{bubbles:true}))}
      if(quotaTestSecurity.value!=='tls'||!quotaTestSameRow(quotaTestRect('#network-select'),quotaTestRect('#security-select'))||
         !quotaTestSameRow(quotaTestRect('#security-select'),quotaTestRect('[name=flow]')))
        throw new Error('RAW/TLS must place Flow in the third aligned column')
      quotaTestChange(quotaTestSecurity,'none')
      if(!quotaTestSameRow(quotaTestRect('#network-select'),quotaTestRect('#security-select'))||quotaTestRect('[name=flow]').height)
        throw new Error('RAW/NONE must only render the transport and security columns')
      quotaTestChange(quotaTestSecurity,'tls')
      for(const network of ['xhttp','ws']){
        quotaTestChange(quotaTestNetwork,network)
        if(!quotaTestSameRow(quotaTestRect('#network-select'),quotaTestRect('#security-select'))||
           !quotaTestSameRow(quotaTestRect('[name=host]'),quotaTestRect('[name=path]'))||
           Math.abs(quotaTestRect('[name=host]').left-quotaTestRect('#network-select').left)>1||
           quotaTestRect('[name=host]').top<quotaTestRect('#network-select').bottom||quotaTestRect('[name=flow]').height)
          throw new Error(network+' must render Host and Path directly below two aligned selectors')
      }
      quotaTestChange(quotaTestNetwork,'tcp')
      if(quotaTestSecurity.value!=='tls'||!quotaTestSameRow(quotaTestRect('#security-select'),quotaTestRect('[name=flow]')))
        throw new Error('returning to RAW/TLS did not restore the Flow column')
      const quotaInput=document.querySelector('#account-form input[name="quota"]')
      quotaInput.value='100'
      quotaInput.dispatchEvent(new Event('input'))
      monthSwitch.closest('.editor-policy').lastElementChild.click()
      if(monthSwitch.checked||monthSwitch.disabled) throw new Error('monthly copy toggled switch or positive quota did not enable it')
      monthSwitch.nextElementSibling.click()
      if(!monthSwitch.checked) throw new Error('monthly quota switch track did not toggle')
      if(quotaCard.querySelector('.quota-mode').textContent!=='月度配额'||
         quotaCard.querySelector('.quota-reset-control').textContent.trim()!=='每月 1 日重置配额')
        throw new Error('wrong monthly badge or reset label is not concise')
      quotaInput.value='0'
      quotaInput.dispatchEvent(new Event('input'))
      if(monthSwitch.checked||!monthSwitch.disabled) throw new Error('unlimited did not disable and clear monthly quota reset')
      const advanced = await waitFor('#account-advanced')
      advanced.querySelector('summary').click()
      const proxySwitch=await waitFor('#expert-proxy')
      const proxyCopy=proxySwitch.closest('.editor-policy').querySelector('.editor-policy-copy')
      if(proxySwitch.getAttribute('role')!=='switch') throw new Error('PROXY control is not an accessible switch')
      proxyCopy.click()
      if(proxySwitch.checked) throw new Error('advanced PROXY copy toggled switch')
      proxySwitch.nextElementSibling.click()
      if(!proxySwitch.checked) throw new Error('advanced PROXY switch track did not toggle')
      proxySwitch.nextElementSibling.click()
      if(proxySwitch.checked) throw new Error('advanced PROXY switch did not toggle off')
      if(!advanced.querySelector('summary > svg.advanced-chevron[aria-hidden="true"]'))
        throw new Error('advanced disclosure is missing its decorative chevron')
      for(const [caps,expected] of [
        [{},['通用']],
        [{supportsReality:true},['REALITY','通用']],
        [{supportsTls:true},['TLS','通用']],
        [{supportsXhttp:true},['XHTTP','通用']],
        [{supportsXhttp:true,supportsReality:true},['XHTTP','REALITY','通用']],
        [{supportsXhttp:true,supportsTls:true},['XHTTP','TLS','通用']]
      ]){
        const template=document.createElement('template')
        template.innerHTML=renderExpertV3(caps)
        const titles=[...template.content.querySelectorAll('.expert-section-title')].map(el=>el.textContent.trim())
        if(JSON.stringify(titles)!==JSON.stringify(expected)) throw new Error('advanced section order: '+titles)
      }
      const realityInput={security:'reality',acceptProxyProtocol:false,realityTarget:'example.com:443',
        realityServerNames:['example.com'],realityShortIds:[],realityXver:0,realityMinClientVer:'',
        realityMaxClientVer:'',realityMaxTimeDiff:0,realityShow:false,realityMldsa65Seed:'',realityPrivateKey:''}
      const realityReadback={...realityInput,supportsReality:true,realityPrivateKey:'generated-key',
        realityShortIds:['0123456789abcdef']}
      const creation={creating:true}
      if(!expertConfigMatchesV3(realityInput,realityReadback,creation)||
         expertConfigMatchesV3(realityInput,{...realityReadback,realityShortIds:[]},creation)||
         expertConfigMatchesV3({...realityInput,realityShortIds:['11223344']},realityReadback,creation))
        throw new Error('advanced verification must accept generated Short IDs but reject missing or changed explicit values')
      if(!expertConfigMatchesV3({acceptProxyProtocol:false,tlsAlpn:[],tlsCertificatesJson:'',fallbacksJson:''},
         {acceptProxyProtocol:false,supportsTls:true,supportsFallbacks:true,tlsAlpn:null,tlsCertificatesJson:'[]',fallbacksJson:'[]'}))
        throw new Error('advanced verification rejected equivalent empty TLS settings')
      if(!expertConfigMatchesV3({acceptProxyProtocol:false,xhttpUplinkHttpMethod:' post '},
         {acceptProxyProtocol:false,supportsXhttp:true,xhttpUplinkHttpMethod:'POST'}))
        throw new Error('advanced verification rejected normalized XHTTP method')
      const fallback = await waitFor('.fallback-section')
      const dest = fallback.querySelector('[data-fallback-key="dest"]')?.value || ''
      if (dest !== '80') throw new Error(`fallback dest=${dest}`)
      const sections = [...document.querySelectorAll('.expert-section')]
      const tls = sections.find(s => String(s.querySelector('.expert-section-title')?.textContent || '').trim().startsWith('TLS'))
      if (!tls || tls.nextElementSibling !== fallback) throw new Error('Fallbacks is not directly after TLS')
      const editorScroll = await waitFor('.account-editor-scroll')
      assertContained(editorScroll, fallback, 'Fallbacks section')
      const visibleControls = [...fallback.querySelectorAll('input,select,textarea,button')].filter(node => node.getClientRects().length > 0)
      for (const [i, node] of visibleControls.entries()) {
        assertContained(editorScroll, node, `Fallbacks control ${i + 1}`)
      }
      if (editorScroll.scrollWidth > editorScroll.clientWidth + 2) {
        throw new Error(`account editor scroll width overflow: ${editorScroll.scrollWidth}>${editorScroll.clientWidth}`)
      }
      document.querySelector('#modal-close').click()
      // An edit with a changed quota must persist all configured account fields.
      const currentEdit=document.querySelector('.account-row button[data-act="edit"]')
      currentEdit.click()
      const editForm=await waitFor('#account-form')
      editForm.querySelector('input[name="quota"]').value='1.25'
      await editForm.onsubmit({preventDefault(){},currentTarget:editForm})
      if(Number(state.accounts.find(x=>x.id===1)?.quotaBytes)!==Math.round(1.25*1073741824))
        throw new Error('account edit quota not persisted in authoritative readback')
      if(XportOperation.busy||!document.querySelector('#modal').classList.contains('hidden'))
        throw new Error('account edit did not release progress and close')

      document.querySelector('#nav [data-page="xray"]').click()
      await waitFor('#xray-global-config-panel')
      const globalEditor = await waitForValueContains('#xray-global-config', '"routing"')
      const globalConfig = JSON.parse(globalEditor.value)
      if (!globalConfig.routing || !Array.isArray(globalConfig.outbounds)) throw new Error('global Xray config editor did not load expected sections')

      document.querySelector('#nav [data-page="firewall"]').click()
      await waitFor('#fw-rows button[data-fw-id="firewalld:public:2053/tcp"]')
      // Tabs, filters, search, and return to full rule list.
      for(const tab of ['raw','xray','rules']){
        const control=document.querySelector('#page-firewall [data-fw-tab="'+tab+'"]')
        control.click()
        if(!control.classList.contains('active')||
           document.querySelector('#fw-'+tab+'-view')?.hidden)
          throw new Error('firewall tab did not activate: '+tab)
      }
      for(const filter of ['xray','warn','all']){
        const control=document.querySelector('#page-firewall [data-fw-filter="'+filter+'"]')
        control.click()
        if(!control.classList.contains('active'))
          throw new Error('firewall filter did not activate: '+filter)
      }
      const search=document.querySelector('#fw-search')
      search.value='2053';search.dispatchEvent(new Event('input',{bubbles:true}))
      if(!document.querySelector('#fw-count').textContent.includes('显示 1 /'))
        throw new Error('firewall search failed to isolate selected port')
      search.value='';search.dispatchEvent(new Event('input',{bubbles:true}))
      const fwNoteButton=await waitFor('#fw-rows button[data-fw-id="firewalld:public:2053/tcp"][data-fw-key="note"]')
      fwNoteButton.click()
      const fwInput=await waitFor('.fw-edit-input')
      fwInput.value='浏览器回归备注'
      const fwSave=await waitFor('#fw-rows button[data-fw-act="save"]')
      fwSave.click()
      await waitForTextContains('#fw-rows button[data-fw-id="firewalld:public:2053/tcp"][data-fw-key="note"] span','浏览器回归备注')
      if(document.querySelector('#nav [data-page="firewall"]')?.classList.contains('active')!==true) throw new Error('firewall navigation not active')
      const accountLink=document.querySelector('#fw-rows button.fw-account-link[data-fw-account="1"]')
      if(!accountLink||!accountLink.textContent.includes('Alpha inbound')) throw new Error('Xray account linkage is not visible')
      const accountRow=accountLink.closest('tr')
      if(!accountRow.querySelector('.fw-usage.used')||!accountRow.querySelector('.fw-policy.allow')) throw new Error('account usage or allow badge missing')
      const fwTable=document.querySelector('#page-firewall .fw-table')
      if(!fwTable||fwTable.querySelectorAll('thead th').length!==9)throw new Error('firewall source IP column missing')
      const fwFirstRow=fwTable.querySelector('#fw-rows tr')
      if(fwFirstRow?.querySelectorAll('td').length!==9)throw new Error('firewall rows must have 9 aligned cells')
      const v4row=document.querySelector('#fw-rows button[data-fw-id="firewalld:public:rich:443/udp:deny:ipv4"][data-fw-act="detail"]')?.closest('tr')
      const v6row=document.querySelector('#fw-rows button[data-fw-id="firewalld:public:rich:443/udp:deny:ipv6"][data-fw-act="detail"]')?.closest('tr')
      if(!v4row||!v6row||v4row.querySelector('.fw-ip-cell')?.textContent.trim()!=='0.0.0.0/0'||
         v6row.querySelector('.fw-ip-cell')?.textContent.trim()!=='::/0'||
         v4row.querySelector('.fw-policy.conflict')||v6row.querySelector('.fw-policy.conflict'))
        throw new Error('IPv4/IPv6 identical ports must have distinct visible IPs without conflict')
      const defaultSSH=document.querySelector('#fw-rows button[data-fw-id="firewalld:public:22/tcp"][data-fw-act="detail"]')?.closest('tr')
      if(!defaultSSH||defaultSSH.textContent.includes('SSH · 管理端口'))
        throw new Error('unused default SSH port mislabeled as actual management listener')
      const bothIP=document.querySelector('#fw-rows button[data-fw-id="firewalld:public:443/tcp"][data-fw-act="detail"]')?.closest('tr')?.querySelector('.fw-ip-cell')
      if(!bothIP?.textContent.includes('0.0.0.0/0')||!bothIP?.textContent.includes('::/0'))
        throw new Error('dual-family port missing either wildcard address')
      const monitor=window.XportVersionMonitor
      if(!monitor||monitor.loaded!=='browser-test')throw new Error('loaded-version stamp unavailable')
      if(monitor.decision({version:'browser-next',firewallPending:true},false)!=='pending'||
         monitor.decision({version:'browser-next',firewallPending:false},true)!=='editing'||
         monitor.decision({version:'browser-next',firewallPending:false},false)!=='reload')
        throw new Error('version monitor must defer reload during firewall pending or editing')
      globalThis.__xportServerVersion='browser-next'
      globalThis.__xportPending=true
      await monitor.check(true)
      const warning=await waitFor('#xport-version-banner:not([hidden])')
      if(!warning.textContent.includes('防火墙'))throw new Error('pending operation banner missing')
      globalThis.__xportServerVersion='browser-test'
      globalThis.__xportPending=false
      await monitor.check(true)
      if(!warning.hidden)throw new Error('outdated version notice not cleared')
      const sshRow=document.querySelector('#fw-rows button[data-fw-act="detail"][data-fw-id="firewalld:public:22022/tcp"]')?.closest('tr')
      if(!sshRow?.textContent.includes('sshd')||!sshRow?.querySelector('button.fw-switch[disabled]')) throw new Error('nonstandard SSH process or protected state missing')
      const ftpRow=document.querySelector('#fw-rows button[data-fw-act="detail"][data-fw-id="firewalld:public:39000-40000/tcp"]')?.closest('tr')
      if(!ftpRow?.textContent.includes('39000–40000')||!ftpRow?.textContent.includes('FTP 被动模式')||!ftpRow?.querySelector('button.fw-switch[disabled]')) throw new Error('read-only passive FTP range missing')
      // All port labels use a consistent stacked layout. Ranges must remain
      // on ONE line and protocols must sit beneath them, not wrap unpredictably.
      for(const row of [accountRow,ftpRow,v4row]){
        const cell=row?.querySelector('.fw-port-cell')
        const number=cell?.querySelector('strong')
        const protocol=cell?.querySelector('small')
        if(!number||!protocol||getComputedStyle(cell).flexDirection!=='column'||
           !['TCP','UDP'].includes(protocol.textContent.trim())||
           getComputedStyle(number).whiteSpace!=='nowrap')
          throw new Error('port/protocol must be a predictable two-line stack')
        if(number.getBoundingClientRect().bottom>protocol.getBoundingClientRect().top+1)
          throw new Error('port and protocol overlap instead of stacking')
        if(number.scrollWidth>number.clientWidth+1)
          throw new Error('port range clipped at desktop width: '+number.textContent)
      }
      const longIPv6='2001:0db8:abcd:1234:5678:9abc:def0:1234/64'
      const ipv6Cell=v6row.querySelector('.fw-ip-cell')
      const ipv6Label=ipv6Cell.querySelector('span')
      if(ipv6Label.title!=='::/0')throw new Error('IP cell must expose full address in title')
      const originalIPv6=ipv6Label.textContent
      ipv6Label.textContent=longIPv6
      ipv6Label.title=longIPv6
      const ipv6CSS=getComputedStyle(ipv6Label)
      if(ipv6CSS.whiteSpace!=='nowrap'||ipv6CSS.overflow!=='hidden'||
         ipv6CSS.textOverflow!=='ellipsis'||ipv6Label.scrollWidth<=ipv6Label.clientWidth)
        throw new Error('long IPv6 must be truncated to one visual line')
      if(ipv6Cell.getBoundingClientRect().right>v6row.querySelectorAll('td')[1].getBoundingClientRect().right+1)
        throw new Error('long IPv6 overflows IP column')
      if(ipv6Label.title!==longIPv6)throw new Error('full IPv6 hover address missing')
      ipv6Label.textContent=originalIPv6
      ipv6Label.title=originalIPv6
      ftpRow.querySelector('button[data-fw-act="configure"]').click()
      const rangeEditor=await waitFor('#fw-policy-dialog[open]')
      if(!rangeEditor.querySelector('#fw-policy-port').disabled||!rangeEditor.querySelector('#fw-policy-save').disabled||
         !rangeEditor.querySelector('#fw-policy-title').textContent.includes('39000–40000')) throw new Error('FTP range editor must be read-only')
      rangeEditor.querySelector('button[value="cancel"]').click()
      const dockerRow=document.querySelector('#fw-rows button[data-fw-act="detail"][data-fw-id="firewalld:public:8444/tcp"]')?.closest('tr')
      if(!dockerRow?.textContent.includes('Docker: web-svc')) throw new Error('Docker published port association missing')
      const denyRow=document.querySelector('#fw-rows button[data-fw-act="detail"][data-fw-id="firewalld:public:51820/udp"]')?.closest('tr')
      if(!denyRow?.querySelector('.fw-policy.deny')) throw new Error('deny strategy is not visible')
      const toggle=accountRow.querySelector('button.fw-switch')
      if(!toggle||toggle.getAttribute('aria-checked')!=='true') throw new Error('rule switch is not labelled')
      const beforeCalls=globalThis.__fwMutationCalls||0
      toggle.click()
      if((globalThis.__fwMutationCalls||0)!==beforeCalls) throw new Error('preview toggle unexpectedly mutated firewall')
      accountRow.querySelector('button[data-fw-act="configure"]').click()
      const policyDialog=await waitFor('#fw-policy-dialog[open]')
      if(policyDialog.querySelector('#fw-policy-port').value!=='2053'||!policyDialog.querySelector('#fw-policy-save').disabled)
        throw new Error('policy editor preview must not allow real writes')
      policyDialog.querySelector('button[value="cancel"]').click()
            const detailButton=document.querySelector('#fw-rows button[data-fw-act="detail"][data-fw-id="firewalld:public:2053/tcp"]')
      if(!detailButton) throw new Error('firewall detail action missing')
      detailButton.click()
      const detail=await waitFor('#fw-detail-dialog[open]')
      if(detail.querySelectorAll('.fw-detail-section').length!==4) throw new Error('firewall detail groups missing')
      if(detail.getBoundingClientRect().width < 440 && innerWidth > 700) throw new Error('firewall detail dialog is too narrow')
      if(!detail.querySelector('.fw-detail-summary')?.textContent.includes('X-port')) throw new Error('detail summary missing')
      if(!detail.textContent.includes('xray')||!detail.textContent.includes('1242'))throw new Error('process/PID details missing')
      detail.querySelector('button[value="cancel"]').click()

      // Shared progress is truly centered, modal and non-dismissible.
      // A deferred Xray toggle exercises the real API write path.
      const progress=document.querySelector('#operation-progress')
      if(!progress||!window.XportOperation)throw new Error('shared operation progress missing')
      document.querySelector('#nav [data-page="accounts"]').click()
      const accountToggle=await waitFor('.account-row .account-toggle')
      globalThis.__accountToggleHold=true
      const accountPromise=toggleAccountV3(1,false,accountToggle)
      await waitFor('#operation-progress[open]')
      if(!progress.querySelector('#operation-progress-title').textContent.includes('停用账号'))
        throw new Error('account toggle missing operation-specific title')
      const bounds=progress.getBoundingClientRect()
      if(Math.abs((bounds.top+bounds.bottom)/2-innerHeight/2)>Math.max(28,innerHeight*.08)||
         Math.abs((bounds.left+bounds.right)/2-innerWidth/2)>Math.max(28,innerWidth*.08))
        throw new Error('operation progress must be centered in viewport')
      if(getComputedStyle(progress).position!=='fixed' || !progress.open)
        throw new Error('operation progress must be modal')
      const canceled=new Event('cancel',{cancelable:true})
      progress.dispatchEvent(canceled)
      if(!canceled.defaultPrevented||!progress.open)throw new Error('progress dialog must block Escape dismissal')
      const oldWrites=globalThis.__accountToggleCalls
      await XportOperation.run({
        title:'不应执行',perform:async()=>{globalThis.__accountToggleCalls++}
      }).then(()=>{throw new Error('parallel operation unexpectedly succeeded')},
        err=>{if(!/正在执行/.test(err.message))throw err})
      if(globalThis.__accountToggleCalls!==oldWrites)
        throw new Error('duplicate account write was not blocked')
      globalThis.__accountReleaseWrite()
      await accountPromise
      globalThis.__accountToggleHold=false
      if(progress.open||XportOperation.busy)
        throw new Error('progress did not close after refreshed account list')
      // Traffic reset must confirm the account's actual zeroed counters.
      accountToggle.disabled=false
      globalThis.__mockAccount.quotaBytes=10000
      globalThis.__mockAccount.upBytes=800
      globalThis.__mockAccount.downBytes=700
      await loadAccounts()
      globalThis.__fwConfirmResult=true
      const resetBefore=globalThis.__mockAccountResetCalls
      await resetTrafficV3(1)
      globalThis.__fwConfirmResult=false
      if(globalThis.__mockAccountResetCalls!==resetBefore+1||
         state.accounts.find(x=>x.id===1)?.upBytes!==0||
         state.accounts.find(x=>x.id===1)?.downBytes!==0)
        throw new Error('account traffic reset did not confirm zero counters from the server')
      // Ordinary validation and success notices share the centered visual style,
      // but never trap focus or block the page.
      const notice=document.querySelector('#toast')
      toast('端口必须是 1–65535',true)
      if(notice.classList.contains('hidden')||notice.getAttribute('role')!=='alert')
        throw new Error('validation error notice is not accessible')
      const noticeRect=notice.getBoundingClientRect()
      if(Math.abs((noticeRect.top+noticeRect.bottom)/2-innerHeight/2)>Math.max(25,innerHeight*.06) ||
         Math.abs((noticeRect.left+noticeRect.right)/2-innerWidth/2)>Math.max(25,innerWidth*.06))
        throw new Error('validation notice is not centered')
      if(getComputedStyle(notice).pointerEvents!=='none' || parseFloat(getComputedStyle(notice).fontSize)<13)
        throw new Error('notice must be legible and nonblocking')
      const oldNoticeTheme=document.documentElement.dataset.theme
      document.documentElement.dataset.theme='light'
      const lightNotice=getComputedStyle(notice)
      if(lightNotice.color!=='rgb(146, 45, 64)')
        throw new Error('light warning notice has insufficient theme contrast: '+lightNotice.color)
      document.documentElement.dataset.theme=oldNoticeTheme
      toast('账号已创建')
      if(notice.getAttribute('role')!=='status'||notice.classList.contains('bad'))
        throw new Error('success notice state was not reset')
      notice.classList.add('hidden')
      // Input prompts use the same centered confirmation surface.
      globalThis.__fwConfirmResult=true
      const entered=await XportOperation.input({
        title:'批量导出账号',detail:'输入域名',
        defaultValue:'example.com',confirmText:'开始导出'
      })
      globalThis.__fwConfirmResult=false
      if(entered!=='example.com'||document.querySelector('.operation-confirm-input'))
        throw new Error('centered input did not return its value or clean up')
      // Account modals must be centered and usable, not small/top-edge sheets.
      await openAccountModalV3(state.accounts.find(a=>a.id===1))
      const accountModal=document.querySelector('#modal .modal-card')
      if(!accountModal||!document.querySelector('#account-form'))
        throw new Error('account form modal missing')
      const accountRect=accountModal.getBoundingClientRect()
      if(Math.abs((accountRect.top+accountRect.bottom)/2-innerHeight/2)>Math.max(32,innerHeight*.08)||
         accountRect.width<600||accountRect.right>innerWidth)
        throw new Error('desktop account editor must be centered and spacious')
      document.querySelector('#modal-close').click()
      // Regression: editing a saved TLS account to REALITY must repaint the
      // already-open expert editor and submit advanced SNI/target with the
      // first account write, not silently reuse old TLS-only fields.
      await openAccountModalV3(state.accounts.find(a=>a.id===1))
      const realityForm=await waitFor('#account-form')
      const realityAdvanced=realityForm.querySelector('#account-advanced')
      realityAdvanced.open=true
      await waitFor('#expert-tls-alpn')
      const selectedSecurity=realityForm.querySelector('#security-select')
      selectedSecurity.value='reality'
      selectedSecurity.dispatchEvent(new Event('change',{bubbles:true}))
      if(!realityAdvanced.open)throw new Error('security switch unexpectedly collapsed advanced editor')
      await waitFor('#expert-reality-target').catch(err=>{
        const content=document.querySelector('#expert-content')
        throw new Error('REALITY repaint: '+JSON.stringify({
          selected:document.querySelector('#security-select')?.value,
          network:document.querySelector('#network-select')?.value,
          detailsOpen:realityAdvanced.open,
          loaded:realityAdvanced.dataset.loaded,
          epoch:realityAdvanced._expertEpoch,
          tune:realityAdvanced.dataset.tuneDebug,
          resetStep:realityAdvanced.dataset.resetStep,
          lastError:globalThis.__lastBrowserError,
          preview:content?.textContent.slice(0,440),
          html:content?.innerHTML.slice(0,700)
        })+'; '+err.message)
      })
      if(!document.querySelector('#expert-reality-private')||
         !document.querySelector('#expert-reality-public')||
         document.querySelector('#expert-tls-alpn'))
        throw new Error('REALITY controls did not replace stale TLS controls')
      const expertSaveButton=document.querySelector('#save-expert')
      if(expertSaveButton&&!expertSaveButton.disabled)
        throw new Error('expert save must not write to persisted TLS while base mode is unsaved')
      const targetInput=document.querySelector('#expert-reality-target')
      const namesInput=document.querySelector('#expert-reality-names')
      const realityPreset=document.querySelector('#expert-reality-template')
      if(!realityPreset||realityPreset.value!=='')
        throw new Error('REALITY template must default to Custom for empty or unmatched targets')
      realityPreset.value='microsoft'
      realityPreset.dispatchEvent(new Event('change',{bubbles:true}))
      if(targetInput.value!=='www.microsoft.com:443'||namesInput.value!=='www.microsoft.com')
        throw new Error('REALITY template did not update Target and Server Names together')
      namesInput.value='custom.example.net'
      namesInput.dispatchEvent(new Event('input',{bubbles:true}))
      if(realityPreset.value!=='')
        throw new Error('REALITY custom SNI still displays a mismatched preset')
      selectedSecurity.value='none'
      selectedSecurity.dispatchEvent(new Event('change',{bubbles:true}))
      await waitFor('#expert-content .expert-body')
      selectedSecurity.value='reality'
      selectedSecurity.dispatchEvent(new Event('change',{bubbles:true}))
      await waitFor('#expert-reality-target')
      const returnedPreset=await waitFor('#expert-reality-template')
      if(document.querySelector('#expert-reality-names').value!=='custom.example.net'||
         returnedPreset.value!=='')
        throw new Error('custom SNI and Custom selector were not restored together')
      returnedPreset.value='microsoft'
      returnedPreset.dispatchEvent(new Event('change',{bubbles:true}))
      if(document.querySelector('#expert-reality-names').value!=='www.microsoft.com')
        throw new Error('template did not restore the selected SNI after manual input')
      const shortInput=document.querySelector('#expert-reality-shortids')
      shortInput.value='01020304'
      shortInput.dispatchEvent(new Event('input',{bubbles:true}))
      selectedSecurity.value='none'
      selectedSecurity.dispatchEvent(new Event('change',{bubbles:true}))
      await waitFor('#expert-content .expert-body')
      selectedSecurity.value='reality'
      selectedSecurity.dispatchEvent(new Event('change',{bubbles:true}))
      await waitFor('#expert-reality-target')
      if(document.querySelector('#expert-reality-target').value!=='www.microsoft.com:443' ||
         document.querySelector('#expert-reality-names').value!=='www.microsoft.com')
        throw new Error('advanced draft values were lost when switching back to REALITY')
      if(document.querySelector('#expert-reality-template')?.value!=='microsoft')
        throw new Error('REALITY template selector lost selection after switching security modes')
      const realityBefore=globalThis.__mockExpertWrites
      await realityForm.onsubmit({preventDefault(){},currentTarget:realityForm})
      if(globalThis.__mockLastAccountEdit?.security!=='reality' ||
         globalThis.__mockLastAccountEdit?.serverName!=='www.microsoft.com' ||
         globalThis.__mockLastAccountEdit?.dest!=='www.microsoft.com:443' ||
         globalThis.__mockLastAccountEdit?.shortId!=='01020304' ||
         globalThis.__mockExpertWrites!==realityBefore+1)
        throw new Error('REALITY edit failed to apply active expert fields with base account save')
      await openAccountModalV3(state.accounts.find(a=>a.id===1))
      const savedAdvanced=document.querySelector('#account-advanced')
      savedAdvanced.open=true
      await waitFor('#expert-reality-target')
      if(document.querySelector('#expert-reality-target').value!=='www.microsoft.com:443')
        throw new Error('reopened account lost saved REALITY advanced fields')
      document.querySelector('#modal-close').click()
      // Exact reported case: a persisted XHTTP + NONE account switches back
      // to REALITY while the advanced editor remains expanded.
      Object.assign(globalThis.__mockAccount,{network:'xhttp',security:'none',serverName:'',
        privateKey:'',shortId:'',dest:''})
      Object.assign(globalThis.__mockExpert,{method:'xhttp',security:'none',
        supportsReality:false,supportsTls:false,supportsXhttp:true,
        supportsFallbacks:false,supportsHttpHeader:false,xhttpMode:'packet-up',xhttpXPaddingBytes:'200-800'})
      await openAccountModalV3(state.accounts.find(a=>a.id===1))
      const xhttpForm=await waitFor('#account-form')
      const xhttpAdvanced=xhttpForm.querySelector('#account-advanced')
      xhttpAdvanced.open=true
      await waitFor('#expert-xhttp-mode')
      if(document.querySelector('#expert-reality-target'))
        throw new Error('inactive REALITY was shown for persisted XHTTP + NONE')
      const xhttpSecurity=xhttpForm.querySelector('#security-select')
      xhttpSecurity.value='reality'
      xhttpSecurity.dispatchEvent(new Event('change',{bubbles:true}))
      await waitFor('#expert-reality-target')
      if(!document.querySelector('#expert-xhttp-mode')||
         !document.querySelector('#expert-reality-private')||
         document.querySelector('#expert-tls-alpn'))
        throw new Error('XHTTP + REALITY must show transport and security advanced sections together')
      if(document.querySelector('#expert-xhttp-mode').value!=='packet-up'||
         document.querySelector('#expert-xhttp-padding').value!=='200-800')
        throw new Error('changing only security must not reset saved XHTTP transport options')
      const xhttpTarget=document.querySelector('#expert-reality-target')
      const xhttpNames=document.querySelector('#expert-reality-names')
      xhttpTarget.value='www.example.com:443'
      xhttpTarget.dispatchEvent(new Event('input',{bubbles:true}))
      xhttpNames.value='www.example.com'
      xhttpNames.dispatchEvent(new Event('input',{bubbles:true}))
      const xhttpWrites=globalThis.__mockExpertWrites
      await xhttpForm.onsubmit({preventDefault(){},currentTarget:xhttpForm})
      if(globalThis.__mockLastAccountEdit?.network!=='xhttp' ||
         globalThis.__mockLastAccountEdit?.security!=='reality' ||
         globalThis.__mockLastAccountEdit?.serverName!=='www.example.com' ||
         globalThis.__mockLastAccountEdit?.dest!=='www.example.com:443' ||
         globalThis.__mockExpertWrites!==xhttpWrites+1||
         globalThis.__mockExpert.xhttpMode!=='packet-up'||globalThis.__mockExpert.xhttpXPaddingBytes!=='200-800')
        throw new Error('persisted XHTTP to REALITY edit did not save both modes')
      await openAccountModalV3(state.accounts.find(a=>a.id===1))
      const checkXhttpAdvanced=document.querySelector('#account-advanced')
      checkXhttpAdvanced.open=true
      await waitFor('#expert-reality-target')
      if(!document.querySelector('#expert-xhttp-mode'))
        throw new Error('reopened XHTTP+REALITY account lost XHTTP section')
      document.querySelector('#modal-close').click()
      // Presets must preserve existing REALITY key pairs and multiple Short IDs.
      const stableKeys={
        privateKey:'ci-only-retained-private-key',
        publicKey:'ci-only-retained-public-key',
        shortIds:['a1b2c3d4','e5f6a7b8']
      }
      Object.assign(globalThis.__mockExpert,{
        realityPrivateKey:stableKeys.privateKey,realityPublicKey:stableKeys.publicKey,
        realityShortIds:stableKeys.shortIds
      })
      Object.assign(globalThis.__mockAccount,{
        privateKey:stableKeys.privateKey,shortId:stableKeys.shortIds[0]
      })
      await openAccountModalV3(state.accounts.find(a=>a.id===1))
      const retainedForm=await waitFor('#account-form')
      retainedForm.querySelector('#account-advanced').open=true
      await waitFor('#expert-reality-template')
      const retainedPreset=document.querySelector('#expert-reality-template')
      if(retainedPreset.value!=='')
        throw new Error('custom REALITY target matched an unrelated preset')
      retainedPreset.value='apple'
      retainedPreset.dispatchEvent(new Event('change',{bubbles:true}))
      if(document.querySelector('#expert-reality-private').value!==stableKeys.privateKey||
         document.querySelector('#expert-reality-public').value!==stableKeys.publicKey||
         document.querySelector('#expert-reality-shortids').value!==stableKeys.shortIds.join(', '))
        throw new Error('applying Target/SNI preset unexpectedly changed credentials')
      const retainedWrites=globalThis.__mockExpertWrites
      await retainedForm.onsubmit({preventDefault(){},currentTarget:retainedForm})
      if(globalThis.__mockLastAccountEdit?.privateKey!==stableKeys.privateKey||
         globalThis.__mockLastAccountEdit?.shortId!==stableKeys.shortIds[0]||
         globalThis.__mockExpertWrites!==retainedWrites+1||
         globalThis.__mockExpert.realityPrivateKey!==stableKeys.privateKey||
         globalThis.__mockExpert.realityPublicKey!==stableKeys.publicKey||
         JSON.stringify(globalThis.__mockExpert.realityShortIds)!==JSON.stringify(stableKeys.shortIds))
        throw new Error('REALITY preset save rotated keys or discarded additional Short IDs')
      await openAccountModalV3(state.accounts.find(a=>a.id===1))
      document.querySelector('#account-advanced').open=true
      await waitFor('#expert-reality-template')
      if(document.querySelector('#expert-reality-template').value!=='apple'||
         document.querySelector('#expert-reality-target').value!=='www.apple.com:443'||
         document.querySelector('#expert-reality-names').value!=='www.apple.com'||
         document.querySelector('#expert-reality-private').value!==stableKeys.privateKey)
        throw new Error('saved REALITY preset or original Private Key was not restored')
      document.querySelector('#modal-close').click()
      // Comprehensive protocol/editor matrix: each protocol change replaces
      // advanced settings immediately, without stacking stale toggle handlers.
      await openAccountModalV3(null)
      const matrixForm=await waitFor('#account-form')
      const matrixProtocol=matrixForm.querySelector('#protocol-select')
      const matrixAdvanced=matrixForm.querySelector('#account-advanced')
      matrixAdvanced.open=true
      await waitFor('#expert-reality-target')
      for(const matrixName of ['trojan','vmess','shadowsocks','socks','http','vless']){
        matrixProtocol.value=matrixName
        matrixProtocol.dispatchEvent(new Event('change',{bubbles:true}))
        if(matrixAdvanced._expertData?.protocol!==matrixName)
          throw new Error('advanced editor retained stale protocol on switch to '+matrixName)
        if(matrixName==='vless'&&!document.querySelector('#expert-reality-target'))
          throw new Error('switching back to VLESS did not restore REALITY fields')
        if(matrixName==='vmess'&&document.querySelector('#expert-reality-target'))
          throw new Error('VMess was presented with REALITY settings')
        if(matrixName==='shadowsocks'){
          const selected=matrixForm.elements.namedItem('method')
          const serverKey=matrixForm.elements.namedItem('serverPassword')
          const clientKey=matrixForm.elements.namedItem('password')
          if(selected.value!=='2022-blake3-aes-256-gcm'||Array.from(selected.options).some(x=>x.value==='2022-blake3-chacha20-poly1305'))
            throw new Error('Shadowsocks default or supported new account methods are wrong')
          if(!serverKey||!clientKey||serverKey.value||clientKey.value)
            throw new Error('New Shadowsocks account does not offer generated keys')
          serverKey.value='old server fixture'
          clientKey.value='old client fixture'
          selected.value='2022-blake3-aes-128-gcm'
          selected.dispatchEvent(new Event('change',{bubbles:true}))
          if(serverKey.value||clientKey.value)
            throw new Error('Changing the Shadowsocks method reuses incompatible keys')
        }
      }
      const matrixNetwork=matrixForm.querySelector('#network-select')
      const matrixSecurity=matrixForm.querySelector('#security-select')
      if(matrixNetwork.value!=='tcp'||matrixSecurity.value!=='reality')
        throw new Error('protocol switch to VLESS did not reset network/security correctly')
      const setAdvancedDraft=(id,value)=>{
        const input=document.querySelector(id)
        if(input.type==='checkbox')input.checked=value
        else input.value=value
        input.dispatchEvent(new Event('change',{bubbles:true}))
      }
      setAdvancedDraft('#expert-reality-target','www.example.com:443')
      setAdvancedDraft('#expert-reality-names','www.example.com')
      setAdvancedDraft('#expert-reality-shortids','11223344')
      setAdvancedDraft('#expert-proxy',true)
      const assertRealityDraft=()=>{
        if(document.querySelector('#expert-reality-target').value!=='www.example.com:443'||
           document.querySelector('#expert-reality-shortids').value!=='11223344'||
           !document.querySelector('#expert-proxy').checked)
          throw new Error('new-account REALITY/Common draft was lost')
      }
      matrixAdvanced.open=false
      await new Promise(resolve=>setTimeout(resolve,20))
      matrixAdvanced.open=true
      await new Promise(resolve=>setTimeout(resolve,20))
      assertRealityDraft()
      matrixNetwork.value='ws'
      matrixNetwork.dispatchEvent(new Event('change',{bubbles:true}))
      if(matrixSecurity.value!=='tls'||document.querySelector('#expert-reality-target')||
         !document.querySelector('#expert-tls-alpn')||
         matrixForm.querySelector('select[name="flow"]:not(:disabled)'))
        throw new Error('RAW REALITY to WebSocket failed to enforce TLS and disable Vision')
      matrixNetwork.value='xhttp'
      matrixNetwork.dispatchEvent(new Event('change',{bubbles:true}))
      if(matrixSecurity.value!=='reality'||!document.querySelector('#expert-xhttp-mode')||
         !document.querySelector('#expert-reality-target'))
        throw new Error('WebSocket to XHTTP did not restore supported REALITY settings')
      assertRealityDraft()
      matrixNetwork.value='grpc'
      matrixNetwork.dispatchEvent(new Event('change',{bubbles:true}))
      if(document.querySelector('#expert-xhttp-mode')||!document.querySelector('#expert-reality-target'))
        throw new Error('gRPC REALITY retains stale XHTTP advanced fields')
      matrixNetwork.value='httpupgrade'
      matrixNetwork.dispatchEvent(new Event('change',{bubbles:true}))
      if(matrixSecurity.value!=='tls'||document.querySelector('#expert-reality-target'))
        throw new Error('HTTPUpgrade incorrectly permits REALITY')
      document.querySelector('#modal-close').click()

      // Structured Fallbacks are editable without directly editing the JSON
      // textarea. Their add/edit/remove actions must reach bottom Save.
      Object.assign(globalThis.__mockAccount,{network:'tcp',security:'tls',
        serverName:'www.example.com',dest:'',privateKey:'',shortId:''})
      Object.assign(globalThis.__mockExpert,{method:'raw',security:'tls',
        supportsFallbacks:true,supportsHttpHeader:true,supportsReality:false,
        supportsTls:true,supportsXhttp:false,fallbacksJson:'[]'})
      await openAccountModalV3(state.accounts.find(a=>a.id===1))
      const fallbackForm=await waitFor('#account-form')
      const fallbackAdvanced=fallbackForm.querySelector('#account-advanced')
      fallbackAdvanced.open=true
      const addFallback=await waitFor('.fallback-add')
      if(fallbackAdvanced._expertData!==null)
        throw new Error('opening advanced without edits incorrectly schedules expert PUT')
      addFallback.click()
      const fallbackDest=await waitFor('.fallback-rule [data-fallback-key="dest"]')
      if(fallbackForm.checkValidity())
        throw new Error('incomplete added fallback must fail required-field validation')
      fallbackDest.value='8080'
      fallbackDest.dispatchEvent(new Event('input',{bubbles:true}))
      if(!fallbackAdvanced._expertData)
        throw new Error('structured fallback changes did not mark expert config dirty')
      const fallbackBefore=globalThis.__mockExpertWrites
      await fallbackForm.onsubmit({preventDefault(){},currentTarget:fallbackForm})
      if(globalThis.__mockExpertWrites!==fallbackBefore+1||
         JSON.parse(globalThis.__mockExpert.fallbacksJson)[0]?.dest!==8080)
        throw new Error('structured fallback was not saved with account')
      await openAccountModalV3(state.accounts.find(a=>a.id===1))
      const fallbackRemoveForm=await waitFor('#account-form')
      const fallbackRemoveAdvanced=fallbackRemoveForm.querySelector('#account-advanced')
      fallbackRemoveAdvanced.open=true
      const removeFallback=await waitFor('.fallback-remove')
      removeFallback.click()
      if(!fallbackRemoveAdvanced._expertData)
        throw new Error('fallback delete did not mark expert config dirty')
      const removeBefore=globalThis.__mockExpertWrites
      await fallbackRemoveForm.onsubmit({preventDefault(){},currentTarget:fallbackRemoveForm})
      if(globalThis.__mockExpertWrites!==removeBefore+1||
         JSON.parse(globalThis.__mockExpert.fallbacksJson).length!==0)
        throw new Error('structured fallback deletion was not saved')

      // A failed advanced GET should be retryable; an older in-flight GET
      // must never repaint after a security-mode change.
      globalThis.__mockFailNextExpertRead=true
      await openAccountModalV3(state.accounts.find(a=>a.id===1))
      const retryAdvanced=document.querySelector('#account-advanced')
      retryAdvanced.open=true
      await waitFor('#expert-content .error')
      if(retryAdvanced.dataset.loaded==='1')
        throw new Error('failed advanced read remained permanently cached')
      retryAdvanced.open=false
      retryAdvanced.open=true
      await waitFor('#expert-tls-alpn')
      document.querySelector('#modal-close').click()
      globalThis.__mockHoldNextExpertRead=true
      await openAccountModalV3(state.accounts.find(a=>a.id===1))
      const raceForm=await waitFor('#account-form')
      const raceAdvanced=raceForm.querySelector('#account-advanced')
      raceAdvanced.open=true
      for(let i=0;i<60&&!globalThis.__releaseHeldExpertRead;i++)await sleep(15)
      if(!globalThis.__releaseHeldExpertRead)
        throw new Error('browser did not hold the first expert read')
      const raceSecurity=raceForm.querySelector('#security-select')
      raceSecurity.value='reality'
      raceSecurity.dispatchEvent(new Event('change',{bubbles:true}))
      await waitFor('#expert-reality-target')
      globalThis.__releaseHeldExpertRead()
      globalThis.__releaseHeldExpertRead=null
      await sleep(75)
      if(!document.querySelector('#expert-reality-target')||
         document.querySelector('#expert-tls-alpn'))
        throw new Error('stale expert response overwrote current REALITY selection')
      document.querySelector('#modal-close').click()

      globalThis.__mockHoldNextExpertRead=true
      await openAccountModalV3(state.accounts.find(a=>a.id===1))
      const abandonedAdvanced=document.querySelector('#account-advanced')
      abandonedAdvanced.open=true
      for(let i=0;i<60&&!globalThis.__releaseHeldExpertRead;i++)await sleep(15)
      if(!globalThis.__releaseHeldExpertRead)
        throw new Error('abandoned-load test could not hold request')
      abandonedAdvanced.open=false
      globalThis.__releaseHeldExpertRead()
      globalThis.__releaseHeldExpertRead=null
      await sleep(75)
      if(abandonedAdvanced.dataset.loaded==='1')
        throw new Error('closed advanced panel still cached an unrendered GET')
      abandonedAdvanced.open=true
      await waitFor('#expert-tls-alpn')
      document.querySelector('#modal-close').click()
      // Exercise the actual firewall add flow with a held write response.
      document.querySelector('#nav [data-page="firewall"]').click()
      globalThis.__fwConfirmResult=true
      globalThis.__fwWriteHold=true
      const priorRules=globalThis.__fwMutationCalls||0
      document.querySelector('#fw-add').click()
      const firewallAdd=await waitFor('#fw-add-dialog[open]')
      const focusedPort=firewallAdd.querySelector('#fw-add-port')
      if(document.activeElement!==focusedPort||getComputedStyle(focusedPort).outlineStyle!=='none'||
         getComputedStyle(focusedPort).boxShadow==='none')
        throw new Error('firewall port focus must use the panel ring')
      firewallAdd.querySelector('#fw-add-close').click()
      if(firewallAdd.open||(globalThis.__fwMutationCalls||0)!==priorRules)
        throw new Error('close button must dismiss without a firewall write')
      document.querySelector('#fw-add').click()
      await waitFor('#fw-add-dialog[open]')
      firewallAdd.querySelector('#fw-add-port').value='53341'
      firewallAdd.querySelector('#fw-add-policy').value='allow'
      firewallAdd.querySelector('#fw-confirm-add').click()
      await waitFor('#operation-progress[open]')
      if(!progress.querySelector('#operation-progress-title').textContent.includes('添加防火墙规则')||
         (globalThis.__fwMutationCalls||0)!==priorRules+1)
        throw new Error('firewall add must display modal progress once')
      if(!globalThis.__fwReleaseWrite)throw new Error('held firewall write did not start')
      globalThis.__fwReleaseWrite()
      globalThis.__fwWriteHold=false
      await sleep(75)
      if(progress.open||XportOperation.busy)
        throw new Error('firewall add progress did not close after status refresh')
      globalThis.__fwConfirmResult=false

      const fwAccount=document.querySelector('#fw-rows [data-fw-account="1"]')?.closest('.fw-account-cell')
      if(fwAccount?.querySelector('small')?.textContent!=='Xray · VLESS')
        throw new Error('firewall linked account should render the Xray prefix only once')
      const sourceChips=[...document.querySelectorAll('#fw-rows .fw-source')]
      if(sourceChips.length===0||!sourceChips.every(c=>['外部','X-port'].includes(c.textContent)&&c.title.includes('firewalld')))
        throw new Error('firewall source chips should keep verbose backend details only in the title')
      for(const badge of document.querySelectorAll('#fw-rows .fw-source, #fw-rows .fw-policy')){
        const range=document.createRange()
        range.selectNodeContents(badge)
        if(badge.scrollWidth>badge.clientWidth+1||
           badge.getBoundingClientRect().right>badge.closest('td').getBoundingClientRect().right+1||
           range.getClientRects().length!==1)
          throw new Error('firewall badge must fit on one line: '+badge.textContent)
      }
      const sampleTime=Date.UTC(2026,10,24,13,30)
      if(formatBootTime(0)!=='—'||formatBootTime(sampleTime)!==formatPanelTime(sampleTime)||
         formatXrayVersion('26.10.31')!=='v26.10.31'||formatXrayVersion('v26.10.31')!=='v26.10.31')
        throw new Error('Xray display versions and overview time must share the panel format')
      const oldTheme=document.documentElement.dataset.theme
      document.documentElement.dataset.theme='light'
      const chip=document.querySelector('#fw-rows .fw-source')
      const noteButton=document.querySelector('#fw-rows .fw-remark')
      for(const node of [chip,noteButton]){
        if(!node) throw new Error('firewall metadata element missing')
        const computed=getComputedStyle(node)
        if(parseFloat(computed.fontSize)<12) throw new Error('firewall metadata too small')
        const values=computed.color.match(/[0-9]+/g)?.slice(0,3).map(Number)||[]
        if(values.length!==3 || values.reduce((a,b)=>a+b,0)/3>135) throw new Error('light-theme metadata too pale: '+computed.color)
      }
      if(parseFloat(getComputedStyle(document.querySelector('#nav button')).fontSize)<13 && innerWidth>1050) throw new Error('sidebar text too small')
      if(parseFloat(getComputedStyle(document.querySelector('#login-form label')).fontSize)<12) throw new Error('login label too small')
      document.documentElement.dataset.theme=oldTheme||'dark'

      globalThis.__fwReadOnly=true
      document.querySelector('#fw-refresh').click()
      const diagnostic=await waitFor('#fw-diagnostic:not([hidden])')
      if(!diagnostic.textContent.includes('独立 INPUT')) throw new Error('read-only reason not visible near backend')
      if(!document.querySelector('#fw-add').disabled) throw new Error('read-only guard failed')
      globalThis.__fwReadOnly=false
      document.querySelector('#fw-refresh').click()
      await waitFor('#fw-diagnostic[hidden]')
      if(document.querySelector('#fw-add').disabled) throw new Error('write access did not recover')
      const beforeDeny=globalThis.__fwMutationCalls||0
      const beforeControl=globalThis.__fwControlCalls||0
      const beforeConfirm=globalThis.__fwConfirmCalls||0
      document.querySelector('#fw-add').click()
      const create=await waitFor('#fw-add-dialog[open]')
      create.querySelector('#fw-add-port').value='18666'
      create.querySelector('#fw-add-policy').value='deny'
      create.querySelector('#fw-confirm-add').click()
      await sleep(160)
      if(globalThis.__fwConfirmCalls<=beforeConfirm)
        throw new Error('deny option did not require confirmation: closed='+!create.open+' value='+create.returnValue+' policy='+create.querySelector('#fw-add-policy').value+' writable='+!document.querySelector('#fw-add').disabled)
      if((globalThis.__fwControlCalls||0)!==beforeControl) throw new Error('declined deny confirmation sent an API write')
      if((globalThis.__fwMutationCalls||0)!==beforeDeny) throw new Error('deny option unexpectedly sent an allow mutation')
      globalThis.__fwConfirmResult=true
      document.querySelector('#fw-add').click()
      const confirmed=await waitFor('#fw-add-dialog[open]')
      confirmed.querySelector('#fw-add-port').value='18667'
      confirmed.querySelector('#fw-add-policy').value='deny'
      confirmed.querySelector('#fw-confirm-add').click()
      await sleep(160)
      if((globalThis.__fwControlCalls||0)!==beforeControl+1 ||
         globalThis.__fwLastControl?.action!=='add-drop' ||
         globalThis.__fwLastControl?.port!==18667 ||
         globalThis.__fwLastControl?.protocol!=='tcp')
        throw new Error('confirmed deny did not call dedicated DROP policy endpoint')
      if((globalThis.__fwMutationCalls||0)!==beforeDeny) throw new Error('DROP fell back to legacy allow endpoint')
      globalThis.__fwConfirmResult=false
      const activeLink=await waitFor('#fw-rows button.fw-account-link[data-fw-account="1"]')
      activeLink.click()
      const accountEditor=await waitFor('#account-form')
      if(document.querySelector('#nav [data-page="accounts"]')?.classList.contains('active')!==true)
        throw new Error('account link did not switch navigation')
      if(accountEditor.querySelector('input[name="name"]')?.value!=='alpha')
        throw new Error('account link did not open the exact account editor')
      document.querySelector('#modal-close').click()

      document.querySelector('#nav [data-page="firewall"]').click()
      await waitFor('#fw-rows button[data-fw-act="configure"][data-fw-id="firewalld:public:443/tcp"]')
      const editExternal=async (newPort,approve) => {
        document.querySelector('#fw-rows button[data-fw-act="configure"][data-fw-id="firewalld:public:443/tcp"]').click()
        const dialog=await waitFor('#fw-policy-dialog[open]')
        const save=dialog.querySelector('#fw-policy-save')
        if(!save.disabled)throw new Error('external edit allowed without acknowledgment')
        dialog.querySelector('#fw-policy-port').value=String(newPort)
        const ack=dialog.querySelector('#fw-external-confirm')
        if(dialog.querySelector('#fw-external-confirm-label').hidden)throw new Error('external edit consent is hidden')
        ack.checked=true
        ack.dispatchEvent(new Event('change',{bubbles:true}))
        if(save.disabled)throw new Error('safe external edit cannot be submitted after consent')
        globalThis.__fwConfirmResult=approve
        save.click()
        await sleep(180)
      }
      const beforeEdit=globalThis.__fwEditCalls||0
      await editExternal(444,false)
      if((globalThis.__fwEditCalls||0)!==beforeEdit)throw new Error('declined external edit mutated firewall')
      await editExternal(445,true)
      if((globalThis.__fwEditCalls||0)!==beforeEdit+1 ||
         globalThis.__fwLastEdit?.newPort!==445 ||
         globalThis.__fwLastEdit?.newProtocol!=='tcp' ||
         globalThis.__fwLastEdit?.externalAcknowledged!==true ||
         globalThis.__fwLastEdit?.revision!=='111122223333444455556666')
        throw new Error('confirmed external edit did not include revision and explicit consent')
      if((globalThis.__fwMutationCalls||0)!==beforeDeny)throw new Error('external edit fell back to legacy allow path')
      // Native recovery confirmation must be offered after the
      // non-dismissible operation progress overlay is released.
      globalThis.__fwControlPending=true
      globalThis.__fwConfirmResult=true
      const activeToggle=document.querySelector('#fw-rows button.fw-switch[data-fw-id="firewalld:public:2053/tcp"]')
      if(!activeToggle)throw new Error('test rule toggle missing')
      activeToggle.click()
      await sleep(120)
      if(globalThis.__pendingConfirmSeenWhileBusy!==false)
        throw new Error('firewall recovery confirmation appeared while operation progress was modal')
      if(document.querySelector('#operation-progress')?.open)
        throw new Error('firewall recovery confirmation left progress locked')
      globalThis.__fwControlPending=false
      globalThis.__fwConfirmResult=true
      const pendingButton=await waitFor('#fw-pending [data-fw-act="confirm-pending"]',850)
        .catch(()=>{throw new Error('missing recovery control: '+JSON.stringify({
          pending:globalThis.__mockFwPending,
          row:document.querySelector('#fw-pending')?.innerHTML.slice(0,600),
          last:globalThis.__fwLastControl,
          calls:globalThis.__fwControlCalls
        }))})
      pendingButton.click()
      await sleep(110)
      if(globalThis.__mockFwPending||document.querySelector('#fw-pending [data-fw-act="confirm-pending"]'))
        throw new Error('native firewall pending confirmation did not clear recovered timer')
      globalThis.__fwConfirmResult=false
      document.querySelector('#nav [data-page="accounts"]').click()
      const deleteButton=await waitFor('.account-row button[data-act="delete"]')
      const prevDelete=globalThis.__accountDeleteCalls
      deleteButton.click()
      await sleep(45)
      if(globalThis.__accountDeleteCalls!==prevDelete)
        throw new Error('canceled centered account delete confirmation sent a write')
      globalThis.__accountDeleteHold=true
      globalThis.__fwConfirmResult=true
      deleteButton.click()
      await waitFor('#operation-progress[open]')
      if(!progress.querySelector('#operation-progress-title').textContent.includes('删除账号')||
         globalThis.__accountDeleteCalls!==prevDelete+1)
        throw new Error('confirmed delete must show centered progress and send exactly once')
      globalThis.__accountDeleteRelease()
      globalThis.__accountDeleteHold=false
      await sleep(100)
      if(progress.open||XportOperation.busy||document.querySelector('.account-row'))
        throw new Error('account delete did not finish and refresh after its single write')
      // Real browser submit: a persisted account and a port-conflict response
      // must be reconciled by its new ID without sending POST twice.
      globalThis.__mockCreateMode='conflict-recovered'
      document.querySelector('#add-account').click()
      const createForm=await waitFor('#account-form')
      createForm.querySelector('input[name="name"]').value='fresh-browser'
      const submitEvent={preventDefault(){},currentTarget:createForm}
      const countBefore=globalThis.__mockCreateCalls
      const createRequest=createForm.onsubmit(submitEvent)
      const doubleSubmit=createForm.onsubmit(submitEvent)
      await Promise.all([createRequest,doubleSubmit])
      if(globalThis.__mockCreateCalls!==countBefore+1)
        throw new Error('account create sent multiple POST requests')
      if(!state.accounts.some(x=>Number(x.id)===2&&x.name==='fresh-browser'))
        throw new Error('account create did not reconcile newly persisted ID')
      if(XportOperation.busy||document.querySelector('#modal')?.classList.contains('hidden')!==true)
        throw new Error('account creation did not close its modal')
      // A genuine 400 conflict with no new matching ID must keep the editor
      // actionable; it must never claim the account was created.
      globalThis.__mockCreatedAccount=null
      globalThis.__mockCreateMode='real-conflict'
      document.querySelector('#add-account').click()
      const conflictForm=await waitFor('#account-form')
      conflictForm.querySelector('input[name="name"]').value='new-conflict'
      const conflictButton=conflictForm.querySelector('button[type="submit"]')
      await conflictForm.onsubmit({preventDefault(){},currentTarget:conflictForm})
      if(conflictButton.disabled || conflictForm.dataset.submitting!=='0')
        throw new Error('genuine conflict did not allow correction')
      if(document.querySelector('#modal')?.classList.contains('hidden')===true)
        throw new Error('genuine conflict incorrectly closed account editor')
      document.querySelector('#modal-close').click()
      globalThis.__mockCreateMode='success'
      globalThis.__mockCreatedAccount=null

      // The remaining pages are tested with stateful, never-real API mocks.
      // Each action below must read back its persisted state.
      globalThis.__fwConfirmResult=true
      document.querySelector('#nav [data-page="xray"]').click()
      const runtimeFont=getComputedStyle(document.querySelector('#xray-page-version')).fontFamily
      if(runtimeFont!==getComputedStyle(document.querySelector('#xray-page-status')).fontFamily||
         document.querySelector('.geodata-panel .xray-update-note'))
        throw new Error('Xray version font or GeoData recurring copy diverged')
      const logOutput=document.querySelector('#log-output')
      const xrayLog=document.querySelector('[data-log-service="xray"]')
      const panelLog=document.querySelector('[data-log-service="xport"]')
      const downloadedService=()=>new URL(document.querySelector('#download-logs').href).searchParams.get('service')
      const shownSource=()=>document.querySelector('#log-source').textContent
      await loadLogs()
      if(!logOutput.textContent.includes('browser-log-ok xray')||downloadedService()!=='xray'||xrayLog.getAttribute('aria-pressed')!=='true'||
         shownSource()!=='journalctl -u managed-xray-fixture.service')
        throw new Error('Xray must be selected and match the shown logs and download')
      const logMeta=document.querySelector('.log-meta')
      if(logMeta.nextElementSibling!==logOutput||logMeta.querySelector('details')||
         document.querySelector('#log-limit').textContent!=='· 最近 300 行'||logMeta.textContent.includes('/log/journal/'))
        throw new Error('show only the current command and line limit directly above the log')
      globalThis.__mockLongJournal=true
      const beforeLogScroll=window.scrollY
      await loadLogs('xray')
      if(logOutput.scrollHeight<=logOutput.clientHeight||
         Math.abs(logOutput.scrollHeight-logOutput.clientHeight-logOutput.scrollTop)>2||window.scrollY!==beforeLogScroll)
        throw new Error('long journal must scroll to its newest entry without moving the page')
      logOutput.scrollTop=0
      panelLog.click()
      await waitForTextContains('#log-output','browser-log-ok xport')
      if(logOutput.scrollTop<=0||!logOutput.textContent.trimEnd().endsWith('newest')||window.scrollY!==beforeLogScroll)
        throw new Error('switching service must keep the newest journal entry in view')
      logOutput.scrollTop=0
      document.querySelector('#load-logs').click()
      await waitForTextContains('#log-output','browser-log-ok xport')
      if(logOutput.scrollTop<=0||window.scrollY!==beforeLogScroll)
        throw new Error('manual refresh must scroll only the log view to its newest entry')
      globalThis.__mockLongJournal=false
      if(panelLog.getAttribute('aria-pressed')!=='true'||xrayLog.getAttribute('aria-pressed')!=='false'||downloadedService()!=='xport'||
         shownSource()!=='journalctl -u xport.service')
        throw new Error('switching to X-port must update the log source and download')
      document.querySelector('#load-logs').click()
      await waitForTextContains('#log-output','browser-log-ok xport')
      xrayLog.click()
      await waitForTextContains('#log-output','browser-log-ok xray')
      globalThis.__mockSlowPanelLogs=true
      panelLog.click()
      xrayLog.click()
      await waitForTextContains('#log-output','browser-log-ok xray')
      globalThis.__resolvePanelLogs()
      await sleep(15)
      globalThis.__mockSlowPanelLogs=false
      if(logOutput.textContent!=='browser-log-ok xray'||downloadedService()!=='xray'||shownSource()!=='journalctl -u managed-xray-fixture.service')
        throw new Error('a late response must not overwrite the selected log source')
      globalThis.__mockJournalError=true
      await loadLogs('xport')
      if(logOutput.textContent!=='journal unavailable'||shownSource()!=='journalctl -u xport.service')
        throw new Error('the real log source should remain visible even when journal read fails')
      globalThis.__mockJournalError=false
      await loadLogs('xray')
      const restarts=globalThis.__mockXrayRestartCalls
      await restartXray()
      if(globalThis.__mockXrayRestartCalls!==restarts+1)
        throw new Error('Xray restart did not submit exactly once')
      globalThis.__mockXrayAvailable=true
      await checkUpdate(false)
      const beforeXrayVersion=globalThis.__mockXrayVersion
      globalThis.__mockXrayLatest='test-newer'
      await updateXray()
      const refusedXrayVersion=document.querySelector('#toast').textContent
      if(!refusedXrayVersion.includes('本次未开始下载。请重新检查更新。')||refusedXrayVersion.includes('未确认')||globalThis.__mockXrayVersion!==beforeXrayVersion)
        throw new Error('XrayVersion stale confirmation must clearly refuse without installing')
      await checkUpdate(false)
      const latestXrayVersion=document.querySelector('#xray-page-update-latest').textContent
      if(latestXrayVersion!=='vtest-newer')throw new Error('rechecking must expose the newly published version')
      globalThis.__mockXrayLatest='test-next'
      await checkUpdate(false)
      await updateXray()
      if(globalThis.__mockXrayVersion!=='test-next')
        throw new Error('Xray update did not confirm target running version')
      globalThis.__mockRollbackPrevious=globalThis.__mockXrayVersion
      await checkXrayRollback()
      if(hasXrayRollbackTarget({available:true,current:'v26.10.31',previous:'26.10.31'})||!document.querySelector('#xray-page-rollback').hidden||!document.querySelector('#xray-page-rollback').disabled)
        throw new Error('same-version Xray rollback should not be offered')
      globalThis.__mockRollbackPrevious=''
      await checkXrayRollback()
      if(document.querySelector('#xray-page-rollback').hidden)
        throw new Error('a distinct prior Xray version must remain available')
      await rollbackXray()
      if(globalThis.__mockXrayVersion!=='test')
        throw new Error('Xray rollback did not confirm prior running version')
      globalThis.__mockGeodataAvailable=true
      await checkGeodata(false)
      const beforeGeodataCurrent=globalThis.__mockGeodataCurrent
      globalThis.__mockGeodataLatest='test-newer'
      await updateGeodata()
      const refusedGeodataCurrent=document.querySelector('#toast').textContent
      if(!refusedGeodataCurrent.includes('本次未开始下载。请重新检查更新。')||refusedGeodataCurrent.includes('未确认')||globalThis.__mockGeodataCurrent!==beforeGeodataCurrent)
        throw new Error('GeodataCurrent stale confirmation must clearly refuse without installing')
      await checkGeodata(false)
      const latestGeodataCurrent=document.querySelector('#geodata-latest').textContent
      if(latestGeodataCurrent!=='test-newer')throw new Error('rechecking must expose the newly published version')
      globalThis.__mockGeodataLatest='test-next'
      await checkGeodata(false)
      await updateGeodata()
      if(globalThis.__mockGeodataCurrent!=='test-next')
        throw new Error('GeoData update did not confirm persisted version')
      const configEditor=await waitFor('#xray-global-config')
      const configScope=document.getElementById('xray-global-help')
      const applyNote=document.getElementById('xray-global-apply-note')
      const descriptions=configEditor.getAttribute('aria-describedby').split(/\s+/)
      if(getComputedStyle(configEditor).resize!=='none'||
         ![configScope,applyNote].every(node=>node&&descriptions.includes(node.id))||
         !['routing','dns','outbounds','policy','「账号」页'].every(x=>configScope.textContent.includes(x))||
         !['会被移除','重启 Xray'].every(x=>applyNote.textContent.includes(x))||
         applyNote.closest('.global-config-actions')!==document.querySelector('#save-xray-global').closest('.global-config-actions')||
         !(configEditor.compareDocumentPosition(applyNote)&Node.DOCUMENT_POSITION_FOLLOWING))
        throw new Error('the Xray editor must separate its scope from the apply behavior near the footer')
      await loadGlobalXrayConfigV11(false)
      const altered={routing:{rules:[]},dns:{},outbounds:[],policy:{}}
      configEditor.value=JSON.stringify(altered)
      await saveGlobalXrayConfigV11()
      if(!sameJSONV3(globalThis.__mockGlobalConfig,altered))
        throw new Error('Xray global editor did not persist exact changed JSON')
      globalThis.__heldConfigReads=[]
      const slowRead=loadGlobalXrayConfigV11(true)
      configEditor.value='{"dns":{"servers":["draft"]}}'
      configEditor.dispatchEvent(new Event('input',{bubbles:true}))
      globalThis.__heldConfigReads.shift()({dns:{servers:['stale']}})
      await slowRead
      if(!configEditor.value.includes('draft')||!document.querySelector('#xray-global-state').textContent.includes('未保存'))
        throw new Error('slow re-read overwrote unsaved global config')
      const earlier=loadGlobalXrayConfigV11(true),later=loadGlobalXrayConfigV11(true)
      const [resolveEarlier,resolveLater]=globalThis.__heldConfigReads
      resolveLater({dns:{servers:['latest']}})
      await later
      resolveEarlier({dns:{servers:['older']}})
      await earlier
      globalThis.__heldConfigReads=null
      if(!configEditor.value.includes('latest')||configEditor.value.includes('older'))
        throw new Error('older global config response replaced a newer read')
      configEditor.value='{"dns":{}}'
      document.querySelector('#format-xray-global').click()
      if(configEditor.value!==JSON.stringify({dns:{}},null,2)||!sameJSONV3(globalThis.__mockGlobalConfig,altered))
        throw new Error('formatting must change only the editor draft')
      configEditor.value='{broken'
      document.querySelector('#format-xray-global').click()
      if(configEditor.value!=='{broken'||!document.querySelector('#toast').textContent.includes('JSON 格式错误'))
        throw new Error('formatting invalid JSON must preserve the draft and explain the error')
      if(!document.querySelector('.xray-runtime #restart-xray') ||
         document.querySelector('#page-system .system-maintenance') ||
         !document.querySelector('#settings-form .form-actions .system-listen-note + button[aria-describedby="system-listen-note"]') ||
         document.querySelectorAll('.services .service-icon svg').length!==2 ||
         !document.querySelector('.health-panel .health-icon svg'))
        throw new Error('expected overview icons, Xray runtime controls and focused system settings')
      const prevTheme=document.documentElement.dataset.theme
      const logos=[...document.querySelectorAll('.brand .brand-mark')]
      for(const [theme,tile,frame,stroke,node] of [['light','rgba(0, 0, 0, 0)','rgb(207, 217, 229)','rgb(15, 23, 42)','rgb(13, 148, 136)'],
                                                  ['dark','rgb(23, 32, 51)','rgb(41, 53, 72)','rgb(241, 245, 249)','rgb(45, 212, 191)']]){
        applyTheme(theme)
        if(logos.some(logo=>{
          const rect=logo.querySelector('rect'),lines=[...logo.querySelectorAll('line')],dot=logo.querySelector('circle')
          return rect.getAttribute('rx')!=='9.5'||getComputedStyle(rect).fill!==tile||getComputedStyle(rect).stroke!==frame||
            lines.length!==2||getComputedStyle(lines[0]).stroke!=='rgb(100, 116, 139)'||
            getComputedStyle(lines[1]).stroke!==stroke||getComputedStyle(lines[1]).strokeWidth!=='2.5px'||
            getComputedStyle(dot).fill!==node||dot.getAttribute('r')!=='2.3'||
            (theme==='light'&&!getComputedStyle(logo).backgroundImage.includes('rgb(241, 245, 249)'))
        }))throw new Error('sidebar and login must use the two-tone X mark with the theme palette')
      }
      applyTheme(prevTheme)
      document.querySelector('#nav [data-page="overview"]').click()
      for(const id of ['refresh-overview','fw-refresh']){
        const refresh=document.getElementById(id)
        if(!refresh.classList.contains('page-refresh')||refresh.type!=='button'||
           !refresh.querySelector('svg[aria-hidden="true"]')||!refresh.getAttribute('aria-label')?.startsWith('刷新'))
          throw new Error('page refresh control must use the accessible shared style: '+id)
      }
      if(document.querySelectorAll('.brand .brand-mark > svg circle').length!==2 ||
         !document.querySelector('#page-overview .overview-primary > .traffic-panel') ||
         !document.querySelector('#page-overview .overview-secondary > .services') ||
         !document.querySelector('#page-firewall .summary-strip > div:nth-child(4) > #fw-warn-count') ||
         !document.querySelector('#page-xray .xray-layout > .geodata-panel') ||
         !document.querySelector('#page-system .system-support > #xport-self-update') ||
         !document.querySelector('#credentials-form').elements.namedItem('newPassword') ||
         document.querySelector('#settings-form').elements.namedItem('newPassword'))
        throw new Error('panel layout moved or removed a required control')
      const statStyles=(page)=>{
        const strip=document.querySelector('#page-'+page+' .summary-strip')
        return [strip,strip.firstElementChild,strip.querySelector('small'),strip.querySelector('b')]
          .map((node,i)=>{
            const css=getComputedStyle(node)
            const keys=[['padding','borderRadius','backgroundImage','marginBottom'],
              ['padding','display','rowGap','borderInlineEndWidth'],
              ['fontSize','color'],['fontSize','lineHeight','fontWeight','fontVariantNumeric']]
            return keys[i].map(key=>css[key])
          })
      }
      if(JSON.stringify(statStyles('accounts'))!==JSON.stringify(statStyles('firewall')))
        throw new Error('Firewall and Accounts must use the same metrics strip styling')
      if(document.querySelector('#page-firewall .summary-strip #traffic-period'))
        throw new Error('Account traffic period control must not leak to Firewall')
      const chartPath=document.querySelector('#network-sparkline')
      const previousChartPath=chartPath.getAttribute('d'), previousChartSamples=state.networkHistory
      state.networkHistory=[]
      plotNetworkRate(0); plotNetworkRate(0)
      if(chartPath.getAttribute('d')!=='M0.0 74.0 L300.0 74.0')
        throw new Error('idle network should draw a flat baseline')
      plotNetworkRate(2048)
      if(!chartPath.getAttribute('d').endsWith('L300.0 14.0'))
        throw new Error('nonzero measured network rate should produce a real point')
      state.networkHistory=previousChartSamples
      chartPath.setAttribute('d',previousChartPath)
      if(!document.querySelector('#page-firewall .page-head #fw-engine-state')||
         !document.querySelector('#page-firewall .page-head #fw-backend'))
        throw new Error('firewall backend and state belong in the header')
      const headerIcons=['refresh-overview','fw-refresh','export-accounts','add-account','fw-add']
      if(headerIcons.some(id=>{
        const btn=document.getElementById(id),svg=btn.querySelector('svg[aria-hidden="true"]')
        return !btn.classList.contains('icon-label')||!svg||svg.getAttribute('viewBox')!=='0 0 24 24'||
          svg.getAttribute('stroke-width')!=='1.7'||getComputedStyle(svg).width!=='17px'
      }))throw new Error('header actions must share the same outline-icon geometry')
      const buttonTheme=document.documentElement.dataset.theme
      const primaryIds=['add-account','fw-add','xray-page-do-update','update-geodata','create-backup','save-xray-global']
      for(const [theme,color] of [['light','rgb(15, 118, 110)'],['dark','rgb(22, 119, 111)']]){
        applyTheme(theme)
        const normalActions=['#refresh-overview','#fw-refresh','#export-accounts','#add-account','#fw-add',
          '#xray-page-check','#check-geodata','#restart-xray','#restart-xport','#create-backup',
          '#settings-form button[type=submit]','#credentials-form button[type=submit]','#fw-confirm-add']
        for(const selector of normalActions){
          const cfg=getComputedStyle(document.querySelector(selector))
          if(cfg.fontSize!=='12px'||parseFloat(cfg.minHeight)<38||cfg.borderRadius!=='8px')
            throw new Error('inconsistent standard button: '+selector)
        }
        for(const selector of ['#load-logs','#download-logs','#fw-rows .fw-actions .btn']){
          const cfg=getComputedStyle(document.querySelector(selector))
          if(cfg.fontSize!=='11px'||cfg.minHeight!=='34px')
            throw new Error('inconsistent compact button: '+selector)
        }
        const family=getComputedStyle(document.body).fontFamily
        for(const selector of ['#settings-form input','#credentials-form input','#fw-add-dialog input:not([type=hidden])','#fw-add-dialog select']){
          const cfg=getComputedStyle(document.querySelector(selector))
          if(cfg.fontFamily!==family||cfg.fontSize!=='13px')
            throw new Error('inconsistent standard field: '+selector)
        }
        const health=document.querySelector('.health-panel'),healthXray=document.querySelector('#health-xray')
        const normal=getComputedStyle(health.querySelector('.ok-text')).color
        const oldHealthClass=healthXray.className
        healthXray.className='bad-text'
        const abnormal=getComputedStyle(healthXray).color
        healthXray.className=oldHealthClass
        if(theme==='light'&&(normal!=='rgb(15, 118, 110)'||abnormal!=='rgb(180, 35, 24)'))
          throw new Error('light health status must use readable normal and abnormal colors')
        if(theme==='dark'&&(normal==='rgb(15, 118, 110)'||abnormal==='rgb(180, 35, 24)'))
          throw new Error('light health overrides must not alter dark health status')
        for(const id of primaryIds){
          const button=document.getElementById(id),disabled=button.disabled
          button.disabled=false
          const style=getComputedStyle(button),bg=style.backgroundColor,fg=style.color
          button.disabled=disabled
          if(bg!==color||fg!=='rgb(255, 255, 255)')throw new Error('primary action differs from theme palette: '+id+' '+theme)
        }
      }
      applyTheme(buttonTheme)
      if(innerWidth>=701){
        const main=document.querySelector('#app>main'), sidebar=document.querySelector('#app>.sidebar')
        if(getComputedStyle(main).overflowY!=='visible'||getComputedStyle(sidebar).position!=='sticky'||
           main.scrollTop!==0||window.scrollY!==0)
          throw new Error('desktop must keep a sticky sidebar and reset native scroll on navigation')
      }
      if(innerWidth>=1281){
        const rect=sel=>document.querySelector('#page-overview '+sel).getBoundingClientRect()
        const server=rect('.server-panel'), health=rect('.health-panel'), services=rect('.services'), traffic=rect('.traffic-panel')
        if(Math.abs(server.top-health.top)>1||Math.abs(server.bottom-services.bottom)>1||
           Math.abs(traffic.left-server.left)>1||Math.abs(traffic.right-services.right)>1)
          throw new Error('overview card edges are not aligned')
      }
      document.querySelector('#refresh-overview').click()
      await waitForTextContains('#toast','服务器状态已刷新')
      document.querySelector('#nav [data-page="system"]').click()
      await loadSettingsV6()
      const settingsForm=document.querySelector('#settings-form')
      const credentialForm=document.querySelector('#credentials-form')
      const user=credentialForm.elements.namedItem('adminUsername')
      const newPw=credentialForm.elements.namedItem('newPassword')
      const currentPw=credentialForm.elements.namedItem('currentPassword')
      const oldUser=user.value
      user.value='test-renamed-admin';newPw.value='test-changed-password'
      user.dispatchEvent(new Event('input',{bubbles:true}))
      if(currentPw.disabled||!currentPw.required)throw new Error('credential edits must ask for the current password')
      settingsForm.elements.namedItem('portMin').value='20001'
      await settingsForm.onsubmit({preventDefault(){},currentTarget:settingsForm})
      if(Number(globalThis.__mockSettings.portMin)!==20001||globalThis.__mockSettings.adminUsername!==oldUser||newPw.value!=='test-changed-password')
        throw new Error('saving network settings must neither change credentials nor clear their draft')
      settingsForm.elements.namedItem('portMin').value='20002'
      currentPw.value='incorrect'
      await credentialForm.onsubmit({preventDefault(){},currentTarget:credentialForm})
      if(globalThis.__mockSettings.adminUsername!==oldUser)throw new Error('wrong password changed credentials')
      currentPw.value='test-current-password'
      await credentialForm.onsubmit({preventDefault(){},currentTarget:credentialForm})
      if(globalThis.__mockSettings.adminUsername!=='test-renamed-admin'||Number(globalThis.__mockSettings.portMin)!==20001||
         settingsForm.elements.namedItem('portMin').value!=='20002'||newPw.value||currentPw.value||!currentPw.disabled)
        throw new Error('credential update must only change login credentials, keep network draft and clear secret inputs')
      // Create/import/delete backup controls must mutate and verify named rows.
      const backupBefore=globalThis.__mockBackupCalls
      await createBackup()
      if(globalThis.__mockBackupCalls!==backupBefore+1||
         !document.querySelector('#backup-list .backup-row'))
        throw new Error('backup creation did not persist and render its identity')
      if(innerWidth>950){
        const left=settingsForm.closest('.system-config').getBoundingClientRect()
        const right=credentialForm.closest('.system-credentials').getBoundingClientRect()
        if(Math.abs(left.bottom-right.bottom)>1)
          throw new Error('system columns must end at the same edge even with one backup')
      }
      // Real rendered backup rows previously kept dark-theme filename colors
      // after switching to light mode. Check readable metadata and contrast.
      const savedBackupTheme=document.documentElement.dataset.theme
      const backupFilename=await waitFor('#backup-list .backup-row b')
      const backupMetadata=await waitFor('#backup-list .backup-row small')
      if(formatPanelTime(new Date(2026,10,28,21,0))!=='2026-11-28 21:00'||
         !/^\d{4}-\d{2}-\d{2} \d{2}:\d{2} · /.test(backupMetadata.textContent))
        throw new Error('backup dates must use 24-hour YYYY-MM-DD HH:mm formatting')
      const bg=document.querySelector('#backup-list .backup-row')
      const backupList=document.querySelector('#backup-list')
      if(backupFilename.title!==backupFilename.textContent||getComputedStyle(backupFilename).whiteSpace!=='nowrap'||
         getComputedStyle(backupList).overflowY!=='auto'||
         [...bg.querySelectorAll('button')].some(b=>getComputedStyle(b).borderTopWidth!=='0px'||b.getBoundingClientRect().right>backupList.getBoundingClientRect().right))
        throw new Error('backup list must preserve full name and all borderless actions within the card')
      const contrast=(fg,bg)=>{
        const rgb=x=>(x.match(/\\d+(?:\\.\\d+)?/g)||[]).slice(0,3).map(Number)
        const l=x=>{
          const channels=rgb(x).map(c=>{
            c=c/255
            return c<=0.04045?c/12.92:((c+0.055)/1.055)**2.4
          })
          return channels[0]*0.2126+channels[1]*0.7152+channels[2]*0.0722
        }
        const a=l(fg),b=l(bg)
        return (Math.max(a,b)+0.05)/(Math.min(a,b)+0.05)
      }
      document.documentElement.dataset.theme='light'
      for(const [label,node] of [['filename',backupFilename],['timestamp and size',backupMetadata]]){
        const style=getComputedStyle(node)
        const ratio=contrast(style.color,getComputedStyle(bg).backgroundColor)
        if(ratio<4.5||parseFloat(style.fontSize)<11)
          throw new Error('light backup '+label+' readability regression: contrast='+
            ratio.toFixed(2)+', font='+style.fontSize+', color='+style.color)
      }
      document.documentElement.dataset.theme=savedBackupTheme||'dark'
      await importBackupFile(new File(['gzip-fixture'],'browser.gz',{type:'application/gzip'}))
      if(globalThis.__mockBackups.length!==2)
        throw new Error('backup import did not confirm second persisted identity')
      const firstBackup=globalThis.__mockBackups[0].name
      await deleteBackup(firstBackup)
      if(globalThis.__mockBackups.some(x=>x.name===firstBackup)||
         globalThis.__mockBackups.length!==1)
        throw new Error('backup delete did not confirm exact target absence')
      const secondBackup=globalThis.__mockBackups[0].name
      await deleteBackup(secondBackup)
      if(globalThis.__mockBackups.length||document.querySelector('#backup-list .backup-row'))
        throw new Error('backup deletion left a stale row')
      // All page navigation and non-write controls should remain operable.
      document.querySelector('#check-xport-update').click()
      await sleep(50)
      if(!document.querySelector('#xport-update-state'))
        throw new Error('panel update check control missing')
      const modeBefore=document.documentElement.dataset.theme
      document.querySelector('#theme-toggle').click()
      if(document.documentElement.dataset.theme===modeBefore)
        throw new Error('theme toggle did not switch mode')
      document.querySelector('#theme-toggle').click()
      globalThis.__fwConfirmResult=false
      document.querySelector('#export-accounts').click()
      await sleep(15)
      if(document.querySelector('.operation-confirm-input'))
        throw new Error('cancelled account-export prompt left an input behind')
      document.querySelector('#restart-xport').click()
      await sleep(25)
      if(XportOperation.busy)
        throw new Error('cancelled panel restart issued an operation')
      document.querySelector('#nav [data-page="firewall"]').click()
      document.querySelector('#fw-load-raw').click()
      await waitForTextContains('#fw-raw','table inet firewalld')
      globalThis.__fwConfirmResult=false
      // A verification failure must release the modal but prevent blind retry.
      const uncertain=await XportOperation.run({
        title:'状态核对测试',perform:async()=>({ok:true}),
        verify:async()=>{throw new Error('simulated read failure')}
      }).then(()=>null,err=>err)
      if(!uncertain?.applied||progress.open||XportOperation.busy)
        throw new Error('verification failure left modal stuck or falsely signaled a clean success')
      // A panel handoff holds the real centered modal while the server is
      // still on the old version. A timeout must show an actionable error
      // IN THAT MODAL until the operator explicitly acknowledges it.
      const handoffTest=XportOperation.run({
        title:'正在更新 X-port',detail:'等待新版本启动',
        failureAck:true,
        perform:()=>window.XportVersionMonitor.waitFor('browser-handoff-next',{
          timeoutMs:125,pollMs:12,navigationTimeoutMs:30
        })
      }).then(()=>null,err=>err)
      await waitFor('#operation-progress[open]')
      if(!XportOperation.busy||document.querySelector('#operation-failure-actions')?.hidden!==true)
        throw new Error('panel update wait did not keep a clean progress modal open')
      const dismiss=await waitFor('#operation-failure-actions:not([hidden]) #operation-failure-dismiss',1000)
      if(!progress.open||!XportOperation.busy||
         document.querySelector('#operation-progress')?.dataset.phase!=='error'||
         !document.querySelector('#operation-progress-detail').textContent.includes('超时'))
        throw new Error('panel timeout silently closed or failed to explain the result')
      const handoffBounds=progress.getBoundingClientRect()
      if(Math.abs(handoffBounds.top+handoffBounds.height/2-innerHeight/2)>innerHeight*.14)
        throw new Error('panel update failure modal is not centered')
      dismiss.click()
      const failure=await handoffTest
      if(!failure?.progressAcknowledged||progress.open||XportOperation.busy)
        throw new Error('panel update error was not explicitly acknowledged and released')
      globalThis.__fwConfirmResult=false
      // Submit a NEW REALITY account via its actual button.
      globalThis.__mockCreatedAccount=null
      globalThis.__mockCreatedRequest=null
      globalThis.__mockNewExpert=null
      globalThis.__mockCreateMode='success'
      document.querySelector('#nav [data-page="accounts"]').click()
      // CANCEL on a new account must not make any POST or leave an account row.
      const cancelCreateBaseline=globalThis.__mockCreateCalls
      document.querySelector('#add-account').click()
      const canceledCreate=await waitFor('#account-form')
      canceledCreate.querySelector('input[name="name"]').value='cancel-me'
      canceledCreate.querySelector('#cancel-form').click()
      if(globalThis.__mockCreateCalls!==cancelCreateBaseline||
         document.querySelector('#account-form')||
         state.accounts.some(a=>a.name==='cancel-me'))
        throw new Error('canceling new account unexpectedly performed a write')
      document.querySelector('#add-account').click()
      const newRealityForm=await waitFor('#account-form')
      // Native form validation must block an empty name and out-of-range port.
      const newNameInput=newRealityForm.querySelector('input[name="name"]')
      if(newRealityForm.checkValidity())
        throw new Error('empty account name should be rejected before save')
      newNameInput.value='reality-preset-browser'
      const newPortInput=newRealityForm.querySelector('input[name="port"]')
      newPortInput.value='65536'
      if(newRealityForm.checkValidity())
        throw new Error('port above 65535 accepted by browser form')
      // The account editor requires an explicit valid port.
      // Restore one before submitting; clearing it would correctly block
      // the browser form and would not exercise the save API.
      newPortInput.value='23741'
      newRealityForm.querySelector('input[name="name"]').value='reality-preset-browser'
      const newNet=newRealityForm.querySelector('#network-select')
      newNet.value='xhttp'
      newNet.dispatchEvent(new Event('change',{bubbles:true}))
      const newSec=newRealityForm.querySelector('#security-select')
      newSec.value='none'
      newSec.dispatchEvent(new Event('change',{bubbles:true}))
      newSec.value='reality'
      newSec.dispatchEvent(new Event('change',{bubbles:true}))
      newRealityForm.querySelector('#account-advanced').open=true
      const newPreset=await waitFor('#expert-reality-template')
      const privateHint=newRealityForm.querySelector('#expert-reality-private')
      const publicHint=newRealityForm.querySelector('#expert-reality-public')
      const shortIdsHint=newRealityForm.querySelector('#expert-reality-shortids')
      if(privateHint?.placeholder!=='留空自动生成'||
         publicHint?.placeholder!=='创建后自动派生（只读）'||
         !publicHint.readOnly||
         shortIdsHint?.placeholder!=='留空自动生成')
        throw new Error('new REALITY inputs lost correct auto-generation placeholders')
      newPreset.value='mozilla'
      newPreset.dispatchEvent(new Event('change',{bubbles:true}))
      if(newRealityForm.querySelector('#expert-reality-target').value!=='www.mozilla.org:443'||
         newRealityForm.querySelector('#expert-reality-names').value!=='www.mozilla.org')
        throw new Error('new REALITY template failed to populate Target/SNI')
      const callsBeforeNew=globalThis.__mockCreateCalls
      const rejectedBeforeNew=globalThis.__mockRejectedMaintenanceWrites
      // Proven pre-mutation maintenance rejections may retry the combined POST.
      globalThis.__mockCreateMaintenanceBusy=3
      const newSubmitButton=newRealityForm.querySelector('button[type="submit"]')
      if(!newRealityForm.checkValidity())
        throw new Error('new-account browser form invalid before submit: '+
          JSON.stringify([...newRealityForm.querySelectorAll(':invalid')]
            .map(x=>({name:x.name||x.id,missing:x.validity.valueMissing,
              badInput:x.validity.badInput,under:x.validity.rangeUnderflow,
              over:x.validity.rangeOverflow,type:x.validity.typeMismatch}))))
      newSubmitButton.click()
      newSubmitButton.click()
      await waitFor('#modal.hidden',8500).catch(err=>{
        throw new Error('new-account save did not complete: '+JSON.stringify({
          submitting:newRealityForm.dataset.submitting,
          submitDisabled:newSubmitButton.disabled,
          modalHidden:document.querySelector('#modal')?.classList.contains('hidden'),
          createCalls:globalThis.__mockCreateCalls,
          rejected:globalThis.__mockRejectedMaintenanceWrites,
          createBusy:globalThis.__mockCreateMaintenanceBusy,
          createdName:globalThis.__mockCreatedAccount?.name,
          advancedWrites:globalThis.__mockNewExpertWrites,
          operationBusy:XportOperation.busy,
          toast:document.querySelector('#toast')?.textContent?.slice(0,180)
        })+'; '+err.message)
      })
      if(globalThis.__mockRejectedMaintenanceWrites!==rejectedBeforeNew+3)
        throw new Error('new REALITY account did not recover all maintenance 409s')
      if(globalThis.__mockCreateCalls!==callsBeforeNew+1||
         globalThis.__mockCreatedRequest?.protocol!=='vless'||
         globalThis.__mockCreatedRequest?.network!=='xhttp'||
         globalThis.__mockCreatedRequest?.security!=='reality'||
         globalThis.__mockCreatedRequest?.serverName!=='www.mozilla.org'||
         globalThis.__mockCreatedRequest?.dest!=='www.mozilla.org:443'||
         globalThis.__mockNewExpert?.realityTarget!=='www.mozilla.org:443'||
         globalThis.__mockNewExpert?.realityServerNames?.[0]!=='www.mozilla.org')
        throw new Error('NEW REALITY account save missed base or expert template payload')
      const createdMatches=state.accounts.filter(a=>a.name==='reality-preset-browser')
      if(createdMatches.length!==1||globalThis.__mockCreateCalls!==callsBeforeNew+1)
        throw new Error('maintenance retry created duplicate or missing accounts')
      const justCreated=createdMatches[0]
      await openAccountModalV3(justCreated)
      const savedNewAdvanced=await waitFor('#account-advanced')
      savedNewAdvanced.open=true
      await waitFor('#expert-reality-template')
      if(document.querySelector('#expert-reality-template').value!=='mozilla'||
         document.querySelector('#expert-reality-names').value!=='www.mozilla.org')
        throw new Error('new REALITY account edit/reopen lost the preset')
      document.querySelector('#cancel-form').click()

      // CANCEL an existing edit must not commit even if the form was changed.
      const canceledEditWrites=globalThis.__mockEditCalls
      const editRow=()=>document.querySelector('.account-row[data-id="2"] button[data-act="edit"]')
      if(!editRow())throw new Error('new account edit button missing')
      editRow().click()
      const canceledEdit=await waitFor('#account-form')
      canceledEdit.querySelector('input[name="name"]').value='unsaved-edit'
      canceledEdit.querySelector('input[name="quota"]').value='3'
      canceledEdit.querySelector('#cancel-form').click()
      if(globalThis.__mockEditCalls!==canceledEditWrites||
         state.accounts.some(a=>a.name==='unsaved-edit'))
        throw new Error('canceling account edit unexpectedly committed changes')

      // Edit using the real SAVE button. Simulate maintenance contention
      // during both the base PUT and the subsequent REALITY expert PUT.
      editRow().click()
      const editCreated=await waitFor('#account-form')
      editCreated.querySelector('input[name="name"]').value='reality-edited-browser'
      editCreated.querySelector('input[name="quota"]').value='2'
      const editCreatedAdvanced=editCreated.querySelector('#account-advanced')
      editCreatedAdvanced.open=true
      const editCreatedPreset=await waitFor('#expert-reality-template')
      editCreatedPreset.value='apple'
      editCreatedPreset.dispatchEvent(new Event('change',{bubbles:true}))
      if(editCreated.querySelector('#expert-reality-target').value!=='www.apple.com:443')
        throw new Error('editing REALITY account did not update Target')
      globalThis.__mockEditMaintenanceBusy=2
      const editBefore=globalThis.__mockEditCalls
      const expertBefore=globalThis.__mockNewExpertWrites
      const rejectedBeforeEdit=globalThis.__mockRejectedMaintenanceWrites
      const saveEdited=editCreated.querySelector('button[type="submit"]')
      if(!editCreated.checkValidity())
        throw new Error('edited-account form invalid before submit: '+
          JSON.stringify([...editCreated.querySelectorAll(':invalid')]
            .map(x=>({name:x.name||x.id,missing:x.validity.valueMissing,
              over:x.validity.rangeOverflow,under:x.validity.rangeUnderflow}))))
      saveEdited.click()
      saveEdited.click()
      await waitFor('#modal.hidden',7500).catch(err=>{
        throw new Error('edited-account save did not complete: '+JSON.stringify({
          submitting:editCreated.dataset.submitting,
          disabled:saveEdited.disabled,
          formValid:editCreated.checkValidity(),
          modalHidden:document.querySelector('#modal')?.classList.contains('hidden'),
          editCalls:globalThis.__mockEditCalls,
          expertWrites:globalThis.__mockNewExpertWrites,
          rejectedWrites:globalThis.__mockRejectedMaintenanceWrites,
          editBusy:globalThis.__mockEditMaintenanceBusy,
          savedName:globalThis.__mockCreatedAccount?.name,
          operationBusy:XportOperation.busy,
          toast:document.querySelector('#toast')?.textContent?.slice(0,190)
        })+'; '+err.message)
      })
      if(globalThis.__mockRejectedMaintenanceWrites!==rejectedBeforeEdit+2||
         globalThis.__mockEditCalls!==editBefore+1||
         globalThis.__mockNewExpertWrites!==expertBefore+1)
        throw new Error('edit/save maintenance retries performed duplicate or missing writes')
      const editedAccount=globalThis.__mockCreatedAccount
      if(editedAccount.name!=='reality-edited-browser'||
         editedAccount.quotaBytes!==2*1073741824||
         editedAccount.serverName!=='www.apple.com'||
         editedAccount.dest!=='www.apple.com:443'||
         globalThis.__mockNewExpert?.realityTarget!=='www.apple.com:443'||
         globalThis.__mockNewExpert?.realityServerNames?.[0]!=='www.apple.com')
        throw new Error('edited account base/advanced fields were not saved consistently')
      const editedRow=()=>document.querySelector('.account-row[data-id="2"] button[data-act="edit"]')
      if(!editedRow())throw new Error('edited account missing in refreshed list')
      editedRow().click()
      const reopenedEdited=await waitFor('#account-form')
      if(reopenedEdited.querySelector('input[name="name"]').value!=='reality-edited-browser'||
         Number(reopenedEdited.querySelector('input[name="quota"]').value)!==2)
        throw new Error('edited name/quota not restored on reopen')
      reopenedEdited.querySelector('#account-advanced').open=true
      await waitFor('#expert-reality-template')
      if(reopenedEdited.querySelector('#expert-reality-template').value!=='apple'||
         reopenedEdited.querySelector('#expert-reality-names').value!=='www.apple.com')
        throw new Error('edited REALITY preset not restored on reopen')
      // Advanced settings use the single bottom Save & Apply action.
      // v5 intentionally removes the legacy stand-alone expert button.
      if(reopenedEdited.querySelector('#save-expert'))
        throw new Error('advanced editor unexpectedly offers a duplicate save action')
      reopenedEdited.querySelector('#cancel-form').click()

      // Same name and port cannot prove an interrupted edit changed transport.
      for(const stage of ['before','after']){
        globalThis.__mockEditDrop=stage
        const writes=globalThis.__mockEditCalls
        editedRow().click()
        const lostEdit=await waitFor('#account-form')
        const lostNetwork=lostEdit.querySelector('#network-select')
        lostNetwork.value='grpc'
        lostNetwork.dispatchEvent(new Event('change',{bubbles:true}))
        await lostEdit.onsubmit({preventDefault(){},currentTarget:lostEdit})
        const toast=document.querySelector('#toast').textContent
        if(globalThis.__mockEditCalls!==writes+1)throw new Error('interrupted edit was replayed')
        if(stage==='before'){
          if(editedAccount.network==='grpc'||/账号已更新/.test(toast)||!/未确认/.test(toast))
            throw new Error('interrupted unapplied transport edit was reported as saved')
          lostEdit.querySelector('#cancel-form').click()
        }else if(editedAccount.network!=='grpc'||!/账号已更新/.test(toast)){
          throw new Error('applied edit with lost response did not recover from read-back: '+toast)
        }
      }
      delete globalThis.__mockEditDrop

      // Only the exact, known pre-write 409 may be retried. Another 409,
      // or any lost network response, must not replay the mutation.
      let unrelatedWrites=0
      try{
        await accountWriteAfterMaintenanceV3(()=>{
          unrelatedWrites++
          throw Object.assign(new Error('port already in use'),{
            status:409,serverError:true
          })
        },{attempts:3,delayMs:1})
        throw new Error('unrelated conflict unexpectedly accepted')
      }catch(err){
        if(err.message!=='port already in use'||unrelatedWrites!==1)
          throw new Error('unrelated 409 was replayed')
      }
      let networkAttempts=0
      try{
        await accountWriteAfterMaintenanceV3(()=>{
          networkAttempts++
          throw new TypeError('Failed to fetch')
        },{attempts:3,delayMs:1})
        throw new Error('lost response unexpectedly accepted')
      }catch(err){
        if(err.message!=='Failed to fetch'||networkAttempts!==1)
          throw new Error('network timeout blindly replayed a non-idempotent write')
      }
      let exhaustedWrites=0
      try{
        await accountWriteAfterMaintenanceV3(()=>{
          exhaustedWrites++
          throw Object.assign(new Error('another maintenance operation is in progress'),{
            status:409,serverError:true
          })
        },{attempts:2,delayMs:1})
        throw new Error('persistent maintenance incorrectly accepted')
      }catch(err){
        if(err.status!==409||exhaustedWrites!==2||
           !String(err.message).includes('本次账号写入未执行'))
          throw new Error('exhausted maintenance must fail without inventing success')
      }
      // Click the external deletion control, cancel once, then accept both
      // the destructive operation and the recovery-timer confirmation.
      // Disable the fixture's automatic confirmation driver for this segment.
      globalThis.__manualConfirmationTest=true
      document.querySelector('#nav [data-page="firewall"]').click()
      const externalDeleteID='firewalld:public:19553/tcp'
      const externalRevision='0123456789abcdef01234567'
      globalThis.__fwExtraRules.push({
        id:externalDeleteID,port:19553,protocol:'tcp',zone:'public',backend:'firewalld',
        family:'both',kind:'port',action:'allow',runtime:true,permanent:true,
        managed:false,protected:false,xray:false,usage:'unused',revision:externalRevision,
        purpose:'CI browser idle external',note:'',access:'区域：public'
      })
      // Navigation can have an in-flight GET with an earlier snapshot.
      // Wait until it releases Refresh, then reload after adding the rule.
      await waitFor('#fw-refresh:not(:disabled)')
      document.querySelector('#page-firewall [data-fw-tab="rules"]').click()
      document.querySelector('#page-firewall [data-fw-filter="all"]').click()
      const externalSearch=document.querySelector('#fw-search')
      externalSearch.value=''
      externalSearch.dispatchEvent(new Event('input',{bubbles:true}))
      document.querySelector('#fw-refresh').click()
      await waitFor('#fw-rows button[data-fw-act="detail"][data-fw-id="'+externalDeleteID+'"]',6500)
      const protectedDetail=await waitFor('#fw-rows button[data-fw-act="detail"][data-fw-id="firewalld:public:22022/tcp"]')
      protectedDetail.click()
      if(!document.querySelector('#fw-detail-remove').hidden)
        throw new Error('protected SSH rule unexpectedly deletable')
      document.querySelector('#fw-detail-dialog').close()
      const findIdle=()=>document.querySelector('#fw-rows button[data-fw-act="detail"][data-fw-id="'+externalDeleteID+'"]')
      if(!findIdle())throw new Error('idle external rule missing from table')
      findIdle().click()
      const removeControl=await waitFor('#fw-detail-dialog[open] #fw-detail-remove')
      if(removeControl.hidden)throw new Error('idle external remove button hidden')
      const deleteCallsBefore=globalThis.__fwExternalRemoveCalls
      removeControl.click()
      await waitFor('#operation-confirm[open]')
      await waitForTextContains('#operation-confirm-title','确认删除放行规则')
      document.querySelector('#operation-confirm-cancel').click()
      await sleep(40)
      if(globalThis.__fwExternalRemoveCalls!==deleteCallsBefore)
        throw new Error('cancel external delete invoked API')
      findIdle().click()
      await waitFor('#fw-detail-dialog[open]')
      document.querySelector('#fw-detail-remove').click()
      // Title text remains after Cancel, so waiting for text alone can click
      // the inactive Confirm button before the new modal actually opens.
      await waitFor('#operation-confirm[open]')
      await waitForTextContains('#operation-confirm-title','确认删除放行规则')
      if(!XportOperation.confirming)
        throw new Error('confirmation dialog open but handler is not active')
      const acceptExternal=document.querySelector('#operation-confirm-apply')
      acceptExternal.click()
      await sleep(50)
      if(globalThis.__fwExternalRemoveCalls!==deleteCallsBefore+1){
        throw new Error('accepted external-rule deletion did not issue POST: '+JSON.stringify({
          confirming:XportOperation.confirming,busy:XportOperation.busy,
          confirmOpen:document.querySelector('#operation-confirm')?.open,
          confirmLabel:acceptExternal.textContent,
          toast:document.querySelector('#toast')?.textContent,
          progressTitle:document.querySelector('#operation-progress-title')?.textContent,
          removeCalls:globalThis.__fwExternalRemoveCalls
        }))
      }
      await waitForTextContains('#operation-confirm-title','请确认删除后仍可连接',6500).catch(err=>{
        throw new Error('recovery-confirm modal did not open: '+JSON.stringify({
          progress:document.querySelector('#operation-progress')?.open,
          modal:document.querySelector('#operation-confirm')?.open,
          title:document.querySelector('#operation-confirm-title')?.textContent,
          toast:document.querySelector('#toast')?.textContent,
          removeCalls:globalThis.__fwExternalRemoveCalls,
          pending:globalThis.__mockFwPending?.kind
        })+'; '+err.message)
      })
      if(document.querySelector('#operation-progress').open)
        throw new Error('recovery confirmation shown behind progress modal')
      if(globalThis.__fwExternalRemoveCalls!==deleteCallsBefore+1||
         globalThis.__fwExternalLastRemove?.id!==externalDeleteID||
         globalThis.__fwExternalLastRemove?.revision!==externalRevision||
         globalThis.__fwExternalLastRemove?.externalAcknowledged!==true||
         globalThis.__mockFwPending?.kind!=='remove-allow')
        throw new Error('external removal API missed revision, consent or recovery timer')
      document.querySelector('#operation-confirm-apply').click()
      await waitForTextContains('#toast','删除已确认',6500)
      if(globalThis.__fwExternalConfirmCalls!==1||globalThis.__mockFwPending||
         globalThis.__fwExtraRules.some(r=>r.id===externalDeleteID)||
         document.querySelector('#fw-rows button[data-fw-id="'+externalDeleteID+'"]'))
        throw new Error('confirmed external deletion failed to update native state and UI')
      if(document.querySelector('#operation-progress').open||XportOperation.busy)
        throw new Error('external delete left busy modal')
      globalThis.__manualConfirmationTest=false
      mark('pass','new REALITY create/edit + external delete cancel/confirm + existing regressions')
    } catch (err) {
      mark('fail', String(err?.stack || err).slice(0,900))
    }
  }, {once:true})
})()
JS

node --check "$TMP/__driver.js"

(
  cd "$TMP"
  python3 -m http.server "$PORT" --bind 127.0.0.1 >/tmp/xport-browser-http.log 2>&1
) &
SERVER_PID=$!
for _ in $(seq 1 50); do
  if curl -fsS "http://127.0.0.1:$PORT/" >/dev/null; then break; fi
  sleep 0.1
done
curl -fsS "http://127.0.0.1:$PORT/" >/dev/null

DOM="$TMP/dom.html"
"$BROWSER" --headless=new --no-sandbox --disable-gpu --disable-dev-shm-usage --virtual-time-budget=35000 --dump-dom "http://127.0.0.1:$PORT/" > "$DOM" 2>"$TMP/browser.log" || {
  cat "$TMP/browser.log" >&2
  exit 1
}
if ! grep -q 'data-browser-regression="pass"' "$DOM"; then
  echo "Browser regression failed" >&2
  python3 - "$DOM" <<'PY'
import re,sys
text=open(sys.argv[1],encoding='utf-8',errors='replace').read()
html=re.search(r'<html\b[^>]*>',text,re.I)
print('Browser html state: '+(html.group(0)[:1800] if html else '<missing>'),file=sys.stderr)
print('Browser DOM bytes: '+str(len(text))+' first: '+repr(text[:400]),file=sys.stderr)
PY
  grep -o 'data-browser-regression[^>]*' "$DOM" >&2 || true
  cat "$TMP/browser.log" >&2
  exit 1
fi
grep -o 'data-browser-regression="pass"[^>]*' "$DOM" | head -1
echo "Browser frontend regression passed"
