// Tokenizes cgr code with the grammar (as VS Code does, with vscode-textmate and Oniguruma) and checks the scopes of
// a number of tokens. Run: npm test
'use strict';
const fs = require('fs');
const path = require('path');
const vsctm = require('vscode-textmate');
const oniguruma = require('vscode-oniguruma');

const wasm = fs.readFileSync(path.join(path.dirname(require.resolve('vscode-oniguruma')), 'onig.wasm')).buffer;
const onigLib = oniguruma.loadWASM(wasm).then(() => ({
    createOnigScanner: (p) => new oniguruma.OnigScanner(p),
    createOnigString: (s) => new oniguruma.OnigString(s),
}));
const grammars = {
    'source.cgr': 'syntaxes/cgr.tmLanguage.json',
    'source.cgr-translations': 'syntaxes/cgr-translations.tmLanguage.json',
};
const registry = new vsctm.Registry({
    onigLib,
    loadGrammar: async (scope) => grammars[scope] &&
        vsctm.parseRawGrammar(fs.readFileSync(path.join(__dirname, '..', grammars[scope]), 'utf8'), grammars[scope]),
});

// cases: [line, token text, expected scope (the innermost)]
const cgr = [
    ['type Point primitive {', 'primitive', 'storage.type.primitive.cgr'],
    ['extern "z" {', 'extern', 'storage.type.extern.cgr'],
    ['\theader "zlib.h"', 'header', 'keyword.other.extern.cgr'],
    ['\ttype DB handle "sqlite3 *" free "sqlite3_close"', 'handle', 'keyword.other.extern.cgr'],
    ['\ttype DB handle "sqlite3 *" free "sqlite3_close"', 'free', 'keyword.other.extern.cgr'],
    ['\tfunc f(s string) string = "f" free "c_free"', 'free', 'keyword.other.extern.cgr'],
    ['header := 1', 'header', 'source.cgr'],
    ['func (s Stack<T>) push(x T) {', 'func', 'storage.type.function.cgr'],
    ['func (s Stack<T>) push(x T) {', 's', 'variable.parameter.cgr'],
    ['func (s Stack<T>) push(x T) {', 'Stack', 'entity.name.type.cgr'],
    ['func (s Stack<T>) push(x T) {', 'push', 'entity.name.function.cgr'],
    ['func max<T>(a, b T) T {', 'max', 'entity.name.function.cgr'],
    ['func (w W) run() int {', 'run', 'entity.name.function.cgr'],
    ['n := w.run() + p.select(1)', 'run', 'entity.name.function.call.cgr'],
    ['n := w.run() + p.select(1)', 'select', 'entity.name.function.call.cgr'],
    ['f := w.run', 'run', 'variable.other.member.cgr'],
    ['type Point struct {', 'Point', 'entity.name.type.cgr'],
    ['type Point struct {', 'struct', 'storage.type.cgr'],
    ['type Shape enum {', 'enum', 'storage.type.cgr'],
    ['type Shape enum {', 'Shape', 'entity.name.type.cgr'],
    ['const MAX_SIZE = 100', 'MAX_SIZE', 'variable.other.constant.cgr'],
    ['const MAX_SIZE = 100', '100', 'constant.numeric.integer.cgr'],
    ['x := PRICES["apple"] + math.PI', 'PRICES', 'variable.other.constant.cgr'],
    ['x := PRICES["apple"] + math.PI', 'PI', 'variable.other.constant.cgr'],
    ['x := PRICES["apple"] + math.PI', 'apple', 'string.quoted.double.cgr'],
    ['y := 1.5e-3 + 0x1F + .5', '1.5e-3', 'constant.numeric.float.cgr'],
    ['y := 1.5e-3 + 0x1F + .5', '0x1F', 'constant.numeric.hex.cgr'],
    ['y := 1.5e-3 + 0x1F + .5', '.5', 'constant.numeric.float.cgr'],
    ['b := a[1..3]', '1', 'constant.numeric.integer.cgr'],
    ['b := a[1..3]', '..', 'keyword.operator.range.cgr'],
    ['switch r { case Some(v): return v', 'switch', 'keyword.control.cgr'],
    ['switch r { case Some(v): return v', 'Some', 'support.function.builtin.cgr'],
    ['seen := set<int>{1, 2}', 'set', 'support.type.builtin.cgr'],
    ['m.set(k, v)', 'set', 'entity.name.function.call.cgr'],
    ['var o Option<int> = None', 'Option', 'support.type.builtin.cgr'],
    ['var o Option<int> = None', 'int', 'support.type.builtin.cgr'],
    ['var o Option<int> = None', 'None', 'constant.language.cgr'],
    ['run worker(c) // a comment', 'run', 'keyword.control.concurrency.cgr'],
    ['run worker(c) // a comment', '// a comment', 'comment.line.double-slash.cgr'],
    ['s := "a\\tb {name}" + `fixed`', '\\t', 'constant.character.escape.cgr'],
    ['s := "a\\tb {name}" + `fixed`', '{name}', 'constant.other.placeholder.cgr'],
    ['s := "a\\tb {name}" + `fixed`', 'fixed', 'string.quoted.other.raw.cgr'],
    ['v := json.decode<Config>(s)?', 'decode', 'entity.name.function.call.cgr'],
    ['v := json.decode<Config>(s)?', 'Config', 'entity.name.type.cgr'],
    ['v := <-ch', '<-', 'keyword.operator.channel.cgr'],
    ['private func helper() {', 'private', 'storage.modifier.cgr'],
    ["c := 'é'", "é", 'string.quoted.single.cgr'],
];
const translations = [
    ['"Hello" = "Hallo"', '"Hallo"', 'string.quoted.double.translation.cgr-translations'],
    ['# comment', '# comment', 'comment.line.number-sign.cgr-translations'],
];

// a """ string over several lines: every line of the text is a string, and the code after the closing """ is code
async function multiline() {
    const g = await registry.loadGrammar('source.cgr');
    const lines = ['\tx := """', '\t\tif this is "text" {', '\t\tand \\t {name}', '\t\t""")', '\tif x {'];
    let stack = vsctm.INITIAL;
    const scopes = [];
    for (const line of lines) {
        const r = g.tokenizeLine(line, stack);
        stack = r.ruleStack;
        scopes.push(r.tokens.map((t) => [line.slice(t.startIndex, t.endIndex), t.scopes[t.scopes.length - 1]]));
    }
    const find = (i, text) => (scopes[i].find(([t]) => t.includes(text)) || [null, '(no token)'])[1];
    const want = [
        [1, 'if this', 'string.quoted.triple.cgr'],
        [2, '\\t', 'constant.character.escape.cgr'],
        [2, '{name}', 'constant.other.placeholder.cgr'],
        [3, ')', 'punctuation.parenthesis.cgr'],
        [4, 'if', 'keyword.control.cgr'],
    ];
    let failed = 0;
    for (const [i, text, scope] of want) {
        const got = find(i, text);
        if (got !== scope && !(scope.startsWith('punctuation') && !got.startsWith('string'))) {
            failed++;
            console.log(`FAIL multiline line ${i}: ${JSON.stringify(text)} is ${got}, want ${scope}`);
        }
    }
    return failed;
}

async function run(scope, cases) {
    const g = await registry.loadGrammar(scope);
    let failed = 0;
    for (const [line, text, want] of cases) {
        const r = g.tokenizeLine(line, vsctm.INITIAL);
        const tok = r.tokens.find((t) => line.slice(t.startIndex, t.endIndex) === text) ||
            r.tokens.find((t) => line.slice(t.startIndex, t.endIndex).includes(text));
        const got = tok ? tok.scopes[tok.scopes.length - 1] : '(no token)';
        if (got !== want) {
            failed++;
            console.log(`FAIL ${JSON.stringify(line)}: ${JSON.stringify(text)} is ${got}, want ${want}`);
            console.log('   ' + r.tokens.map((t) => `${JSON.stringify(line.slice(t.startIndex, t.endIndex))}:${t.scopes.slice(1).join(',')}`).join(' '));
        }
    }
    return failed;
}

(async () => {
    const failed = (await run('source.cgr', cgr)) + (await run('source.cgr-translations', translations)) + (await multiline());
    // every example of the project must tokenize without "invalid"
    const g = await registry.loadGrammar('source.cgr');
    const dir = path.join(__dirname, '..', '..', '..', 'examples');
    let invalid = 0;
    for (const f of fs.readdirSync(dir).filter((f) => f.endsWith('.cgr'))) {
        let state = vsctm.INITIAL;
        fs.readFileSync(path.join(dir, f), 'utf8').split('\n').forEach((line, i) => {
            const r = g.tokenizeLine(line, state);
            state = r.ruleStack;
            for (const t of r.tokens) {
                if (t.scopes.some((s) => s.startsWith('invalid'))) {
                    invalid++;
                    console.log(`invalid token in ${f}:${i + 1}: ${JSON.stringify(line.slice(t.startIndex, t.endIndex))}`);
                }
            }
        });
    }
    const total = cgr.length + translations.length;
    console.log(`${total - failed}/${total} scopes right, ${invalid} invalid tokens in the examples`);
    process.exit(failed || invalid ? 1 : 0);
})();
