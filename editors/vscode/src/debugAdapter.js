// The debug adapter for cgr: VS Code's Debug Adapter Protocol (DAP) on stdin/stdout, gdb's machine interface (MI)
// behind it. It builds the program with cgrc -g (C with #line directives, so gdb knows the .cgr lines), runs it under
// gdb and shows it in cgr terms: variables by their cgr names and values (with debug/cgr_gdb.py, loaded into gdb),
// the call stack without the frames of the runtime, stepping that skips the runtime, panics as exceptions.
'use strict';

const cp = require('child_process');
const fs = require('fs');
const os = require('os');
const path = require('path');

const WIN = process.platform === 'win32';

// log writes what happens to cgr-debug.log in the temporary folder (overwritten by every session), to find out why a
// session does not work on a machine where it cannot be watched: the requests, what gdb says, the errors.
const LOG = path.join(os.tmpdir(), 'cgr-debug.log');
try { fs.writeFileSync(LOG, new Date().toISOString() + ' cgr debug adapter, node ' + process.version + ' on ' + process.platform + '\n'); } catch { /* no log */ }
function log(what) {
  try { fs.appendFileSync(LOG, what.length > 2000 ? what.slice(0, 2000) + '...\n' : what + '\n'); } catch { /* no log */ }
}
process.on('uncaughtException', e => log('uncaught: ' + (e && e.stack || e)));

// ---------------------------------------------------------------- gdb/MI

// parseMI reads the results of an MI record: name=value,... with values "c-string", {tuple} and [list].
function parseMI(s) {
  let i = 0;
  function str() {
    let out = '';
    i++; // "
    while (i < s.length && s[i] !== '"') {
      if (s[i] === '\\') {
        i++;
        const c = s[i];
        if (c === 'n') out += '\n';
        else if (c === 't') out += '\t';
        else if (c === 'r') out += '\r';
        else if (c >= '0' && c <= '7') { // octal: bytes of UTF-8
          let o = c;
          while (o.length < 3 && s[i + 1] >= '0' && s[i + 1] <= '7') o += s[++i];
          out += String.fromCharCode(parseInt(o, 8));
        } else out += c;
      } else out += s[i];
      i++;
    }
    i++;
    return out;
  }
  function value() {
    if (s[i] === '"') return str();
    if (s[i] === '{') {
      i++;
      const o = {};
      while (s[i] !== '}') {
        const [k, v] = pair();
        o[k] = v;
        if (s[i] === ',') i++;
      }
      i++;
      return o;
    }
    if (s[i] === '[') {
      i++;
      const a = [];
      while (s[i] !== ']') {
        if (s[i] === '"' || s[i] === '{' || s[i] === '[') a.push(value());
        else a.push(pair()[1]); // [name=value, ...] (as in frame lists)
        if (s[i] === ',') i++;
      }
      i++;
      return a;
    }
    return '';
  }
  function pair() {
    const eq = s.indexOf('=', i);
    const k = s.slice(i, eq);
    i = eq + 1;
    return [k, value()];
  }
  const out = {};
  while (i < s.length) {
    const [k, v] = pair();
    if (k in out) { // the same name twice (bkpt={...},bkpt={...}): a list
      out[k] = [].concat(out[k], [v]);
    } else out[k] = v;
    if (s[i] === ',') i++;
    else break;
  }
  return out;
}

// bytes in MI strings are octal escapes of UTF-8: decode them
function utf8(s) {
  try {
    return Buffer.from(s, 'latin1').toString('utf8');
  } catch {
    return s;
  }
}

class Gdb {
  constructor(gdbPath, onAsync, onTarget, onExit) {
    this.token = 1;
    this.waiting = new Map(); // token -> {resolve, console}
    this.console = null;      // the console output of the command in progress
    this.onAsync = onAsync;
    this.proc = cp.spawn(gdbPath, ['--interpreter=mi3', '-q', '-nx'], { stdio: ['pipe', 'pipe', 'pipe'], windowsHide: true });
    this.proc.on('error', e => onExit(e));
    this.proc.on('exit', () => onExit(null));
    let buf = '';
    this.proc.stdout.setEncoding('latin1');
    this.proc.stdout.on('data', d => {
      buf += d;
      let n;
      while ((n = buf.indexOf('\n')) >= 0) {
        const line = buf.slice(0, n).replace(/\r$/, '');
        buf = buf.slice(n + 1);
        this.line(line, onTarget);
      }
    });
    this.proc.stderr.on('data', () => {});
    this.queue = Promise.resolve();
  }

  line(line, onTarget) {
    log('gdb< ' + line);
    if (line === '(gdb)' || line === '(gdb) ' || line === '') return;
    const m = /^(\d*)([\^*=~@&])(.*)$/.exec(line);
    if (!m) return;
    const [, tok, kind, rest] = m;
    if (kind === '~' || kind === '@' || kind === '&') {
      const text = utf8(parseMI('x=' + rest).x || '');
      if (kind === '~' && this.console !== null) this.console += text;
      else if (kind === '@') onTarget(text);
      return;
    }
    const comma = rest.indexOf(',');
    const cls = comma < 0 ? rest : rest.slice(0, comma);
    const results = comma < 0 ? {} : parseMI(rest.slice(comma + 1));
    if (kind === '^') {
      const w = this.waiting.get(Number(tok));
      if (w) {
        this.waiting.delete(Number(tok));
        const out = this.console || '';
        this.console = null;
        w.resolve({ cls, results, console: out });
      }
      return;
    }
    this.onAsync(kind, cls, results);
  }

  // send runs an MI command (one at a time: the console output belongs to it); {cls, results, console}
  send(cmd) {
    const p = this.queue.then(() => new Promise(resolve => {
      const t = this.token++;
      this.console = '';
      this.waiting.set(t, { resolve });
      log('gdb> ' + t + cmd);
      this.proc.stdin.write(t + cmd + '\n');
    }));
    this.queue = p.catch(() => {});
    return p;
  }

  // console runs a gdb command (CLI) and gives its output
  async consoleCmd(cmd) {
    const r = await this.send('-interpreter-exec console ' + JSON.stringify(cmd));
    if (r.cls === 'error') throw new Error(r.results.msg || 'gdb error');
    return r.console;
  }

  // json runs one of the commands of cgr_gdb.py and parses its line of JSON
  async json(cmd) {
    const out = await this.consoleCmd(cmd);
    const line = out.trim().split('\n').pop();
    const v = JSON.parse(line);
    if (v && v.error) throw new Error(v.error);
    return v;
  }

  kill() {
    try { this.proc.kill(); } catch { /* gone */ }
  }
}

// ---------------------------------------------------------------- names

// cgrFunction turns the C name of a function into its cgr name (cgr_fn_main -> main, cgr_m15_s_strings__Builder_add
// -> Builder.add); module: the module, for the standard library. The C names of a module start with its tag and __
// (s_strings__, u_lib_calc__, i_map_<hash>__; see ast.Module.Tag).
function cgrFunction(c, module) {
  let m;
  const q = s => (module ? module + '.' + s : s);
  const untag = s => s.replace(/^[a-z]_.*?__/, '');
  if ((m = /^cgr_fn_[a-z]_.*?__(.+)$/.exec(c))) return q(m[1]);
  if ((m = /^cgr_fn_(.+)$/.exec(c))) return q(m[1]);
  if ((m = /^cgr_m(\d+)_(.+)$/.exec(c))) { // method: the length of the type's C name, the type, _, the method
    const n = Number(m[1]);
    const type = untag(m[2].slice(0, n)).replace(/_g[0-9a-f]{10}$/, ''); // (an instance of a generic struct: Map_g<hash>)
    return q(type + '.' + m[2].slice(n + 1));
  }
  if ((m = /^cgr_g_(?:[a-z]_.*?__)?(.+)_[0-9a-f]{10}$/.exec(c))) return q(m[1]);
  if (/^cgr_cl_/.test(c)) return 'func literal';
  return c;
}

// ---------------------------------------------------------------- the adapter

class Adapter {
  constructor() {
    this.seq = 1;
    this.refs = new Map();      // variablesReference -> {thread, level, expr | null, path}
    this.nextRef = 1;
    this.sources = new Map();   // sourceReference -> module of the standard library
    this.nextSource = 1;
    this.bps = new Map();       // source path -> [gdb breakpoint numbers]
    this.panicBps = [];
    this.panics = true;
    this.cleanup = [];
    this.lastThread = 1;
    this.stepping = 0;          // steps through runtime code, after a step ended outside cgr code
    this.started = false;
    this.exited = false;
    let buf = Buffer.alloc(0);
    process.stdin.on('data', d => {
      buf = Buffer.concat([buf, d]);
      for (;;) {
        const head = buf.indexOf('\r\n\r\n');
        if (head < 0) break;
        const m = /Content-Length: (\d+)/i.exec(buf.slice(0, head).toString());
        const len = m ? Number(m[1]) : 0;
        if (buf.length < head + 4 + len) break;
        const msg = JSON.parse(buf.slice(head + 4, head + 4 + len).toString('utf8'));
        buf = buf.slice(head + 4 + len);
        this.dispatch(msg);
      }
    });
    process.stdin.on('end', () => this.shutdown());
    process.stdout.on('error', () => this.shutdown()); // (VS Code has gone)
  }

  write(obj) {
    obj.seq = this.seq++;
    const s = JSON.stringify(obj);
    log('dap> ' + s);
    process.stdout.write('Content-Length: ' + Buffer.byteLength(s) + '\r\n\r\n' + s);
  }

  event(event, body) {
    this.write({ type: 'event', event, body: body || {} });
  }

  output(text, category = 'console') {
    this.event('output', { category, output: text });
  }

  async dispatch(msg) {
    log('dap< ' + JSON.stringify(msg));
    if (msg.type === 'response') { // to our runInTerminal
      const w = this.reverse && this.reverse.get(msg.request_seq);
      if (w) w(msg);
      return;
    }
    if (msg.type !== 'request') return;
    const reply = (body, ok = true, message) =>
      this.write({ type: 'response', request_seq: msg.seq, command: msg.command, success: ok, body: body || {}, message });
    const fn = this['on_' + msg.command];
    if (!fn) {
      reply({}, false, 'not supported: ' + msg.command);
      return;
    }
    try {
      reply(await fn.call(this, msg.arguments || {}));
    } catch (e) {
      reply({ error: { id: 1, format: e.message, showUser: msg.command === 'launch' } },
        false, e.message);
    }
  }

  // ---------- requests

  on_initialize(args) {
    this.client = args;
    return {
      supportsConfigurationDoneRequest: true,
      supportsConditionalBreakpoints: true,
      supportsHitConditionalBreakpoints: true,
      supportsEvaluateForHovers: true,
      supportsTerminateRequest: true,
      exceptionBreakpointFilters: [{ filter: 'panic', label: 'Panics', description: 'Stop where the program panics', default: true }],
    };
  }

  async on_launch(args) {
    this.args = args;
    const program = path.resolve(args.cwd || process.cwd(), args.program || '');
    if (!program.endsWith('.cgr') || !fs.existsSync(program)) throw new Error('cgr: no program to debug (program: ' + args.program + ')');
    const cwd = args.cwd || path.dirname(program);
    if (args.noDebug) return this.launchNoDebug(args, program, cwd);
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'cgr-debug-'));
    this.cleanup.push(() => fs.rmSync(dir, { recursive: true, force: true }));
    const exe = path.join(dir, path.basename(program, '.cgr') + (WIN ? '.exe' : ''));
    // build with cgrc -g
    const cgrc = args.cgrc || 'cgrc';
    this.cgrc = cgrc;
    this.output('cgrc -g ' + path.basename(program) + '\n');
    const build = cp.spawnSync(cgrc, ['-g', '-o', exe, program], { cwd, encoding: 'utf8', windowsHide: true });
    if (build.error) throw new Error('cannot run cgrc (' + cgrc + '): ' + build.error.message + '; set cgr.compilerPath');
    if (build.status !== 0) {
      this.output(build.stderr + build.stdout, 'stderr');
      throw new Error('cgrc: the program does not compile (see the Debug Console or the Problems)');
    }
    // gdb
    const gdbPath = args.gdb || 'gdb';
    this.gdb = new Gdb(gdbPath, (k, c, r) => this.async(k, c, r), t => this.output(t, 'stdout'), e => {
      if (e) this.output('cannot start gdb (' + gdbPath + '): ' + e.message + '\n', 'stderr');
      if (!this.exited) {
        this.exited = true;
        this.event('terminated');
      }
    });
    const ok = await Promise.race([this.gdb.send('-gdb-version'), new Promise(r => setTimeout(() => r(null), 15000))]);
    if (!ok) throw new Error('gdb (' + gdbPath + ') does not answer; install gdb (on Windows the MSYS2 package mingw-w64-ucrt-x86_64-gdb) or set "gdb" in launch.json');
    await this.gdb.send('-gdb-set confirm off');
    await this.gdb.send('-gdb-set pagination off');
    await this.gdb.send('-gdb-set print thread-events off');
    await this.gdb.consoleCmd('source ' + this.gdbScript(cgrc, dir).replace(/\\/g, '/'));
    await this.gdb.consoleCmd('skip -gfi *.c');
    await this.gdb.consoleCmd('skip -gfi *.h');
    const r = await this.gdb.send('-file-exec-and-symbols ' + mi(exe));
    if (r.cls === 'error') throw new Error('gdb: ' + r.results.msg);
    await this.gdb.send('-environment-cd ' + mi(cwd));
    for (const [k, v] of Object.entries(args.env || {})) await this.gdb.consoleCmd('set environment ' + k + '=' + v);
    let progArgs = (args.args || []).map(shellQuote).join(' ');
    // where the program's input and output go
    // (on Windows the program cannot get VS Code's terminal: by default its output goes to the Debug Console through a
    // file; with externalTerminal it gets a console window of its own, which closes when it ends)
    const consoleKind = args.console || (WIN ? 'internalConsole' : 'integratedTerminal');
    let tty = null;
    if (!WIN && consoleKind === 'integratedTerminal' && this.client.supportsRunInTerminalRequest) {
      tty = await this.terminal(dir, path.basename(program));
      if (!tty) this.output('cgr: no terminal for the program; its output appears here\n');
    }
    if (WIN && consoleKind === 'externalTerminal') {
      await this.gdb.send('-gdb-set new-console on');
    } else if (tty) {
      await this.gdb.send('-inferior-tty-set ' + mi(tty));
    } else if (WIN || process.env.CGR_DAP_FILE_OUTPUT) { // gdb redirects the output into a file; the adapter reads it
      const file = path.join(dir, 'output.txt');
      fs.writeFileSync(file, '');
      progArgs += ' > "' + file + '" 2>&1 < ' + (WIN ? 'NUL' : '/dev/null');
      this.tail = { file, pos: 0 };
      const timer = setInterval(() => this.readTail(), 100);
      this.cleanup.unshift(() => clearInterval(timer));
    } else {
      const fifo = path.join(dir, 'output');
      cp.execFileSync('mkfifo', [fifo]);
      progArgs += ' > ' + shellQuote(fifo) + ' 2>&1 < /dev/null';
      const s = fs.createReadStream(fifo, { encoding: 'utf8' });
      s.on('data', d => this.output(d, 'stdout'));
      s.on('error', () => {});
      this.cleanup.push(() => s.destroy());
    }
    if (progArgs.trim()) await this.gdb.consoleCmd('set args ' + progArgs.trim()); // (as written: a Windows path keeps its \\)
    this.program = program;
    this.event('initialized');
    return {};
  }

  // gdbScript gives the gdb script that shows cgr values: the one of cgrc (cgrc gdb-script, since cgr 0.9.6), which
  // follows the C names that this cgrc generates, or else the copy in the extension.
  gdbScript(cgrc, dir) {
    const file = path.join(dir, 'cgr_gdb.py');
    const r = cp.spawnSync(cgrc, ['gdb-script', '-o', file], { encoding: 'utf8', windowsHide: true });
    if (r.status === 0 && fs.existsSync(file)) return file;
    log('cgrc gdb-script: ' + (r.error ? r.error.message : r.stderr) + '; the script of the extension is used');
    return path.join(__dirname, '..', 'debug', 'cgr_gdb.py');
  }

  // launchNoDebug is Run Without Debugging: an ordinary build (cgrc, the program next to its source, as the command
  // cgr: Run this program), which then runs in VS Code's terminal (input and output) or, without one, with its output
  // in the Debug Console. gdb is not used.
  launchNoDebug(args, program, cwd) {
    const cgrc = args.cgrc || 'cgrc';
    const exe = program.slice(0, -4) + (WIN ? '.exe' : '');
    this.output('cgrc -incremental ' + path.basename(program) + '\n');
    // (-incremental: in parts with -O2, so after a change only the modules that changed are compiled again: a few
    // seconds instead of the whole program as one C file)
    const build = cp.spawnSync(cgrc, ['-incremental', program], { cwd, encoding: 'utf8', windowsHide: true });
    if (build.error) throw new Error('cannot run cgrc (' + cgrc + '): ' + build.error.message + '; set cgr.compilerPath');
    if (build.status !== 0) {
      this.output(build.stderr + build.stdout, 'stderr');
      throw new Error('cgrc: the program does not compile (see the Debug Console or the Problems)');
    }
    this.output('built ' + exe + '\n');
    this.noDebug = { exe, cwd, args: args.args || [], env: args.env || {} };
    this.event('initialized');
    return {};
  }

  async runNoDebug() {
    const { exe, cwd, args, env } = this.noDebug;
    const kind = this.args.console || 'integratedTerminal';
    if (kind !== 'internalConsole' && this.client.supportsRunInTerminalRequest) {
      this.reverse = this.reverse || new Map();
      const seq = this.seq;
      const done = new Promise(r => this.reverse.set(seq, r));
      this.write({ type: 'request', command: 'runInTerminal', arguments: {
        kind: kind === 'externalTerminal' ? 'external' : 'integrated', title: 'cgr: ' + path.basename(exe), cwd,
        args: [exe, ...args], env } });
      const resp = await Promise.race([done, new Promise(r => setTimeout(() => r(null), 15000))]);
      if (resp && resp.success) {
        this.output('the program runs in the terminal\n');
        this.finish(null); // (the session ends; the program goes on in the terminal)
        return;
      }
      this.output('no terminal for the program (' + (resp ? resp.message : 'no answer') + '); its output appears here\n');
    }
    const p = cp.spawn(exe, args, { cwd, env: { ...process.env, ...env }, stdio: ['ignore', 'pipe', 'pipe'], windowsHide: true });
    p.stdout.setEncoding('utf8');
    p.stderr.setEncoding('utf8');
    p.stdout.on('data', d => this.output(d, 'stdout'));
    p.stderr.on('data', d => this.output(d, 'stderr'));
    p.on('error', e => { this.output('cannot start ' + exe + ': ' + e.message + '\n', 'stderr'); this.finish(1); });
    p.on('close', code => {
      this.output('\nthe program ended with exit code ' + code + '\n');
      this.finish(code === null ? 1 : code);
    });
    this.child = p;
  }

  // readTail passes on what the program wrote into its output file since the last time
  readTail() {
    const t = this.tail;
    if (!t) return;
    try {
      const size = fs.statSync(t.file).size;
      if (size <= t.pos) return;
      const fd = fs.openSync(t.file, 'r');
      const buf = Buffer.alloc(size - t.pos);
      fs.readSync(fd, buf, 0, buf.length, t.pos);
      fs.closeSync(fd);
      t.pos = size;
      this.output(buf.toString('utf8'), 'stdout');
    } catch { /* not there yet */ }
  }

  // terminal starts a shell in VS Code's terminal that only shows the tty it has; the program gets that tty
  async terminal(dir, name) {
    const ttyFile = path.join(dir, 'tty');
    const alive = path.join(dir, 'alive');
    fs.writeFileSync(alive, '');
    const script = 'tty > ' + shellQuote(ttyFile) + '; clear; while [ -e ' + shellQuote(alive) + ' ]; do sleep 0.3; done';
    this.reverse = this.reverse || new Map();
    const seq = this.seq;
    const done = new Promise(r => this.reverse.set(seq, r));
    this.write({ type: 'request', command: 'runInTerminal', arguments: { kind: 'integrated', title: 'cgr: ' + name, args: ['/bin/sh', '-c', script] } });
    const resp = await Promise.race([done, new Promise(r => setTimeout(() => r(null), 10000))]);
    this.cleanup.push(() => fs.rmSync(alive, { force: true }));
    if (!resp || !resp.success) return null;
    for (let i = 0; i < 100; i++) {
      if (fs.existsSync(ttyFile)) {
        const t = fs.readFileSync(ttyFile, 'utf8').trim();
        if (t.startsWith('/dev/')) return t;
      }
      await new Promise(r => setTimeout(r, 50));
    }
    return null;
  }

  async on_setBreakpoints(args) {
    if (this.noDebug) return { breakpoints: (args.breakpoints || []).map(b => ({ verified: false, line: b.line, message: 'Run Without Debugging' })) };
    const file = args.source.path;
    if (!file) return { breakpoints: [] };
    for (const n of this.bps.get(file) || []) await this.gdb.send('-break-delete ' + n);
    const numbers = [];
    const out = [];
    for (const b of args.breakpoints || []) {
      const where = file.replace(/\\/g, '/') + ':' + b.line;
      let opts = '-f ';
      if (b.condition) {
        try {
          const c = await this.gdb.json('cgr-cond ' + where + ' ' + b.condition);
          opts += '-c ' + mi(c.c) + ' ';
        } catch (e) {
          out.push({ verified: false, line: b.line, message: 'condition: ' + e.message });
          continue;
        }
      }
      if (b.hitCondition && /^\d+$/.test(b.hitCondition.trim())) opts += '-i ' + (Number(b.hitCondition) - 1) + ' ';
      const r = await this.gdb.send('-break-insert ' + opts + mi(where));
      if (r.cls === 'error') {
        out.push({ verified: false, line: b.line, message: r.results.msg });
        continue;
      }
      const bk = Array.isArray(r.results.bkpt) ? r.results.bkpt[0] : r.results.bkpt;
      numbers.push(bk.number);
      const pending = bk.pending !== undefined || bk.addr === '<PENDING>';
      let line = Number(bk.line) || b.line;
      if (!bk.line && Array.isArray(bk.locations) && bk.locations[0]) line = Number(bk.locations[0].line) || b.line;
      out.push({ id: Number(bk.number), verified: !pending, line });
    }
    this.bps.set(file, numbers);
    return { breakpoints: out };
  }

  async on_setExceptionBreakpoints(args) {
    if (this.noDebug) return {};
    this.panics = (args.filters || []).includes('panic');
    for (const n of this.panicBps) await this.gdb.send('-break-delete ' + n);
    this.panicBps = [];
    if (this.panics) {
      for (const f of ['cgr_panic', 'cgr_panic_str']) {
        const r = await this.gdb.send('-break-insert -f ' + f);
        if (r.cls !== 'error') {
          const bk = Array.isArray(r.results.bkpt) ? r.results.bkpt[0] : r.results.bkpt;
          this.panicBps.push(bk.number);
        }
      }
    }
    return {};
  }

  async on_configurationDone() {
    if (this.noDebug) {
      this.runNoDebug();
      return {};
    }
    if (this.args.stopOnEntry) await this.gdb.send('-break-insert -t cgr_fn_main');
    const r = await this.gdb.send('-exec-run');
    if (r.cls === 'error') {
      this.output('gdb: ' + r.results.msg + '\n', 'stderr');
      this.finish(1);
    }
    this.started = true;
    return {};
  }

  async on_threads() {
    if (this.noDebug) return { threads: [{ id: 1, name: 'main' }] };
    if (!this.gdb || this.exited) return { threads: [] };
    const r = await this.gdb.send('-thread-info');
    const threads = (r.results.threads || []).map((t, i) => ({
      id: Number(t.id),
      name: i === 0 ? 'main' : 'worker ' + (t.name || t['target-id'] || t.id),
    }));
    return { threads: threads.length ? threads : [{ id: 1, name: 'main' }] };
  }

  async on_stackTrace(args) {
    const r = await this.gdb.send('-stack-list-frames --thread ' + args.threadId);
    if (r.cls === 'error') return { stackFrames: [], totalFrames: 0 };
    const frames = [];
    let all = r.results.stack || [];
    if (!Array.isArray(all)) all = [all];
    for (const f of all) {
      const fr = f.frame || f;
      const file = (fr.file || '').replace(/\\/g, '/');
      if (!file.endsWith('.cgr')) continue;
      const level = Number(fr.level);
      const id = args.threadId * 10000 + level;
      let source;
      let module = '';
      const std = /(^|\/)std\/([\w/]+)\.cgr$/.exec(file);
      if (std && !(fr.fullname && fs.existsSync(fr.fullname))) {
        module = std[2];
        source = { name: module + '.cgr', sourceReference: this.sourceRef(module), presentationHint: 'deemphasize', origin: 'standard library' };
      } else if (fr.fullname && fs.existsSync(fr.fullname)) {
        source = { name: path.basename(fr.fullname), path: fr.fullname };
      } else {
        source = { name: path.basename(file), presentationHint: 'deemphasize' };
      }
      frames.push({ id, name: cgrFunction(fr.func || '?', module), source, line: Number(fr.line) || 0, column: 1 });
    }
    if (frames.length === 0 && all.length) { // stopped in the runtime only (paused while waiting, ...)
      const fr = all[0].frame || all[0];
      frames.push({ id: args.threadId * 10000 + Number(fr.level), name: '(runtime) ' + (fr.func || '?'), line: 0, column: 0, presentationHint: 'subtle' });
    }
    return { stackFrames: frames, totalFrames: frames.length };
  }

  sourceRef(module) {
    for (const [k, v] of this.sources) if (v === module) return k;
    const n = this.nextSource++;
    this.sources.set(n, module);
    return n;
  }

  on_source(args) {
    const module = this.sources.get(args.sourceReference);
    if (!module) throw new Error('no such source');
    const r = cp.spawnSync(this.cgrc, ['doc', '-raw', module], { encoding: 'utf8' });
    return { content: r.status === 0 ? r.stdout : '// the source of ' + module + ' is not available (cgrc doc -raw)\n', mimeType: 'text/x-cgr' };
  }

  async select(frameId) {
    const thread = Math.floor(frameId / 10000);
    const level = frameId % 10000;
    await this.gdb.send('-thread-select ' + thread);
    await this.gdb.send('-stack-select-frame ' + level);
    return { thread, level };
  }

  on_scopes(args) {
    const ref = this.newRef({ frameId: args.frameId, expr: null, path: '' });
    return { scopes: [{ name: 'Locals', variablesReference: ref, expensive: false }] };
  }

  newRef(v) {
    const n = this.nextRef++;
    this.refs.set(n, v);
    return n;
  }

  async on_variables(args) {
    const v = this.refs.get(args.variablesReference);
    if (!v) return { variables: [] };
    await this.select(v.frameId);
    let items;
    try {
      items = v.expr === null ? await this.gdb.json('cgr-locals') : await this.gdb.json('cgr-children ' + v.expr);
    } catch (e) {
      return { variables: [{ name: '(error)', value: e.message, variablesReference: 0 }] };
    }
    return {
      variables: items.map(it => {
        const p = v.expr === null ? it.name : it.name.startsWith('[') ? v.path + it.name : v.path + '.' + it.name;
        return {
          name: it.name,
          value: it.value,
          type: it.type,
          evaluateName: p,
          variablesReference: it.expandable ? this.newRef({ frameId: v.frameId, expr: it.expr, path: p }) : 0,
        };
      }),
    };
  }

  async on_evaluate(args) {
    if (args.frameId === undefined) throw new Error('no frame');
    await this.select(args.frameId);
    const text = args.expression.trim();
    if (args.context === 'repl' && text.startsWith('-gdb ')) { // a gdb command, for what cgr cannot show
      return { result: await this.gdb.consoleCmd(text.slice(5)), variablesReference: 0 };
    }
    const it = await this.gdb.json('cgr-eval ' + text);
    return {
      result: it.value,
      type: it.type,
      variablesReference: it.expandable ? this.newRef({ frameId: args.frameId, expr: it.expr, path: text }) : 0,
    };
  }

  async resume(cmd, thread) {
    this.refs.clear();
    const r = await this.gdb.send(cmd + (thread ? ' --thread ' + thread : ''));
    if (r.cls === 'error') throw new Error(r.results.msg);
    return {};
  }

  on_continue(a) { this.stepping = 0; return this.resume('-exec-continue').then(() => ({ allThreadsContinued: true })); }
  on_next(a) { this.stepping = 0; return this.resume('-exec-next', a.threadId); }
  on_stepIn(a) { this.stepping = 0; return this.resume('-exec-step', a.threadId); }
  on_stepOut(a) { this.stepping = 0; return this.resume('-exec-finish', a.threadId); }
  async on_pause() {
    if (WIN) await this.gdb.consoleCmd('interrupt');
    else await this.gdb.send('-exec-interrupt');
    return {};
  }

  async on_terminate() {
    if (this.child) this.child.kill();
    if (this.gdb && !this.exited) await this.gdb.send('-exec-abort').catch(() => {});
    this.finish(null);
    return {};
  }

  async on_disconnect() {
    if (this.gdb) {
      this.gdb.send('-gdb-exit').catch(() => {});
      setTimeout(() => this.gdb.kill(), 500);
    }
    this.shutdown();
    return {};
  }

  // ---------- what gdb reports

  async async(kind, cls, r) {
    if (kind !== '*' || cls !== 'stopped') return;
    const reason = r.reason || '';
    if (reason.startsWith('exited')) {
      const code = reason === 'exited-normally' ? 0 : parseInt(r['exit-code'] || '0', 8); // (gdb writes it in octal)
      this.readTail();
      this.output('\nthe program ended with exit code ' + code + '\n');
      this.finish(code);
      return;
    }
    const thread = Number(r['thread-id'] || this.lastThread);
    this.lastThread = thread;
    const frameFile = ((r.frame && r.frame.file) || '').replace(/\\/g, '/');
    const inCgr = frameFile.endsWith('.cgr');
    let dap = 'pause';
    let text;
    if (reason === 'breakpoint-hit') {
      if (this.panicBps.includes(r.bkptno)) {
        dap = 'exception';
        try {
          text = 'panic: ' + (await this.gdb.json('cgr-panic')).message;
        } catch {
          text = 'panic';
        }
      } else dap = 'breakpoint';
    } else if (reason === 'end-stepping-range' || reason === 'function-finished') {
      if (!inCgr && this.stepping < 20) { // ended in the runtime: go on to the next cgr line (or the end)
        this.stepping++;
        const st = await this.gdb.send('-stack-list-frames --thread ' + thread);
        let all = st.results.stack || [];
        if (!Array.isArray(all)) all = [all];
        const cgr = all.some(f => ((f.frame || f).file || '').endsWith('.cgr'));
        await this.gdb.send(cgr ? '-exec-finish' : '-exec-continue');
        return;
      }
      dap = 'step';
    } else if (reason === 'signal-received') {
      const sig = r['signal-name'] || '';
      if (sig === 'SIGINT' || sig === 'SIGTRAP') dap = 'pause';
      else {
        dap = 'exception';
        text = sig + ' (' + (r['signal-meaning'] || '') + ')';
      }
    }
    this.stepping = 0;
    this.event('stopped', { reason: dap, threadId: thread, allThreadsStopped: true, text, description: text });
  }

  finish(code) {
    if (this.exited) return;
    this.exited = true;
    if (code !== null) this.event('exited', { exitCode: code });
    this.event('terminated');
  }

  shutdown() {
    for (const f of this.cleanup.splice(0)) {
      try { f(); } catch { /* already gone */ }
    }
    if (this.gdb) setTimeout(() => this.gdb.kill(), 500);
    setTimeout(() => process.exit(0), 600);
  }
}

// mi quotes a string for MI
function mi(s) {
  return '"' + String(s).replace(/\\/g, '\\\\').replace(/"/g, '\\"') + '"';
}

// shellQuote quotes an argument for the shell gdb starts the program with
function shellQuote(s) {
  if (WIN) return /[\s"]/.test(s) ? '"' + s.replace(/"/g, '\\"') + '"' : s;
  return /^[\w@%+=:,./-]+$/.test(s) ? s : "'" + s.replace(/'/g, "'\\''") + "'";
}

module.exports = { parseMI, cgrFunction };
// VS Code does not run this file directly but loads it from a starter of its own (so require.main is not this
// module): the adapter always starts, unless a test only wants the functions above.
if (!process.env.CGR_DAP_NO_START) new Adapter();
