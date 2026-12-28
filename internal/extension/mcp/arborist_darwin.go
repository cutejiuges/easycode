package mcp

// 仅固定虚拟源的单次元数据请求能进入专用管道。虚拟地址只在求解器内部标识请求。
// 适配器与宿主一同编译，不从工作区、暂存或安装包加载适配器脚本。
const arboristAdapter = `
const { createRequire } = require('node:module')
const { Agent } = require('node:http')
const { Duplex } = require('node:stream')
const { createInterface } = require('node:readline')
const Arborist = createRequire(process.argv[1])('@npmcli/arborist')
const registry = 'http://registry.invalid/'
const input = createInterface({input:process.stdin,terminal:false})
const agent = new Agent({keepAlive:false, maxSockets:1, maxTotalSockets:1})
agent.createConnection = opts => {
  if (opts.host !== 'registry.invalid') throw Error('invalid origin')
  let buf = '', sent = false
  const channel = new Duplex({
    read(){},
    write(data,enc,done){
      buf += data.toString('ascii')
      if (sent || buf.length>8192) return done(Error('unexpected request'))
      if (!buf.endsWith('\r\n\r\n')) return done()
      const m = /^GET \/((?:@[a-z0-9_.-]+%2[fF])?[a-z0-9_.-]+) HTTP\/1\.1\r\n/.exec(buf)
      if (!m) return done(Error('unexpected path'))
      sent = true
      input.once('line',line=>{
        if (line.length > 25165824) throw Error('unexpected response')
        const payload=Buffer.from(line,'base64')
        channel.push(Buffer.from('HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\nContent-Length: '+payload.length+'\r\n\r\n'))
        channel.push(payload)
        channel.push(null)
      })
      process.stdout.write(decodeURIComponent(m[1])+'\n')
      done()
    }
  })
  let timeout
  channel.setTimeout = (ms,cb) => {
    clearTimeout(timeout)
    if (cb) channel.once('timeout',cb)
    if (ms) timeout = setTimeout(()=>channel.emit('timeout'),Math.min(ms,120000))
    return channel
  }
  channel.once('close',()=>clearTimeout(timeout))
  return channel
}
const opts = {path:process.cwd(),registry,cache:process.env.NPM_CONFIG_CACHE,
  agent,ignoreScripts:true,packageLockOnly:true,binLinks:false,
  workspacesEnabled:false,audit:false,fund:false,save:true,
  retry:{retries:0},fetchRetries:0,replaceRegistryHost:'never'}
new Arborist(opts).reify(opts).then(tree=>{
    for(const item of tree.inventory.values()) {
      if(item.isLink || item.isWorkspace || item.inBundle) throw Error('unsupported package')
      for(const edge of item.edgesOut.values()) {
        if(edge.dev) continue
        if(!edge.valid && !(edge.optional && !edge.to)) throw Error('invalid edge')
      }
    }
  }).catch(()=>{process.exitCode=3})
  .finally(()=>{agent.destroy();input.close();process.stdin.destroy()})
`
