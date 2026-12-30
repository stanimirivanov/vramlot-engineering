import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { createHash } from 'node:crypto'
import { lstatSync, readFileSync } from 'node:fs'
import { get } from 'node:http'
import { isAbsolute } from 'node:path'
import test from 'node:test'
import { setTimeout as delay } from 'node:timers/promises'
import { resources } from './client.mjs'

class ProviderError extends Error {}

function selectedProvider() {
  const path = process.env.VRAMLOT_PROVIDER
  const digest = process.env.VRAMLOT_PROVIDER_SHA256
  if (!path || !isAbsolute(path) || !digest) return
  try {
    if (lstatSync(path).isFile() && createHash('sha256').update(readFileSync(path)).digest('hex') === digest) return path
  } catch {
    // Report unavailable input without printing the contents or path.
  }
}

// Only the new child's first line can supply a port. Never follow a
// redirect or use a server inherited from another run.
function announcedPort(stream) {
  return new Promise((resolve, reject) => {
    let line = ''
    stream.setEncoding('utf8')
    stream.on('data', chunk => {
      line += chunk
      if (line.length <= 32 && !line.includes('\n')) return
      stream.removeAllListeners('data')
      const match = /^http:\/\/127\.0\.0\.1:([1-9]\d{0,4})\n$/.exec(line)
      if (!match || Number(match[1]) > 65535) reject(new ProviderError('invalid provider address'))
      else resolve(Number(match[1]))
    })
  })
}

function request(port, path, signal) {
  return new Promise((resolve, reject) => {
    const req = get({ host: '127.0.0.1', port, path, signal, agent: false }, res => {
      const chunks = []
      let size = 0
      res.on('error', reject)
      res.on('data', chunk => {
        size += chunk.length
        if (size > 65536) res.destroy(new ProviderError('oversized provider response'))
        else chunks.push(chunk)
      })
      res.on('end', () => resolve({ status: res.statusCode, body: Buffer.concat(chunks).toString() }))
    })
    req.on('error', reject)
  })
}

test('both provider input orders preserve availability', async t => {
  const path = selectedProvider()
  if (!path) {
    process.exitCode = 1
    return t.skip('provider selection is missing or changed')
  }

  // Give the provider its own Linux process group, including any workers.
  const child = spawn(path, [], { detached: true, stdio: ['ignore', 'pipe', 'ignore'] })
  const closed = new Promise(resolve => child.once('close', resolve))
  const controller = new AbortController()
  const { signal } = controller
  const stop = reason => controller.abort(new Error(reason))
  const interrupt = () => {
    process.exitCode = 130
    stop('provider run interrupted')
  }
  process.once('SIGINT', interrupt)
  process.once('SIGTERM', interrupt)
  child.once('error', () => stop('provider startup failed'))
  child.once('exit', (code, signal) => stop('provider exited prematurely (' + (code ?? signal) + ')'))
  const aborted = new Promise((_, reject) => {
    signal.addEventListener('abort', () => reject(signal.reason), { once: true })
  })
  let timer = setTimeout(() => stop('provider readiness timed out'), 2000)
  try {
    const replies = []
    try {
      const port = await Promise.race([announcedPort(child.stdout), aborted])
      clearTimeout(timer)
      timer = setTimeout(() => stop('provider request timed out'), 4000)
      for (const route of ['/resources', '/resources?order=reverse']) {
        replies.push(await request(port, route, signal))
      }
      signal.throwIfAborted()
    } catch (error) {
      // Preserve the difference between an unavailable run and a completed
      // contract assertion in the native TAP report and CLI assessment.
      // Socket closure can reach the client just before the exit event.
      if (!signal.aborted) await Promise.race([closed, delay(150)])
      process.exitCode ||= 1
      const diagnostic = error instanceof ProviderError ? error.message : 'provider request failed'
      return t.skip(signal.reason?.message ?? diagnostic)
    }

    const expected = [
      { id: 'resource-001', available: true },
      { id: 'resource-002', available: false },
    ]
    for (const [index, response] of replies.entries()) {
      assert.equal(response.status, 200)
      const payload = JSON.parse(response.body)
      assert.deepEqual(resources(payload), expected)
      assert.deepEqual(payload.resources, index === 0 ? expected : expected.toReversed())
    }
  } finally {
    clearTimeout(timer)
    if (child.pid) {
      try {
        process.kill(-child.pid, 'SIGKILL')
      } catch (error) {
        if (error.code !== 'ESRCH') throw error
      }
    }
    child.stdout.destroy()
    await closed
    process.off('SIGINT', interrupt)
    process.off('SIGTERM', interrupt)
  }
})
