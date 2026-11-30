const assert = require('node:assert/strict')
const fs = require('node:fs')
const vm = require('node:vm')
const path = require('node:path')

const element = () => ({
 textContent: '', style: {}, classList: {contains:()=>false, remove(){}, toggle(){}},
 append(){}, replaceChildren(){}, setAttribute(){}
})
const requests = [], elements = new Map()
const context = vm.createContext({
 window: {}, setTimeout(){}, clearTimeout(){},
 document: {querySelector(id){
  if(!elements.has(id)) elements.set(id, element())
  return elements.get(id)
 }, addEventListener(){}, createElement:element},
 fetch(){return new Promise(resolve => requests.push(resolve))}
})
vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/dist/app.js'), 'utf8'), context)
const call = source => vm.runInContext(source, context)
const response = (hostname, networkRx) => ({
 ok:true, headers:{get:()=> 'application/json'}, json:async()=>({system:{hostname,networkRx}})
})
const unavailable = {ok:false, status:502, headers:{get:()=>''}}

;(async()=>{
 const old = call('pollOverview()')
 await call('pollOverview()')
 assert.equal(requests.length, 1, 'background polls should not overlap')
 const fresh = call('loadOverview(true)')
 requests[1](response('newer',200))
 await fresh
 requests[0](response('older',100))
 await old
 assert.equal(elements.get('#hostname').textContent, 'newer')
 assert.equal(call('state.networkSample.rx'), 200, 'a late response must not corrupt the next rate sample')

 const background = call('pollOverview()')
 requests[2](unavailable)
 await assert.doesNotReject(background)
 const verification = call('loadOverview(false,true)')
 requests[3](unavailable)
 await assert.rejects(verification, /HTTP 502/, 'explicit verification must still be able to detect failures')

 const staleUnauthorized = call('pollOverview()')
 const afterError = call('loadOverview(true)')
 requests[5](response('current',300))
 await afterError
 requests[4]({ok:false,status:401,headers:{get:()=>''}})
 await staleUnauthorized
 assert.equal(elements.has('#login'), false, 'an obsolete unauthorized response must not reopen login')
 console.log('Overview refresh ordering and error handling passed')
})().catch(error=>{console.error(error);process.exitCode=1})
