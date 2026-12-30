#!/usr/bin/env node
// A test double for the installed CLI's lifecycle tests. State is private to
// this invocation and lives outside the consumer checkout.
const fs = require('node:fs')
const http = require('node:http')
const path = require('node:path')
const state = file => path.join(process.env.VRAMLOT_TEST_STATE, file)
const mode = 'compatible'
// For in-flight cases, put the listener in a worker. Stopping only the
// direct child would leave this process holding the port.
if (mode === 'hold' && process.argv[2] !== 'worker') {
  fs.writeFileSync(state('client'), String(process.ppid))
  require('node:child_process').spawn(process.execPath, [__filename, 'worker'], { stdio: 'inherit' })
  return
}
setTimeout(() => process.exit(99), 15000).unref()
const server = http.createServer((request, response) => {
  const first = { id: 'resource-001', available: true }
  const second = { id: 'resource-002', available: false }
  const reversed = request.url === '/resources?order=reverse'
  const reply = () => {
    response.setHeader('content-type', 'application/json')
    response.end(JSON.stringify(mode === 'incompatible' ? {} : {
      resources: reversed ? [second, first] : [first, second],
    }))
  }
  if (reversed && mode === 'exit') process.exit(23)
  if (reversed && mode === 'hold') {
    fs.writeFileSync(state('request'), request.url)
    const timer = setInterval(() => {
      if (fs.existsSync(state('release'))) {
        clearInterval(timer)
        reply()
      }
    }, 10)
    return
  }
  reply()
})
server.listen(0, '127.0.0.1', () => {
  const address = '127.0.0.1:' + server.address().port
  fs.writeFileSync(state('listener'), [process.ppid, process.pid, address].join(' '))
  if (mode === 'invalid') console.log('private-invalid-address')
  else if (mode !== 'silent') console.log('http://' + address)
})
