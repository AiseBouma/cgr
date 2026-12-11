// The debug adapter against gdb, as VS Code drives it: node test/debug.test.js [cgrc] (needs gdb and a C compiler).
// It debugs a small program: a breakpoint, the stack, variables as cgr values, expanding them, hovering, stepping in
// and out, a conditional breakpoint, a panic as an exception, the source of the standard library, and the end.
'use strict';

const assert = require('assert');
const cp = require('child_process');
const fs = require('fs');
const os = require('os');
const path = require('path');

const cgrc = process.argv[2] || process.env.CGRC || 'cgrc';
if (cp.spawnSync('gdb', ['--version']).status !== 0) {
  console.log('debug test skipped: no gdb');
  process.exit(0);
}

class Client {
  constructor() {
    this.seq = 1;
    this.pending = new Map();
    this.events = [];
    this.waiters = [];
    // as VS Code does: a small starter that loads the adapter with require (so require.main is not the adapter)
    const adapter = process.env.CGR_ADAPTER || path.join(__dirname, '..', 'src', 'debugAdapter.js');
    this.proc = cp.spawn(process.execPath, ['-e', 'require(' + JSON.stringify(adapter) + ')'], { stdio: ['pipe', 'pipe', 'inherit'] });
    let buf = Buffer.alloc(0);
    this.proc.stdout.on('data', d => {
      buf = Buffer.concat([buf, d]);
      for (;;) {
        const head = buf.indexOf('\r\n\r\n');
        if (head < 0) break;
        const len = Number(/Content-Length: (\d+)/.exec(buf.slice(0, head).toString())[1]);
        if (buf.length < head + 4 + len) break;
        const msg = JSON.parse(buf.slice(head + 4, head + 4 + len).toString());
        buf = buf.slice(head + 4 + len);
        if (msg.type === 'request' && msg.command === 'runInTerminal') { // as VS Code: a terminal (here a pty of script)
          const cmd = msg.arguments.args.map(a => "'" + a.replace(/'/g, "'\\''") + "'").join(' ');
          this.term = cp.spawn('script', ['-qfec', cmd, '/dev/null'], { stdio: ['pipe', 'pipe', 'inherit'] });
          this.termOut = '';
          this.term.stdout.on('data', d => (this.termOut += d));
          const r = JSON.stringify({ seq: this.seq++, type: 'response', request_seq: msg.seq, command: 'runInTerminal', success: true, body: {} });
          this.proc.stdin.write('Content-Length: ' + Buffer.byteLength(r) + '\r\n\r\n' + r);
        } else if (msg.type === 'response') {
          const p = this.pending.get(msg.request_seq);
          this.pending.delete(msg.request_seq);
          p(msg);
        } else if (msg.type === 'event') {
          this.events.push(msg);
          this.waiters = this.waiters.filter(w => !w(msg));
        }
      }
    });
  }

  request(command, args) {
    const seq = this.seq++;
    const s = JSON.stringify({ seq, type: 'request', command, arguments: args });
    this.proc.stdin.write('Content-Length: ' + Buffer.byteLength(s) + '\r\n\r\n' + s);
    return new Promise((resolve, reject) => this.pending.set(seq, r => (r.success ? resolve(r.body) : reject(new Error(r.message)))));
  }

  // waitEvent waits for the next event of this name (from now on)
  waitEvent(name, ms = 60000) {
    return new Promise((resolve, reject) => {
      const t = setTimeout(() => reject(new Error('no ' + name + ' event; output: ' + this.outputText())), ms);
      this.waiters.push(e => {
        if (e.event !== name) return false;
        clearTimeout(t);
        resolve(e.body);
        return true;
      });
    });
  }

  outputText() {
    return this.events.filter(e => e.event === 'output').map(e => e.body.output).join('');
  }
}

const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'cgr-debugtest-'));
const prog = path.join(dir, 'prog.cgr');
fs.writeFileSync(prog, `type Point struct {
	x    int
	name string
	tags []string
}

type Shape enum {
	Circle(r float)
	Rect(w float, h float)
}

func (p Point) scale(f int) int {
	y := p.x * f
	return y
}

func main() {
	p := Point{x: 3, name: "ann", tags: []string{"a", "b"}}
	m := map<string, int>{"one": 1, "gone": 0, "two": 2}; m.delete("gone")
	o := Some(5); st := set<string>{"x", "gone", "y"}; st.delete("gone"); qs := set<Q>{Q{x: 1, y: 2}}
	var r Result<int, string> = Err("bad")
	sh := Shape.Rect(1.0, 2.5)
	n := 1
	inc := func() int {
		n++
		return n
	}
	total := 0
	for i := 0; i < 5; i++ {
		total += i
	}
	pair := (total, "ten")
	println(p.scale(2), m.len(), o, r, sh, inc(), total, pair.1)
	a := []int{1}
	println(a[n], qs)
}

type Q primitive {
	x, y int
}
`);

async function main() {
  const c = new Client();
  await c.request('initialize', { adapterID: 'cgr', supportsRunInTerminalRequest: false });
  const initialized = c.waitEvent('initialized');
  await c.request('launch', { program: prog, cgrc, console: 'internalConsole' });
  await initialized;
  const bps = await c.request('setBreakpoints', { source: { path: prog }, breakpoints: [{ line: 33 }, { line: 30, condition: 'i == 3 && p.x == 3' }] });
  assert.deepStrictEqual(bps.breakpoints.map(b => [b.verified, b.line]), [[true, 33], [true, 30]], JSON.stringify(bps));
  await c.request('setExceptionBreakpoints', { filters: ['panic'] });
  let stopped = c.waitEvent('stopped');
  await c.request('configurationDone', {});

  // the conditional breakpoint: i == 3
  let ev = await stopped;
  assert.strictEqual(ev.reason, 'breakpoint');
  const threads = (await c.request('threads', {})).threads;
  const tid = threads[0].id;
  let st = (await c.request('stackTrace', { threadId: tid })).stackFrames;
  assert.strictEqual(st[0].name, 'main');
  assert.strictEqual(st[0].line, 30);
  assert.strictEqual(st.length, 1, 'only cgr frames: ' + JSON.stringify(st));
  let scopes = (await c.request('scopes', { frameId: st[0].id })).scopes;
  let vars = (await c.request('variables', { variablesReference: scopes[0].variablesReference })).variables;
  const val = name => (vars.find(v => v.name === name) || {}).value;
  assert.strictEqual(val('i'), '3');
  assert.strictEqual(val('total'), '3');

  // remove it; continue to line 32
  await c.request('setBreakpoints', { source: { path: prog }, breakpoints: [{ line: 33 }] });
  stopped = c.waitEvent('stopped');
  await c.request('continue', { threadId: tid });
  ev = await stopped;
  st = (await c.request('stackTrace', { threadId: tid })).stackFrames;
  assert.strictEqual(st[0].line, 33);
  scopes = (await c.request('scopes', { frameId: st[0].id })).scopes;
  vars = (await c.request('variables', { variablesReference: scopes[0].variablesReference })).variables;
  assert.deepStrictEqual(vars.map(v => v.name), ['p', 'm', 'o', 'st', 'qs', 'r', 'sh', 'n', 'inc', 'total', 'pair'], JSON.stringify(vars));
  assert.strictEqual(val('p'), 'Point{x: 3, name: "ann", tags: ["a", "b"]}');
  assert.strictEqual(val('m'), '{"one": 1, "two": 2}');
  assert.strictEqual(val('o'), 'Some(5)');
  assert.strictEqual(val('st'), '{"x", "y"}');
  const elems = (await c.request('variables', { variablesReference: vars.find(v => v.name === 'st').variablesReference })).variables;
  assert.deepStrictEqual(elems.map(f => [f.name, f.value]), [['[0]', '"x"'], ['[1]', '"y"']]);
  assert.strictEqual(val('qs'), '{{x:1 y:2}}'); // a set of primitives: the elements are values in the array of the set
  const qelems = (await c.request('variables', { variablesReference: vars.find(v => v.name === 'qs').variablesReference })).variables;
  assert.deepStrictEqual(qelems.map(f => [f.name, f.value]), [['[0]', '{x:1 y:2}']]);
  assert.strictEqual(val('r'), 'Err("bad")');
  assert.strictEqual(val('sh'), 'Rect(1, 2.5)');
  assert.strictEqual(val('n'), '1');
  assert.strictEqual(val('inc'), 'func');
  assert.strictEqual(val('total'), '10');
  assert.strictEqual(val('pair'), '(10, "ten")');
  const pairKids = (await c.request('variables', { variablesReference: vars.find(v => v.name === 'pair').variablesReference })).variables;
  assert.deepStrictEqual(pairKids.map(k => [k.name, k.value, k.evaluateName]), [['0', '10', 'pair.0'], ['1', '"ten"', 'pair.1']]);
  // expand p, then p.tags
  const pv = vars.find(v => v.name === 'p');
  const fields = (await c.request('variables', { variablesReference: pv.variablesReference })).variables;
  assert.deepStrictEqual(fields.map(f => [f.name, f.value]), [['x', '3'], ['name', '"ann"'], ['tags', '["a", "b"]']]);
  const tags = (await c.request('variables', { variablesReference: fields[2].variablesReference })).variables;
  assert.deepStrictEqual(tags.map(f => [f.name, f.value, f.evaluateName]), [['[0]', '"a"', 'p.tags[0]'], ['[1]', '"b"', 'p.tags[1]']]);
  const entries = (await c.request('variables', { variablesReference: vars.find(v => v.name === 'm').variablesReference })).variables;
  assert.deepStrictEqual(entries.map(f => [f.name, f.value]), [['["one"]', '1'], ['["two"]', '2']]);
  // hover
  let e = await c.request('evaluate', { expression: 'p.tags[1]', frameId: st[0].id, context: 'hover' });
  assert.strictEqual(e.result, '"b"');
  e = await c.request('evaluate', { expression: 'pair.1', frameId: st[0].id, context: 'hover' });
  assert.strictEqual(e.result, '"ten"');
  e = await c.request('evaluate', { expression: 'm["two"]', frameId: st[0].id, context: 'hover' });
  assert.strictEqual(e.result, '2');
  await assert.rejects(c.request('evaluate', { expression: 'nothing', frameId: st[0].id, context: 'hover' }), /no variable nothing/);

  // step into p.scale, step over a line, step out
  stopped = c.waitEvent('stopped');
  await c.request('stepIn', { threadId: tid });
  ev = await stopped;
  assert.strictEqual(ev.reason, 'step');
  st = (await c.request('stackTrace', { threadId: tid })).stackFrames;
  assert.strictEqual(st[0].name, 'Point.scale');
  assert.deepStrictEqual(st.map(f => f.name), ['Point.scale', 'main']);
  stopped = c.waitEvent('stopped');
  await c.request('next', { threadId: tid });
  await stopped;
  stopped = c.waitEvent('stopped');
  await c.request('next', { threadId: tid });
  await stopped;
  st = (await c.request('stackTrace', { threadId: tid })).stackFrames;
  assert.strictEqual(st[0].line, 14);
  scopes = (await c.request('scopes', { frameId: st[0].id })).scopes;
  vars = (await c.request('variables', { variablesReference: scopes[0].variablesReference })).variables;
  assert.deepStrictEqual(vars.map(v => [v.name, v.value]), [['p', 'Point{x: 3, name: "ann", tags: ["a", "b"]}'], ['f', '2'], ['y', '6']]);
  stopped = c.waitEvent('stopped');
  await c.request('stepOut', { threadId: tid });
  await stopped;
  st = (await c.request('stackTrace', { threadId: tid })).stackFrames;
  assert.strictEqual(st[0].name, 'main');

  // the panic: a[n] with n == 2 after inc()
  stopped = c.waitEvent('stopped');
  await c.request('continue', { threadId: tid });
  ev = await stopped;
  assert.strictEqual(ev.reason, 'exception');
  assert.match(ev.text, /panic: index out of range/);
  st = (await c.request('stackTrace', { threadId: tid })).stackFrames;
  assert.strictEqual(st[0].name, 'main');
  assert.strictEqual(st[0].line, 35);
  const exited = c.waitEvent('exited');
  await c.request('continue', { threadId: tid });
  const ex = await exited;
  assert.strictEqual(ex.exitCode, 2);
  await c.waitEvent('terminated').catch(() => {});
  assert.match(c.outputText(), /6 2 Some\(5\) Err\(bad\) Rect\(1, 2.5\) 2 10 ten/);
  await c.request('disconnect', {});

  // a frame in the standard library: its source comes from cgrc doc -raw
  const prog2 = path.join(dir, 'std.cgr');
  fs.writeFileSync(prog2, 'func main() {\n\tprintln(strings.repeat("ab", 2))\n}\n');
  const c2 = new Client();
  await c2.request('initialize', { adapterID: 'cgr' });
  const init2 = c2.waitEvent('initialized');
  await c2.request('launch', { program: prog2, cgrc, console: 'internalConsole' });
  await init2;
  await c2.request('setBreakpoints', { source: { path: prog2 }, breakpoints: [{ line: 2 }] });
  stopped = c2.waitEvent('stopped');
  await c2.request('configurationDone', {});
  await stopped;
  stopped = c2.waitEvent('stopped');
  await c2.request('stepIn', { threadId: 1 });
  await stopped;
  st = (await c2.request('stackTrace', { threadId: 1 })).stackFrames;
  assert.strictEqual(st[0].name, 'strings.repeat');
  assert.ok(st[0].source.sourceReference > 0, JSON.stringify(st[0]));
  const src = await c2.request('source', { sourceReference: st[0].source.sourceReference });
  assert.match(src.content.split('\n')[st[0].line - 1], /repeat|for|out|return|n|s/);
  await c2.request('terminate', {});
  await c2.request('disconnect', {});

  // a program that does not compile
  const bad = path.join(dir, 'bad.cgr');
  fs.writeFileSync(bad, 'func main() {\n\tx := \n}\n');
  const c3 = new Client();
  await c3.request('initialize', { adapterID: 'cgr' });
  await assert.rejects(c3.request('launch', { program: bad, cgrc, console: 'internalConsole' }), /does not compile/);
  assert.match(c3.outputText(), /bad.cgr:/);
  await c3.request('disconnect', {});

  // Run Without Debugging: an ordinary build next to the source, no gdb; the output in the Debug Console
  {
    const progN = path.join(dir, 'plain.cgr');
    fs.writeFileSync(progN, 'func main() {\n\tprintln("plain run")\n\tos.exit(3)\n}\n');
    const cn = new Client();
    await cn.request('initialize', { adapterID: 'cgr' });
    const initN = cn.waitEvent('initialized');
    await cn.request('launch', { program: progN, cgrc, noDebug: true, console: 'internalConsole' });
    await initN;
    const bpsN = await cn.request('setBreakpoints', { source: { path: progN }, breakpoints: [{ line: 2 }] });
    assert.strictEqual(bpsN.breakpoints[0].verified, false);
    const exitedN = cn.waitEvent('exited');
    await cn.request('configurationDone', {});
    assert.strictEqual((await exitedN).exitCode, 3);
    await new Promise(r => setTimeout(r, 200));
    assert.match(cn.outputText(), /plain run\n[\s\S]*the program ended with exit code 3/);
    assert.ok(fs.existsSync(path.join(dir, 'plain' + (process.platform === 'win32' ? '.exe' : ''))), 'the program is next to its source');
    await cn.request('disconnect', {});
  }

  // the program in a terminal (as in VS Code's integrated terminal): its input and output
  if (cp.spawnSync('script', ['--version']).status === 0) {
    const prog4 = path.join(dir, 'ask.cgr');
    fs.writeFileSync(prog4, 'func main() {\n\tprint("name? ")\n\tname := os.stdin().readLine().or("")\n\tprintln("hello " + name)\n}\n');
    const c4 = new Client();
    await c4.request('initialize', { adapterID: 'cgr', supportsRunInTerminalRequest: true });
    const init4 = c4.waitEvent('initialized');
    await c4.request('launch', { program: prog4, cgrc, console: 'integratedTerminal' });
    await init4;
    const exited4 = c4.waitEvent('exited');
    await c4.request('configurationDone', {});
    for (let i = 0; i < 100 && !c4.termOut.includes('name?'); i++) await new Promise(r => setTimeout(r, 100));
    c4.term.stdin.write('Ann\n');
    assert.strictEqual((await exited4).exitCode, 0);
    for (let i = 0; i < 50 && !c4.termOut.includes('hello Ann'); i++) await new Promise(r => setTimeout(r, 100));
    assert.match(c4.termOut, /name\? .*hello Ann/s);
    await c4.request('disconnect', {});
    for (let i = 0; i < 50 && c4.term.exitCode === null; i++) await new Promise(r => setTimeout(r, 100));
    assert.notStrictEqual(c4.term.exitCode, null, 'the terminal script ends after the session');

    // Run Without Debugging in the terminal: the program itself is started there (no gdb), the session ends at once
    const c5 = new Client();
    await c5.request('initialize', { adapterID: 'cgr', supportsRunInTerminalRequest: true });
    const init5 = c5.waitEvent('initialized');
    await c5.request('launch', { program: prog4, cgrc, noDebug: true });
    await init5;
    const term5 = c5.waitEvent('terminated');
    await c5.request('configurationDone', {});
    await term5;
    for (let i = 0; i < 100 && !c5.termOut.includes('name?'); i++) await new Promise(r => setTimeout(r, 100));
    c5.term.stdin.write('Bo\n');
    for (let i = 0; i < 50 && !c5.termOut.includes('hello Bo'); i++) await new Promise(r => setTimeout(r, 100));
    assert.match(c5.termOut, /name\? .*hello Bo/s);
    await c5.request('disconnect', {});
  }

  fs.rmSync(dir, { recursive: true, force: true });
  console.log('debug adapter: all checks passed');
  setTimeout(() => process.exit(0), 1200);
}

main().catch(e => {
  console.error(e);
  process.exit(1);
});
