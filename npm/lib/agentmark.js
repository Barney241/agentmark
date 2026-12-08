'use strict'

const { spawn, spawnSync } = require('node:child_process')
const crypto = require('node:crypto')
const fs = require('node:fs')
const http = require('node:http')
const https = require('node:https')
const os = require('node:os')
const path = require('node:path')

const RELEASES_URL = 'https://github.com/Barney241/agentmark/releases'
const GO_OS = { linux: 'linux', darwin: 'darwin', win32: 'windows' }
const GO_ARCH = { x64: 'amd64', arm64: 'arm64' }
const MAX_REDIRECTS = 5
const DOWNLOAD_TIMEOUT_MS = 60000

function releaseTarget(platform, arch) {
  const goos = GO_OS[platform]
  const goarch = GO_ARCH[arch]
  if (!goos || !goarch || (goos === 'windows' && goarch !== 'amd64')) {
    throw new Error(`unsupported platform ${platform}/${arch}; see ${RELEASES_URL} for the available binaries`)
  }
  const windows = goos === 'windows'
  return {
    goos,
    goarch,
    extension: windows ? 'zip' : 'tar.gz',
    binary: windows ? 'agentmark.exe' : 'agentmark',
  }
}

function archiveName(version, target) {
  return `agentmark_${version}_${target.goos}_${target.goarch}.${target.extension}`
}

function releaseDownloadURL(env, version, asset) {
  const base = (env.AGENTMARK_DOWNLOAD_BASE || `${RELEASES_URL}/download`).replace(/\/+$/, '')
  return `${base}/v${version}/${asset}`
}

function cacheRoot(platform, env, home) {
  if (platform === 'win32') {
    return env.LOCALAPPDATA || path.join(home, 'AppData', 'Local')
  }
  if (platform === 'darwin') {
    return path.join(home, 'Library', 'Caches')
  }
  return env.XDG_CACHE_HOME || path.join(home, '.cache')
}

function download(url, redirectsLeft = MAX_REDIRECTS) {
  const client = url.startsWith('https:') ? https : http
  return new Promise((resolve, reject) => {
    const request = client.get(url, { headers: { 'User-Agent': 'agentmark-npm' } }, (response) => {
      const { statusCode, headers } = response
      if (statusCode >= 300 && statusCode < 400 && headers.location) {
        response.resume()
        if (redirectsLeft === 0) {
          reject(new Error(`download ${url} failed: too many redirects`))
          return
        }
        resolve(download(new URL(headers.location, url).toString(), redirectsLeft - 1))
        return
      }
      if (statusCode !== 200) {
        response.resume()
        reject(new Error(`download ${url} failed: HTTP ${statusCode}`))
        return
      }
      const chunks = []
      response.on('data', (chunk) => chunks.push(chunk))
      response.on('end', () => resolve(Buffer.concat(chunks)))
      response.on('error', (error) => reject(new Error(`download ${url} failed: ${error.message}`)))
    })
    request.setTimeout(DOWNLOAD_TIMEOUT_MS, () => {
      request.destroy(new Error(`no response for ${DOWNLOAD_TIMEOUT_MS / 1000}s; behind a proxy, use the install script from your agentmark server instead`))
    })
    request.on('error', (error) => reject(new Error(`download ${url} failed: ${error.message}`)))
  })
}

function expectedChecksum(checksums, archive) {
  for (const line of checksums.split('\n')) {
    const [sum, name] = line.trim().split(/\s+/)
    if (name === archive || name === `*${archive}`) {
      return sum.toLowerCase()
    }
  }
  throw new Error(`${archive} is not listed in checksums.txt`)
}

function verifyChecksum(content, checksums, archive) {
  const expected = expectedChecksum(checksums, archive)
  const actual = crypto.createHash('sha256').update(content).digest('hex')
  if (actual !== expected) {
    throw new Error(`checksum mismatch for ${archive}: expected ${expected}, got ${actual}`)
  }
}

function tarCommand(platform, env) {
  if (platform === 'win32') {
    return path.win32.join(env.SystemRoot || 'C:\\Windows', 'System32', 'tar.exe')
  }
  return 'tar'
}

function extract(directory, archive, tar) {
  const result = spawnSync(tar, ['-xf', archive], { cwd: directory, encoding: 'utf8' })
  if (result.error) {
    throw new Error(`cannot run tar to unpack ${archive}: ${result.error.message}`)
  }
  if (result.status !== 0) {
    throw new Error(`tar could not unpack ${archive}: ${result.stderr.trim()}`)
  }
}

async function ensureBinary({ version, platform, arch, env, home, log = () => {} }) {
  const target = releaseTarget(platform, arch)
  const versionDir = path.join(cacheRoot(platform, env, home), 'agentmark', version)
  const binary = path.join(versionDir, target.binary)
  if (fs.existsSync(binary)) {
    return binary
  }
  const archive = archiveName(version, target)
  log(`Downloading ${archive} (v${version})`)
  const [content, checksums] = await Promise.all([
    download(releaseDownloadURL(env, version, archive)),
    download(releaseDownloadURL(env, version, 'checksums.txt')),
  ])
  verifyChecksum(content, checksums.toString('utf8'), archive)
  fs.mkdirSync(versionDir, { recursive: true })
  const staging = fs.mkdtempSync(path.join(versionDir, '.download-'))
  try {
    fs.writeFileSync(path.join(staging, archive), content)
    extract(staging, archive, tarCommand(platform, env))
    const unpacked = path.join(staging, target.binary)
    if (!fs.existsSync(unpacked)) {
      throw new Error(`${archive} does not contain ${target.binary}`)
    }
    fs.chmodSync(unpacked, 0o755)
    moveIntoCache(unpacked, binary)
  } finally {
    fs.rmSync(staging, { recursive: true, force: true })
  }
  return binary
}

function moveIntoCache(unpacked, binary) {
  try {
    fs.renameSync(unpacked, binary)
  } catch (error) {
    if (!fs.existsSync(binary)) {
      throw error
    }
  }
}

function packageVersion() {
  return require('../package.json').version
}

function runBinary(binary, args) {
  const child = spawn(binary, args, { stdio: 'inherit' })
  const forward = (signal) => child.kill(signal)
  process.on('SIGINT', () => {})
  process.on('SIGTERM', forward)
  process.on('SIGHUP', forward)
  child.on('error', (error) => {
    process.stderr.write(`agentmark: cannot run ${binary}: ${error.message}\n`)
    process.exit(1)
  })
  child.on('exit', (code, signal) => {
    if (signal) {
      process.removeAllListeners(signal)
      process.kill(process.pid, signal)
      return
    }
    process.exit(code)
  })
}

async function main(args) {
  let binary
  try {
    binary = await ensureBinary({
      version: packageVersion(),
      platform: process.platform,
      arch: process.arch,
      env: process.env,
      home: os.homedir(),
      log: (line) => process.stderr.write(`${line}\n`),
    })
  } catch (error) {
    process.stderr.write(`agentmark: ${error.message}\n`)
    process.exit(1)
  }
  runBinary(binary, args)
}

module.exports = { releaseTarget, archiveName, releaseDownloadURL, cacheRoot, tarCommand, ensureBinary, main, RELEASES_URL }
