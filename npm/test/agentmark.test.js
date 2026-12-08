'use strict'

const assert = require('node:assert/strict')
const { spawn, spawnSync } = require('node:child_process')
const crypto = require('node:crypto')
const fs = require('node:fs')
const http = require('node:http')
const os = require('node:os')
const path = require('node:path')
const { after, before, describe, it } = require('node:test')

const { archiveName, cacheRoot, ensureBinary, releaseDownloadURL, releaseTarget, tarCommand, RELEASES_URL } = require('../lib/agentmark.js')

const VERSION = '9.8.7'
const PACKAGE_DIR = path.join(__dirname, '..')
const FAKE_BINARY = '#!/bin/sh\necho "fake agentmark $*"\nexit 3\n'
const posixOnly = { skip: process.platform === 'win32' && 'the fake release binary is a POSIX shell script' }

function sha256(content) {
  return crypto.createHash('sha256').update(content).digest('hex')
}

function fakeArchive(workdir, target) {
  const source = fs.mkdtempSync(path.join(workdir, 'archive-'))
  fs.writeFileSync(path.join(source, target.binary), FAKE_BINARY, { mode: 0o755 })
  const archive = path.join(workdir, archiveName(VERSION, target))
  const result = spawnSync('tar', ['-czf', archive, '-C', source, target.binary])
  assert.equal(result.status, 0, String(result.stderr))
  return fs.readFileSync(archive)
}

function startReleaseServer(assets) {
  const requests = []
  const server = http.createServer((request, response) => {
    requests.push(request.url)
    if (request.url.startsWith('/redirect/')) {
      response.writeHead(302, { Location: request.url.slice('/redirect'.length) })
      response.end()
      return
    }
    const content = assets.get(request.url)
    if (content === undefined) {
      response.writeHead(404)
      response.end()
      return
    }
    response.writeHead(200)
    response.end(content)
  })
  return new Promise((resolve) => {
    server.listen(0, '127.0.0.1', () => {
      resolve({ server, requests, base: `http://127.0.0.1:${server.address().port}` })
    })
  })
}

function installedPackage(workdir) {
  const copy = path.join(workdir, 'package')
  fs.cpSync(path.join(PACKAGE_DIR, 'bin'), path.join(copy, 'bin'), { recursive: true })
  fs.cpSync(path.join(PACKAGE_DIR, 'lib'), path.join(copy, 'lib'), { recursive: true })
  const manifest = JSON.parse(fs.readFileSync(path.join(PACKAGE_DIR, 'package.json'), 'utf8'))
  fs.writeFileSync(path.join(copy, 'package.json'), JSON.stringify({ ...manifest, version: VERSION }))
  return path.join(copy, 'bin', 'agentmark.js')
}

function runWrapper(entry, home, base, args) {
  return new Promise((resolve) => {
    const child = spawn(process.execPath, [entry, ...args], {
      env: {
        PATH: process.env.PATH,
        HOME: home,
        XDG_CACHE_HOME: path.join(home, '.cache'),
        LOCALAPPDATA: path.join(home, 'AppData', 'Local'),
        AGENTMARK_DOWNLOAD_BASE: base,
      },
    })
    let output = ''
    child.stdout.on('data', (chunk) => (output += chunk))
    child.stderr.on('data', (chunk) => (output += chunk))
    child.on('close', (code) => resolve({ code, output }))
  })
}

describe('release target', () => {
  it('maps node platforms to goreleaser archives', () => {
    assert.equal(archiveName('1.2.3', releaseTarget('linux', 'x64')), 'agentmark_1.2.3_linux_amd64.tar.gz')
    assert.equal(archiveName('1.2.3', releaseTarget('linux', 'arm64')), 'agentmark_1.2.3_linux_arm64.tar.gz')
    assert.equal(archiveName('1.2.3', releaseTarget('darwin', 'x64')), 'agentmark_1.2.3_darwin_amd64.tar.gz')
    assert.equal(archiveName('1.2.3', releaseTarget('darwin', 'arm64')), 'agentmark_1.2.3_darwin_arm64.tar.gz')
    assert.equal(archiveName('1.2.3', releaseTarget('win32', 'x64')), 'agentmark_1.2.3_windows_amd64.zip')
    assert.equal(releaseTarget('win32', 'x64').binary, 'agentmark.exe')
  })

  for (const [platform, arch] of [['freebsd', 'x64'], ['linux', 'ia32'], ['win32', 'arm64']]) {
    it(`refuses ${platform}/${arch} with the releases link`, () => {
      assert.throws(() => releaseTarget(platform, arch), (error) => {
        assert.match(error.message, new RegExp(`unsupported platform ${platform}/${arch}`))
        assert.ok(error.message.includes(RELEASES_URL))
        return true
      })
    })
  }

  it('downloads from the GitHub release of the package version unless AGENTMARK_DOWNLOAD_BASE is set', () => {
    assert.equal(
      releaseDownloadURL({}, '1.2.3', 'checksums.txt'),
      'https://github.com/Barney241/agentmark/releases/download/v1.2.3/checksums.txt',
    )
    assert.equal(releaseDownloadURL({ AGENTMARK_DOWNLOAD_BASE: 'http://127.0.0.1:9/' }, '1.2.3', 'x.tar.gz'), 'http://127.0.0.1:9/v1.2.3/x.tar.gz')
  })

  it('unpacks with the Windows tar so a GNU tar earlier on PATH cannot break the zip', () => {
    assert.equal(tarCommand('win32', { SystemRoot: 'D:\\Win' }), 'D:\\Win\\System32\\tar.exe')
    assert.equal(tarCommand('win32', {}), 'C:\\Windows\\System32\\tar.exe')
    assert.equal(tarCommand('linux', { SystemRoot: 'D:\\Win' }), 'tar')
    assert.equal(tarCommand('darwin', {}), 'tar')
  })

  it('caches under the platform cache directory', () => {
    assert.equal(cacheRoot('linux', { XDG_CACHE_HOME: '/xdg' }, '/home/ada'), '/xdg')
    assert.equal(cacheRoot('linux', {}, '/home/ada'), path.join('/home/ada', '.cache'))
    assert.equal(cacheRoot('darwin', { XDG_CACHE_HOME: '/xdg' }, '/Users/ada'), path.join('/Users/ada', 'Library', 'Caches'))
    assert.equal(cacheRoot('win32', { LOCALAPPDATA: 'C:\\Users\\ada\\AppData\\Local' }, 'C:\\Users\\ada'), 'C:\\Users\\ada\\AppData\\Local')
  })
})

describe('wrapper against a fake release', posixOnly, () => {
  const target = process.platform === 'win32' ? null : releaseTarget(process.platform, process.arch)
  let workdir
  let good
  let bad

  before(async () => {
    workdir = fs.mkdtempSync(path.join(os.tmpdir(), 'agentmark-npm-'))
    const archive = fakeArchive(workdir, target)
    const name = archiveName(VERSION, target)
    good = await startReleaseServer(new Map([
      [`/v${VERSION}/${name}`, archive],
      [`/v${VERSION}/checksums.txt`, `${sha256(archive)}  ${name}\n${sha256('other')}  agentmark_${VERSION}_other.tar.gz\n`],
    ]))
    bad = await startReleaseServer(new Map([
      [`/v${VERSION}/${name}`, archive],
      [`/v${VERSION}/checksums.txt`, `${sha256('tampered')}  ${name}\n`],
    ]))
  })

  after(() => {
    good.server.close()
    bad.server.close()
    fs.rmSync(workdir, { recursive: true, force: true })
  })

  it('downloads, verifies, caches and runs the release binary with the exit code and args passed through', async () => {
    const home = fs.mkdtempSync(path.join(workdir, 'home-'))
    const entry = installedPackage(fs.mkdtempSync(path.join(workdir, 'pkg-')))
    const first = await runWrapper(entry, home, good.base, ['join', '--server', 'https://am.example.com', 'BRNO-7K2Q'])
    assert.equal(first.code, 3, first.output)
    assert.match(first.output, /fake agentmark join --server https:\/\/am\.example\.com BRNO-7K2Q/)
    const cached = path.join(cacheRoot(process.platform, { XDG_CACHE_HOME: path.join(home, '.cache') }, home), 'agentmark', VERSION, target.binary)
    assert.equal(fs.readFileSync(cached, 'utf8'), FAKE_BINARY)
    const downloads = good.requests.length
    const second = await runWrapper(entry, home, good.base, ['--version'])
    assert.equal(second.code, 3, second.output)
    assert.match(second.output, /fake agentmark --version/)
    assert.equal(good.requests.length, downloads, 'the cached binary is reused without downloading')
  })

  it('aborts on a checksum mismatch and caches nothing', async () => {
    const home = fs.mkdtempSync(path.join(workdir, 'home-'))
    const entry = installedPackage(fs.mkdtempSync(path.join(workdir, 'pkg-')))
    const run = await runWrapper(entry, home, bad.base, ['status'])
    assert.notEqual(run.code, 0)
    assert.match(run.output, /checksum mismatch for agentmark_9\.8\.7_/)
    assert.doesNotMatch(run.output, /fake agentmark/)
    const versionDir = path.join(cacheRoot(process.platform, { XDG_CACHE_HOME: path.join(home, '.cache') }, home), 'agentmark', VERSION)
    assert.deepEqual(fs.existsSync(versionDir) ? fs.readdirSync(versionDir) : [], [])
  })

  it('lets two first runs at once both succeed with one intact cached binary', async () => {
    const home = fs.mkdtempSync(path.join(workdir, 'home-'))
    const entry = installedPackage(fs.mkdtempSync(path.join(workdir, 'pkg-')))
    const runs = await Promise.all([
      runWrapper(entry, home, good.base, ['status']),
      runWrapper(entry, home, good.base, ['status']),
    ])
    for (const run of runs) {
      assert.equal(run.code, 3, run.output)
      assert.match(run.output, /fake agentmark status/)
    }
    const versionDir = path.join(cacheRoot(process.platform, { XDG_CACHE_HOME: path.join(home, '.cache') }, home), 'agentmark', VERSION)
    assert.deepEqual(fs.readdirSync(versionDir), [target.binary])
    assert.equal(fs.readFileSync(path.join(versionDir, target.binary), 'utf8'), FAKE_BINARY)
  })

  it('fails clearly when the release has no such version', async () => {
    const home = fs.mkdtempSync(path.join(workdir, 'home-'))
    await assert.rejects(
      ensureBinary({ version: '0.0.1', platform: process.platform, arch: process.arch, env: { AGENTMARK_DOWNLOAD_BASE: good.base }, home }),
      /HTTP 404/,
    )
  })

  it('follows redirects like the GitHub release download does', async () => {
    const home = fs.mkdtempSync(path.join(workdir, 'home-'))
    const binary = await ensureBinary({ version: VERSION, platform: process.platform, arch: process.arch, env: { AGENTMARK_DOWNLOAD_BASE: `${good.base}/redirect`, XDG_CACHE_HOME: path.join(home, '.cache') }, home })
    assert.equal(fs.readFileSync(binary, 'utf8'), FAKE_BINARY)
  })
})
